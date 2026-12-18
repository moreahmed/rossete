package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// PostgresRepository persists account, credential, and audit data in PostgreSQL.
type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) Create(ctx context.Context, account Account, audit AuditEntry) error {
	return r.create(ctx, account, nil, audit)
}

func (r *PostgresRepository) CreateWithCredential(ctx context.Context, account Account, credential Credential, audit AuditEntry) error {
	return r.create(ctx, account, &credential, audit)
}

func (r *PostgresRepository) create(ctx context.Context, account Account, credential *Credential, audit AuditEntry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if credential != nil && credential.AccountID != account.ID {
		return ErrCredentialNotFound
	}
	if err := insertAccount(ctx, tx, account); err != nil {
		return mapPostgresError(err)
	}
	if credential != nil {
		if err := insertCredential(ctx, tx, *credential); err != nil {
			return mapPostgresError(err)
		}
	}
	if err := insertAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) Get(ctx context.Context, id string) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id))
}

func (r *PostgresRepository) GetByEmail(ctx context.Context, email string) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE email = $1`, normalizeEmail(email)))
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE
		($1 = '' OR strpos(lower(email), lower($1)) > 0 OR strpos(lower(display_name), lower($1)) > 0)
		AND ($2 = '' OR status = $2)
		AND ($3 = '' OR platform_role = $3)
		ORDER BY created_at DESC, id ASC`
	status, role := "", ""
	if filter.Status != nil {
		status = string(*filter.Status)
	}
	if filter.PlatformRole != nil {
		role = string(*filter.PlatformRole)
	}
	rows, err := r.db.QueryContext(ctx, query, filter.Query, status, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := make([]Account, 0)
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (r *PostgresRepository) Update(ctx context.Context, account Account, expectedVersion int, audit AuditEntry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE accounts SET
		email = $2, display_name = $3, avatar_url = $4, status = $5, platform_role = $6,
		created_at = $7, updated_at = $8, deactivated_at = $9, version = $10
		WHERE id = $1 AND version = $11`,
		account.ID, normalizeEmail(account.Email), account.DisplayName, account.AvatarURL,
		string(account.Status), string(account.PlatformRole), account.CreatedAt, account.UpdatedAt,
		account.DeactivatedAt, account.Version, expectedVersion)
	if err != nil {
		return mapPostgresError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id = $1)`, account.ID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrVersionConflict
	}
	if err := insertAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) CountActiveAdminsExcluding(ctx context.Context, accountID string) (int, error) {
	return r.count(ctx, accountID, RolePlatformAdmin)
}

func (r *PostgresRepository) CountActiveSuperAdminsExcluding(ctx context.Context, accountID string) (int, error) {
	return r.count(ctx, accountID, RoleSuperAdmin)
}

func (r *PostgresRepository) count(ctx context.Context, accountID string, role PlatformRole) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM accounts
		WHERE id <> $1 AND status = 'active' AND platform_role = $2`, accountID, string(role)).Scan(&count)
	return count, err
}

func (r *PostgresRepository) HasSuperAdmin(ctx context.Context) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE platform_role = 'super_admin')`).Scan(&exists)
	return exists, err
}

func (r *PostgresRepository) GetCredential(ctx context.Context, accountID string) (Credential, error) {
	var credential Credential
	var changedAt, lockedUntil sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT account_id, password_hash, password_changed_at,
		failed_login_count, locked_until FROM account_credentials WHERE account_id = $1`, accountID).
		Scan(&credential.AccountID, &credential.PasswordHash, &changedAt, &credential.FailedLoginCount, &lockedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return Credential{}, ErrCredentialNotFound
	}
	if err != nil {
		return Credential{}, err
	}
	if changedAt.Valid {
		credential.PasswordChangedAt = &changedAt.Time
	}
	if lockedUntil.Valid {
		credential.LockedUntil = &lockedUntil.Time
	}
	return credential, nil
}

func (r *PostgresRepository) UpdateCredential(ctx context.Context, credential Credential) error {
	result, err := r.db.ExecContext(ctx, `UPDATE account_credentials SET
		password_hash = $2, password_changed_at = $3, failed_login_count = $4, locked_until = $5, updated_at = now()
		WHERE account_id = $1`, credential.AccountID, credential.PasswordHash, credential.PasswordChangedAt,
		credential.FailedLoginCount, credential.LockedUntil)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrCredentialNotFound
	}
	return nil
}

const accountColumns = `id, email, display_name, avatar_url, status, platform_role,
	created_at, updated_at, deactivated_at, version`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAccount(row rowScanner) (Account, error) {
	var account Account
	var avatarURL sql.NullString
	var deactivatedAt sql.NullTime
	err := row.Scan(&account.ID, &account.Email, &account.DisplayName, &avatarURL, &account.Status,
		&account.PlatformRole, &account.CreatedAt, &account.UpdatedAt, &deactivatedAt, &account.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	if avatarURL.Valid {
		account.AvatarURL = &avatarURL.String
	}
	if deactivatedAt.Valid {
		account.DeactivatedAt = &deactivatedAt.Time
	}
	return account, nil
}

func insertAccount(ctx context.Context, tx *sql.Tx, account Account) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO accounts
		(id, email, display_name, avatar_url, status, platform_role, created_at, updated_at, deactivated_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, account.ID, normalizeEmail(account.Email),
		account.DisplayName, account.AvatarURL, string(account.Status), string(account.PlatformRole),
		account.CreatedAt, account.UpdatedAt, account.DeactivatedAt, account.Version)
	return err
}

func insertCredential(ctx context.Context, tx *sql.Tx, credential Credential) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO account_credentials
		(account_id, password_hash, password_changed_at, failed_login_count, locked_until)
		VALUES ($1,$2,$3,$4,$5)`, credential.AccountID, credential.PasswordHash,
		credential.PasswordChangedAt, credential.FailedLoginCount, credential.LockedUntil)
	return err
}

