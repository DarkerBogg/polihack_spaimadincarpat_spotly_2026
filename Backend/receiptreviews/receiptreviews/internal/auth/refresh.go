package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"receiptreviews/internal/db"
)

// RefreshStore manages refresh tokens: long-lived, single-use secrets that
// the app trades for a new access token. Only their SHA-256 is stored.
//
// Rotation with reuse detection: every refresh marks the old token used and
// issues a new one in the same "family". If a used token is presented again,
// someone copied it (the real app already moved on), so the whole family is
// revoked and both parties must log in again.
type RefreshStore struct {
	db  *db.DB
	ttl time.Duration
}

// NewRefreshStore creates a store issuing tokens valid for ttl.
func NewRefreshStore(d *db.DB, ttl time.Duration) *RefreshStore {
	return &RefreshStore{db: d, ttl: ttl}
}

// ErrRefreshInvalid is returned for unknown, expired, revoked or reused
// refresh tokens.
var ErrRefreshInvalid = errors.New("refresh token invalid")

// newSecret returns a random token and its storage hash.
func newSecret(n int) (token string, hash []byte, err error) {
	b := make([]byte, n)
	if _, err = rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(token))
	return token, h[:], nil
}

// hashToken returns the storage hash of a presented token.
func hashToken(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

// Create starts a new login session (new family) for p.
func (s *RefreshStore) Create(ctx context.Context, p Principal) (string, time.Time, error) {
	family := make([]byte, 16)
	if _, err := rand.Read(family); err != nil {
		return "", time.Time{}, err
	}
	return s.insert(ctx, s.db.Primary, p, family)
}

// execer is satisfied by *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// insert stores a new token in the given family.
func (s *RefreshStore) insert(ctx context.Context, ex execer, p Principal, family []byte) (string, time.Time, error) {
	token, hash, err := newSecret(32)
	if err != nil {
		return "", time.Time{}, err
	}
	exp := time.Now().UTC().Add(s.ttl)
	_, err = ex.ExecContext(ctx,
		`INSERT INTO refresh_tokens (token_hash, family_id, account_type, account_id, expires_at)
		 VALUES (?, ?, ?, ?, ?)`, hash, family, string(p.Type), p.ID, exp)
	return token, exp, err
}

// Rotate consumes token and returns its owner plus a replacement token.
func (s *RefreshStore) Rotate(ctx context.Context, token string) (Principal, string, time.Time, error) {
	var (
		p       Principal
		newTok  string
		newExp  time.Time
		reused  bool
		family  []byte
		typ     string
		expires time.Time
		revoked sql.NullTime
	)
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		reused = false
		// FOR UPDATE: two simultaneous refreshes with the same token cannot
		// both succeed.
		err := tx.QueryRowContext(ctx,
			`SELECT family_id, account_type, account_id, expires_at, revoked_at
			   FROM refresh_tokens WHERE token_hash = ? FOR UPDATE`, hashToken(token)).
			Scan(&family, &typ, &p.ID, &expires, &revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRefreshInvalid
		}
		if err != nil {
			return err
		}
		p.Type = AccountType(typ)
		now := time.Now().UTC()
		if revoked.Valid {
			reused = true // handled after this transaction
			return ErrRefreshInvalid
		}
		if !now.Before(expires) {
			return ErrRefreshInvalid
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens SET revoked_at = ? WHERE token_hash = ?`, now, hashToken(token)); err != nil {
			return err
		}
		newTok, newExp, err = s.insert(ctx, tx, p, family)
		return err
	})
	if reused {
		// Theft signal: kill the whole session chain.
		_, _ = s.db.Primary.ExecContext(ctx,
			`UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP()
			  WHERE family_id = ? AND revoked_at IS NULL`, family)
	}
	if err != nil {
		return Principal{}, "", time.Time{}, err
	}
	return p, newTok, newExp, nil
}

// Revoke ends the session that token belongs to (logout on one device).
func (s *RefreshStore) Revoke(ctx context.Context, token string) error {
	var family []byte
	err := s.db.Primary.QueryRowContext(ctx,
		`SELECT family_id FROM refresh_tokens WHERE token_hash = ?`, hashToken(token)).Scan(&family)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // unknown token: logging out is idempotent
	}
	if err != nil {
		return err
	}
	_, err = s.db.Primary.ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP()
		  WHERE family_id = ? AND revoked_at IS NULL`, family)
	return err
}

// RevokeAll ends every session of p (logout everywhere, password change,
// account deletion). ex may be a transaction.
func (s *RefreshStore) RevokeAll(ctx context.Context, ex execer, p Principal) error {
	_, err := ex.ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP()
		  WHERE account_type = ? AND account_id = ? AND revoked_at IS NULL`, string(p.Type), p.ID)
	return err
}

// DeleteExpired removes expired rows in small batches so the cleanup job
// never holds long locks on a large table. Returns rows deleted.
func (s *RefreshStore) DeleteExpired(ctx context.Context) (int64, error) {
	var total int64
	for {
		res, err := s.db.Primary.ExecContext(ctx,
			`DELETE FROM refresh_tokens WHERE expires_at < UTC_TIMESTAMP() LIMIT 5000`)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < 5000 {
			return total, nil
		}
	}
}

// Owner returns the account a refresh token belongs to, if it is still
// valid. Used by "log out everywhere".
func (s *RefreshStore) Owner(ctx context.Context, token string) (Principal, error) {
	var (
		p   Principal
		typ string
	)
	err := s.db.Primary.QueryRowContext(ctx,
		`SELECT account_type, account_id FROM refresh_tokens
		  WHERE token_hash = ? AND revoked_at IS NULL AND expires_at > UTC_TIMESTAMP()`,
		hashToken(token)).Scan(&typ, &p.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrRefreshInvalid
	}
	p.Type = AccountType(typ)
	return p, err
}
