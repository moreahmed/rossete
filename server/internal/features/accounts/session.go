package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

// Session is a refresh session issued at login. Access tokens reference a
// session so logout and deactivation invalidate both credentials.
type Session struct {
	ID               string
	AccountID        string
	RefreshTokenHash string
	CreatedAt        time.Time
	ExpiresAt        time.Time
	RevokedAt        *time.Time
}

// SessionStore persists refresh sessions used for rotation and revocation.
// Revoking a refresh token invalidates only that refresh credential; revoking
// a session invalidates both its refresh credential and its access tokens.
type SessionStore interface {
	CreateSession(ctx context.Context, session Session) error
	GetSession(ctx context.Context, id string) (Session, error)
	GetSessionByRefreshHash(ctx context.Context, refreshHash string) (Session, error)
	RotateSession(ctx context.Context, oldRefreshHash string, now time.Time, replacement Session) error
	RevokeRefreshToken(ctx context.Context, refreshHash string, at time.Time) error
	RevokeSession(ctx context.Context, id string, at time.Time) error
	RevokeAccountSessions(ctx context.Context, accountID string, at time.Time) error
}

// MemorySessionStore is a concurrency-safe in-memory SessionStore used by the
// reference server and tests.
type MemorySessionStore struct {
	mu     sync.RWMutex
	byID   map[string]Session
	byHash map[string]string
}

func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		byID:   make(map[string]Session),
		byHash: make(map[string]string),
	}
}

func (s *MemorySessionStore) CreateSession(_ context.Context, session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.byID[session.ID]; exists {
		return ErrSessionExists
	}
	if _, exists := s.byHash[session.RefreshTokenHash]; exists {
		return ErrSessionExists
	}
	stored := cloneSession(session)
	s.byID[stored.ID] = stored
	s.byHash[stored.RefreshTokenHash] = stored.ID
	return nil
}

func (s *MemorySessionStore) GetSession(_ context.Context, id string) (Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.byID[id]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return cloneSession(session), nil
}

func (s *MemorySessionStore) GetSessionByRefreshHash(_ context.Context, refreshHash string) (Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.byHash[refreshHash]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	session, ok := s.byID[id]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return cloneSession(session), nil
}

func (s *MemorySessionStore) RotateSession(_ context.Context, oldRefreshHash string, now time.Time, replacement Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byHash[oldRefreshHash]
	if !ok {
		return ErrSessionNotFound
	}
	current, ok := s.byID[id]
	if !ok || current.RevokedAt != nil || !now.Before(current.ExpiresAt) {
		return ErrSessionNotFound
	}
	if _, exists := s.byID[replacement.ID]; exists {
		return ErrSessionExists
	}
	if _, exists := s.byHash[replacement.RefreshTokenHash]; exists {
		return ErrSessionExists
	}
	delete(s.byHash, oldRefreshHash)
	current.RefreshTokenHash = ""
	s.byID[id] = current

	stored := cloneSession(replacement)
	s.byID[stored.ID] = stored
	s.byHash[stored.RefreshTokenHash] = stored.ID
	return nil
}

func (s *MemorySessionStore) RevokeRefreshToken(_ context.Context, refreshHash string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byHash[refreshHash]
	if !ok {
		return nil
	}
	delete(s.byHash, refreshHash)
	if session, ok := s.byID[id]; ok {
		session.RefreshTokenHash = ""
		s.byID[id] = session
	}
	return nil
}

func (s *MemorySessionStore) RevokeSession(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.byID[id]
	if !ok {
		return nil
	}
	if session.RefreshTokenHash != "" {
		delete(s.byHash, session.RefreshTokenHash)
		session.RefreshTokenHash = ""
	}
	if session.RevokedAt == nil {
		revokedAt := at
		session.RevokedAt = &revokedAt
	}
	s.byID[id] = session
	return nil
}

func (s *MemorySessionStore) RevokeAccountSessions(_ context.Context, accountID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, session := range s.byID {
		if session.AccountID != accountID {
			continue
		}
		if session.RefreshTokenHash != "" {
			delete(s.byHash, session.RefreshTokenHash)
			session.RefreshTokenHash = ""
		}
		if session.RevokedAt == nil {
			revokedAt := at
			session.RevokedAt = &revokedAt
		}
		s.byID[id] = session
	}
	return nil
}

func cloneSession(session Session) Session {
	clone := session
	clone.RevokedAt = cloneTimePtr(session.RevokedAt)
	return clone
}

func hashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newRefreshToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

var _ SessionStore = (*MemorySessionStore)(nil)
