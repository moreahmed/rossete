package accounts

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultAccessTokenTTL  = 7 * 24 * time.Hour
	defaultRefreshTokenTTL = 7 * 24 * time.Hour
	defaultMaxFailedLogins = 5
	defaultLockoutDuration = 15 * time.Minute
)

// AuthFlow is implemented by the authentication service used by the HTTP
// handlers for login, refresh, logout, and current-account queries.
type AuthFlow interface {
	Authenticator
	Login(ctx context.Context, req LoginRequest) (LoginResponse, *ServiceError)
	Refresh(ctx context.Context, refreshToken string) (LoginResponse, *ServiceError)
	Logout(ctx context.Context, actor Principal, refreshToken string) *ServiceError
	CurrentAccount(ctx context.Context, actor Principal) (AuthenticatedAccount, *ServiceError)
}

// SessionRevoker revokes all sessions belonging to an account, for example
// when the account is deactivated.
type SessionRevoker interface {
	RevokeAccountSessions(ctx context.Context, accountID string, at time.Time) error
}

// AuthManager issues and validates access and refresh credentials, enforces
// login throttling/lockout, and rotates refresh sessions.
type AuthManager struct {
	repo     Repository
	sessions SessionStore
	hasher   PasswordHasher
	secret   []byte

	now             func() time.Time
	accessTTL       time.Duration
	refreshTTL      time.Duration
	maxFailedLogins int
	lockoutDuration time.Duration
	newID           func() string
	newToken        func() (string, error)

	mu              sync.Mutex
	unknownAttempts map[string]unknownLoginAttempt
	dummyHash       string
}

type unknownLoginAttempt struct {
	count       int
	lockedUntil time.Time
}

type accessClaims struct {
	Sub  string       `json:"sub"`
	Sid  string       `json:"sid"`
	Role PlatformRole `json:"role"`
	Iat  int64        `json:"iat"`
	Exp  int64        `json:"exp"`
}

// NewAuthManager builds an AuthManager. If secret is empty an ephemeral
// random signing key is generated.
func NewAuthManager(repo Repository, sessions SessionStore, secret string) *AuthManager {
	if sessions == nil {
		sessions = NewMemorySessionStore()
	}
	key := []byte(secret)
	if len(key) == 0 {
		random := make([]byte, 32)
		if _, err := rand.Read(random); err == nil {
			key = random
		} else {
			key = []byte("rossete-ephemeral-token-secret")
		}
	}
	hasher := PasswordHasher(PBKDF2Hasher{})
	return &AuthManager{
		repo:            repo,
		sessions:        sessions,
		hasher:          hasher,
		secret:          key,
		now:             time.Now,
		accessTTL:       defaultAccessTokenTTL,
		refreshTTL:      defaultRefreshTokenTTL,
		maxFailedLogins: defaultMaxFailedLogins,
		lockoutDuration: defaultLockoutDuration,
		newID:           newUUID,
		newToken:        newRefreshToken,
		unknownAttempts: make(map[string]unknownLoginAttempt),
	}
}

// dummyHashLocked lazily computes a valid hash used to equalize timing for
// unknown emails. Callers must hold a.mu.
func (a *AuthManager) dummyHashLocked() string {
	if a.dummyHash == "" && a.hasher != nil {
		if hash, err := a.hasher.Hash("rossete-dummy-password-for-timing"); err == nil {
			a.dummyHash = hash
		}
	}
	return a.dummyHash
}

func (a *AuthManager) nowUTC() time.Time {
	return a.now().UTC()
}

func retryAfterSeconds(until, now time.Time) int {
	remaining := until.Sub(now)
	if remaining <= 0 {
		return 1
	}
	return int(math.Ceil(remaining.Seconds()))
}