func insertAudit(ctx context.Context, tx *sql.Tx, audit AuditEntry) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, account_id, action, changed_fields, world_id, reason, correlation_id, occurred_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, audit.ID, audit.ActorID, audit.AccountID,
		audit.Action, pq.Array(audit.ChangedFields), nullableString(audit.WorldID), nullableString(audit.Reason),
		nullableString(audit.CorrelationID), audit.OccurredAt)
	return err
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func mapPostgresError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		if pqErr.Constraint == "accounts_email_unique" || pqErr.Constraint == "accounts_email_key" {
			return ErrEmailExists
		}
	}
	return err
}

// PostgresSessionStore persists session state so logout, rotation, and
// deactivation continue to work after server restarts.
type PostgresSessionStore struct {
	db *sql.DB
}

func NewPostgresSessionStore(db *sql.DB) *PostgresSessionStore {
	return &PostgresSessionStore{db: db}
}

func (s *PostgresSessionStore) CreateSession(ctx context.Context, session Session) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO refresh_sessions
		(id, account_id, refresh_token_hash, created_at, expires_at, revoked_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, session.ID, session.AccountID, session.RefreshTokenHash,
		session.CreatedAt, session.ExpiresAt, session.RevokedAt)
	return mapSessionInsertError(err)
}

func (s *PostgresSessionStore) GetSession(ctx context.Context, id string) (Session, error) {
	return scanSession(s.db.QueryRowContext(ctx, `SELECT id, account_id, refresh_token_hash,
		created_at, expires_at, revoked_at FROM refresh_sessions WHERE id = $1`, id))
}

func (s *PostgresSessionStore) GetSessionByRefreshHash(ctx context.Context, refreshHash string) (Session, error) {
	return scanSession(s.db.QueryRowContext(ctx, `SELECT id, account_id, refresh_token_hash,
		created_at, expires_at, revoked_at FROM refresh_sessions WHERE refresh_token_hash = $1`, refreshHash))
}

func (s *PostgresSessionStore) RotateSession(ctx context.Context, oldRefreshHash string, now time.Time, replacement Session) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at = $2
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL AND expires_at > $2`, oldRefreshHash, now)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrSessionNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO refresh_sessions
		(id, account_id, refresh_token_hash, created_at, expires_at, revoked_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, replacement.ID, replacement.AccountID, replacement.RefreshTokenHash,
		replacement.CreatedAt, replacement.ExpiresAt, replacement.RevokedAt); err != nil {
		return mapSessionInsertError(err)
	}
	return tx.Commit()
}

func (s *PostgresSessionStore) RevokeRefreshToken(ctx context.Context, refreshHash string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at = COALESCE(revoked_at, $2)
		WHERE refresh_token_hash = $1`, refreshHash, at)
	return err
}

func (s *PostgresSessionStore) RevokeSession(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at = COALESCE(revoked_at, $2)
		WHERE id = $1`, id, at)
	return err
}

func (s *PostgresSessionStore) RevokeAccountSessions(ctx context.Context, accountID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at = COALESCE(revoked_at, $2)
		WHERE account_id = $1`, accountID, at)
	return err
}

func scanSession(row rowScanner) (Session, error) {
	var session Session
	var revokedAt sql.NullTime
	err := row.Scan(&session.ID, &session.AccountID, &session.RefreshTokenHash,
		&session.CreatedAt, &session.ExpiresAt, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, err
	}
	if revokedAt.Valid {
		session.RevokedAt = &revokedAt.Time
	}
	return session, nil
}

func mapSessionInsertError(err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrSessionExists
	}
	return fmt.Errorf("persist refresh session: %w", err)
}

var (
	_ Repository   = (*PostgresRepository)(nil)
	_ SessionStore = (*PostgresSessionStore)(nil)
)