// Login authenticates an active account by normalized email and password. It
// returns the same 401 response for unknown accounts, wrong passwords, pending
// accounts, and deactivated accounts.
func (a *AuthManager) Login(ctx context.Context, req LoginRequest) (LoginResponse, *ServiceError) {
	email := normalizeEmail(req.Email)
	fieldErrors := make([]FieldError, 0)
	if msg := validateEmail(email); msg != "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "email", Message: msg})
	}
	if msg := validatePassword(req.Password); msg != "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "password", Message: msg})
	}
	if len(fieldErrors) > 0 {
		return LoginResponse{}, validationError(http.StatusBadRequest, fieldErrors)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.nowUTC()

	account, err := a.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if dummy := a.dummyHashLocked(); dummy != "" {
				_, _ = a.hasher.Verify(req.Password, dummy)
			}
			if svcErr := a.recordUnknownFailureLocked(email, now); svcErr != nil {
				return LoginResponse{}, svcErr
			}
			return LoginResponse{}, invalidCredentials()
		}
		return LoginResponse{}, mapRepoError(err)
	}

	credential, err := a.repo.GetCredential(ctx, account.ID)
	if err != nil {
		if errors.Is(err, ErrCredentialNotFound) {
			if dummy := a.dummyHashLocked(); dummy != "" {
				_, _ = a.hasher.Verify(req.Password, dummy)
			}
			return LoginResponse{}, invalidCredentials()
		}
		return LoginResponse{}, mapRepoError(err)
	}

	if credential.LockedUntil != nil {
		if now.Before(*credential.LockedUntil) {
			return LoginResponse{}, tooManyAttempts(retryAfterSeconds(*credential.LockedUntil, now))
		}
		credential.LockedUntil = nil
		credential.FailedLoginCount = 0
	}

	verified, err := a.hasher.Verify(req.Password, credential.PasswordHash)
	if err != nil || !verified {
		credential.FailedLoginCount++
		if credential.FailedLoginCount >= a.maxFailedLogins {
			lockedUntil := now.Add(a.lockoutDuration)
			credential.LockedUntil = &lockedUntil
		}
		if err := a.repo.UpdateCredential(ctx, credential); err != nil {
			return LoginResponse{}, mapRepoError(err)
		}
		return LoginResponse{}, invalidCredentials()
	}

	// Pending and deactivated accounts receive the same generic response as a
	// wrong password so the login endpoint does not reveal account state.
	if account.Status != StatusActive {
		credential.FailedLoginCount = 0
		credential.LockedUntil = nil
		if err := a.repo.UpdateCredential(ctx, credential); err != nil {
			return LoginResponse{}, mapRepoError(err)
		}
		return LoginResponse{}, invalidCredentials()
	}

	credential.FailedLoginCount = 0
	credential.LockedUntil = nil
	if err := a.repo.UpdateCredential(ctx, credential); err != nil {
		return LoginResponse{}, mapRepoError(err)
	}

	return a.startSessionLocked(ctx, account, now)
}

func (a *AuthManager) recordUnknownFailureLocked(email string, now time.Time) *ServiceError {
	state, ok := a.unknownAttempts[email]
	if ok && !state.lockedUntil.IsZero() {
		if now.Before(state.lockedUntil) {
			return tooManyAttempts(retryAfterSeconds(state.lockedUntil, now))
		}
		state = unknownLoginAttempt{}
	}
	state.count++
	if state.count >= a.maxFailedLogins {
		state.lockedUntil = now.Add(a.lockoutDuration)
	}
	a.unknownAttempts[email] = state
	return nil
}

func (a *AuthManager) startSessionLocked(ctx context.Context, account Account, now time.Time) (LoginResponse, *ServiceError) {
	sessionID := a.newID()
	refreshToken, err := a.newToken()
	if err != nil {
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	accessToken, expiresAt, err := a.issueAccessToken(account, sessionID, now)
	if err != nil {
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	session := Session{
		ID:               sessionID,
		AccountID:        account.ID,
		RefreshTokenHash: hashRefreshToken(refreshToken),
		CreatedAt:        now,
		ExpiresAt:        now.Add(a.refreshTTL),
	}
	if err := a.sessions.CreateSession(ctx, session); err != nil {
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	return LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
		Account:      authenticatedAccount(account),
	}, nil
}

// Refresh rotates the refresh token and issues a fresh access token.
func (a *AuthManager) Refresh(ctx context.Context, refreshToken string) (LoginResponse, *ServiceError) {
	fieldErrors := make([]FieldError, 0)
	if refreshToken == "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "refreshToken", Message: "Refresh token is required."})
	} else if len(refreshToken) < 32 {
		fieldErrors = append(fieldErrors, FieldError{Field: "refreshToken", Message: "Refresh token must be at least 32 characters."})
	}
	if len(fieldErrors) > 0 {
		return LoginResponse{}, validationError(http.StatusBadRequest, fieldErrors)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.nowUTC()
	oldHash := hashRefreshToken(refreshToken)

	session, err := a.sessions.GetSessionByRefreshHash(ctx, oldHash)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return LoginResponse{}, invalidRefreshToken()
		}
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	if session.RevokedAt != nil || !now.Before(session.ExpiresAt) {
		return LoginResponse{}, invalidRefreshToken()
	}

	account, err := a.repo.Get(ctx, session.AccountID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return LoginResponse{}, invalidRefreshToken()
		}
		return LoginResponse{}, mapRepoError(err)
	}
	if account.Status != StatusActive {
		_ = a.sessions.RevokeSession(ctx, session.ID, now)
		return LoginResponse{}, invalidRefreshToken()
	}

	newSessionID := a.newID()
	newRefresh, err := a.newToken()
	if err != nil {
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	accessToken, expiresAt, err := a.issueAccessToken(account, newSessionID, now)
	if err != nil {
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	replacement := Session{
		ID:               newSessionID,
		AccountID:        account.ID,
		RefreshTokenHash: hashRefreshToken(newRefresh),
		CreatedAt:        now,
		ExpiresAt:        now.Add(a.refreshTTL),
	}
	if err := a.sessions.RotateSession(ctx, oldHash, now, replacement); err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return LoginResponse{}, invalidRefreshToken()
		}
		return LoginResponse{}, unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	return LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefresh,
		ExpiresAt:    expiresAt,
		Account:      authenticatedAccount(account),
	}, nil
}

// Logout revokes the refresh session identified by refreshToken. Repeated
// calls are idempotent.
func (a *AuthManager) Logout(ctx context.Context, actor Principal, refreshToken string) *ServiceError {
	fieldErrors := make([]FieldError, 0)
	if refreshToken == "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "refreshToken", Message: "Refresh token is required."})
	} else if len(refreshToken) < 32 {
		fieldErrors = append(fieldErrors, FieldError{Field: "refreshToken", Message: "Refresh token must be at least 32 characters."})
	}
	if len(fieldErrors) > 0 {
		return validationError(http.StatusBadRequest, fieldErrors)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.nowUTC()
	session, err := a.sessions.GetSessionByRefreshHash(ctx, hashRefreshToken(refreshToken))
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return nil
		}
		return unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	if session.AccountID != actor.AccountID {
		return nil
	}
	if err := a.sessions.RevokeRefreshToken(ctx, hashRefreshToken(refreshToken), now); err != nil {
		return unavailable("Authentication service is temporarily unavailable. Try again shortly.")
	}
	return nil
}

// CurrentAccount returns the authenticated account's current identity/role.
func (a *AuthManager) CurrentAccount(ctx context.Context, actor Principal) (AuthenticatedAccount, *ServiceError) {
	if actor.AccountID == "" {
		return AuthenticatedAccount{}, unauthorized("Authentication required.")
	}
	account, err := a.repo.Get(ctx, actor.AccountID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return AuthenticatedAccount{}, unauthorized("Authentication required or account is inactive.")
		}
		return AuthenticatedAccount{}, mapRepoError(err)
	}
	if account.Status != StatusActive {
		return AuthenticatedAccount{}, unauthorized("Authentication required or account is inactive.")
	}
	return authenticatedAccount(account), nil
}

// Authenticate validates a bearer access token and resolves the caller's
// current status and platform role from the account record.
func (a *AuthManager) Authenticate(ctx context.Context, token string) (Principal, error) {
	if token == "" {
		return Principal{}, ErrUnauthenticated
	}
	claims, err := a.parseAccessToken(token)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	return a.authenticateClaims(ctx, claims)
}

func (a *AuthManager) authenticateClaims(ctx context.Context, claims accessClaims) (Principal, error) {
	now := a.now()
	if claims.Exp <= 0 || !now.Before(time.Unix(claims.Exp, 0)) {
		return Principal{}, ErrUnauthenticated
	}
	session, err := a.sessions.GetSession(ctx, claims.Sid)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return Principal{}, ErrUnauthenticated
		}
		return Principal{}, err
	}
	if session.AccountID != claims.Sub || session.RevokedAt != nil || !now.Before(session.ExpiresAt) {
		return Principal{}, ErrUnauthenticated
	}
	account, err := a.repo.Get(ctx, claims.Sub)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Principal{}, ErrUnauthenticated
		}
		return Principal{}, err
	}
	if account.Status != StatusActive {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{
		AccountID:    account.ID,
		PlatformRole: account.PlatformRole,
		Status:       account.Status,
	}, nil
}

func (a *AuthManager) issueAccessToken(account Account, sessionID string, now time.Time) (string, time.Time, error) {
	expiresAt := now.Add(a.accessTTL)
	header, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", time.Time{}, err
	}
	claims, err := json.Marshal(accessClaims{
		Sub:  account.ID,
		Sid:  sessionID,
		Role: account.PlatformRole,
		Iat:  now.Unix(),
		Exp:  expiresAt.Unix(),
	})
	if err != nil {
		return "", time.Time{}, err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(signingInput))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + signature, expiresAt, nil
}

func (a *AuthManager) parseAccessToken(token string) (accessClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return accessClaims{}, errors.New("malformed token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return accessClaims{}, errors.New("malformed token header")
	}
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return accessClaims{}, errors.New("malformed token header")
	}
	if header.Alg != "HS256" || (header.Typ != "" && header.Typ != "JWT") {
		return accessClaims{}, errors.New("unsupported token algorithm")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return accessClaims{}, errors.New("malformed token signature")
	}
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return accessClaims{}, errors.New("invalid token signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return accessClaims{}, errors.New("malformed token payload")
	}
	var claims accessClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return accessClaims{}, errors.New("malformed token payload")
	}
	if claims.Sub == "" || claims.Sid == "" {
		return accessClaims{}, errors.New("missing token claims")
	}
	return claims, nil
}

// RevokeAccountSessions implements SessionRevoker.
func (a *AuthManager) RevokeAccountSessions(ctx context.Context, accountID string, at time.Time) error {
	return a.sessions.RevokeAccountSessions(ctx, accountID, at)
}

var (
	_ Authenticator  = (*AuthManager)(nil)
	_ AuthFlow       = (*AuthManager)(nil)
	_ SessionRevoker = (*AuthManager)(nil)
)
