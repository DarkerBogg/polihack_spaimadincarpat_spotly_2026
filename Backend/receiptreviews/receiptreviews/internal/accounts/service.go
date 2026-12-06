package accounts

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/storage"
)

// Service implements account operations.
type Service struct {
	db      *db.DB
	hasher  *auth.Hasher
	tokens  *auth.Tokens
	refresh *auth.RefreshStore
	store   storage.Store
}

// NewService wires the account service.
func NewService(d *db.DB, h *auth.Hasher, t *auth.Tokens, r *auth.RefreshStore, s storage.Store) *Service {
	return &Service{db: d, hasher: h, tokens: t, refresh: r, store: s}
}

// TokenPair is returned by register, login and refresh.
type TokenPair struct {
	AccessToken      string           `json:"access_token"`
	AccessExpiresAt  time.Time        `json:"access_expires_at"`
	RefreshToken     string           `json:"refresh_token"`
	RefreshExpiresAt time.Time        `json:"refresh_expires_at"`
	AccountType      auth.AccountType `json:"account_type"`
	AccountID        uint32           `json:"account_id"`
}

// User is a user's own profile.
type User struct {
	UserID      uint32     `json:"user_id"`
	Username    string     `json:"username"`
	Email       string     `json:"email"`
	JoinDate    httpx.Date `json:"join_date"`
	ReviewCount int        `json:"review_count"`
}

// BusinessAccount is a business account's own profile.
type BusinessAccount struct {
	AccountID     uint32    `json:"account_id"`
	Email         string    `json:"email"`
	ReceiptName   string    `json:"receipt_name"`
	CreatedAt     time.Time `json:"created_at"`
	LocationCount int       `json:"location_count"`
}

var (
	errBadLogin      = httpx.Unauthorized("invalid_credentials", "Wrong email/username or password.")
	errBadPassword   = httpx.Unauthorized("invalid_password", "The current password is wrong.")
	errRefresh       = httpx.Unauthorized("invalid_refresh_token", "Please log in again.")
	errUsernameTaken = httpx.Conflict("username_taken", "That username is taken.")
	errEmailTaken    = httpx.Conflict("email_taken", "An account with that email already exists.")
)

// issue creates a fresh access + refresh token pair (a new session).
func (s *Service) issue(ctx context.Context, p auth.Principal) (*TokenPair, error) {
	access, aexp := s.tokens.Issue(p)
	refresh, rexp, err := s.refresh.Create(ctx, p)
	if err != nil {
		return nil, err
	}
	return &TokenPair{access, aexp, refresh, rexp, p.Type, p.ID}, nil
}

// mapDuplicate turns a unique violation on username/email into a 409.
func mapDuplicate(err error) error {
	switch db.DuplicateKey(err) {
	case "username":
		return errUsernameTaken
	case "email":
		return errEmailTaken
	}
	return err
}

// RegisterUser creates a user account and logs it in.
func (s *Service) RegisterUser(ctx context.Context, username, email, password string) (*TokenPair, error) {
	if err := validUsername(username); err != nil {
		return nil, err
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err := validPassword(password, username, email); err != nil {
		return nil, err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return nil, err
	}
	res, err := s.db.Primary.ExecContext(ctx,
		`INSERT INTO users (username, email, password_hash) VALUES (?, ?, ?)`, username, email, hash)
	if err != nil {
		return nil, mapDuplicate(err)
	}
	id, _ := res.LastInsertId()
	return s.issue(ctx, auth.Principal{Type: auth.TypeUser, ID: uint32(id)})
}

// RegisterBusiness creates a business account and logs it in. receiptName
// is the legal name printed on the company's receipts; it is what ownership
// proofs are checked against.
func (s *Service) RegisterBusiness(ctx context.Context, email, password, receiptName string) (*TokenPair, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err := validPassword(password, email); err != nil {
		return nil, err
	}
	receiptName, err = validReceiptName(receiptName)
	if err != nil {
		return nil, err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return nil, err
	}
	res, err := s.db.Primary.ExecContext(ctx,
		`INSERT INTO business_accounts (email, password_hash, receipt_name) VALUES (?, ?, ?)`,
		email, hash, receiptName)
	if err != nil {
		return nil, mapDuplicate(err)
	}
	id, _ := res.LastInsertId()
	return s.issue(ctx, auth.Principal{Type: auth.TypeBusiness, ID: uint32(id)})
}

// Login checks credentials. Users may log in with username or email;
// business accounts with email. Unknown accounts cost the same time as wrong
// passwords, so the response time does not reveal who is registered.
func (s *Service) Login(ctx context.Context, typ auth.AccountType, login, password string) (*TokenPair, error) {
	login = strings.TrimSpace(login)
	if login == "" || password == "" || len(login) > 254 {
		return nil, errBadLogin
	}
	var (
		id   uint32
		hash string
		err  error
	)
	switch typ {
	case auth.TypeUser:
		col := "username"
		if strings.Contains(login, "@") {
			col, login = "email", strings.ToLower(login)
		}
		err = s.db.Primary.QueryRowContext(ctx,
			`SELECT user_id, password_hash FROM users WHERE `+col+` = ? AND deleted_at IS NULL`, login).
			Scan(&id, &hash)
	case auth.TypeBusiness:
		err = s.db.Primary.QueryRowContext(ctx,
			`SELECT account_id, password_hash FROM business_accounts WHERE email = ?`, strings.ToLower(login)).
			Scan(&id, &hash)
	default:
		return nil, httpx.BadRequest("invalid_account_type", `account_type must be "user" or "business".`)
	}
	if errors.Is(err, sql.ErrNoRows) {
		s.hasher.VerifyDummy(ctx, password)
		return nil, errBadLogin
	}
	if err != nil {
		return nil, err
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errBadLogin
	}
	p := auth.Principal{Type: typ, ID: id}
	if rehash { // parameters were raised since this hash was made
		s.storeHash(ctx, p, password)
	}
	return s.issue(ctx, p)
}

// storeHash re-hashes a password with current parameters (best effort).
func (s *Service) storeHash(ctx context.Context, p auth.Principal, password string) {
	h, err := s.hasher.Hash(ctx, password)
	if err == nil {
		_, err = s.db.Primary.ExecContext(ctx, `UPDATE `+table(p)+` SET password_hash = ? WHERE `+idCol(p)+` = ?`, h, p.ID)
	}
	if err != nil {
		slog.WarnContext(ctx, "rehash failed", "err", err)
	}
}

// table and idCol map a principal to its login table. Values are constants,
// never user input, so building SQL with them is safe.
func table(p auth.Principal) string {
	if p.Type == auth.TypeBusiness {
		return "business_accounts"
	}
	return "users"
}

func idCol(p auth.Principal) string {
	if p.Type == auth.TypeBusiness {
		return "account_id"
	}
	return "user_id"
}

// Refresh trades a refresh token for a new pair (rotation).
func (s *Service) Refresh(ctx context.Context, token string) (*TokenPair, error) {
	if token == "" || len(token) > 128 {
		return nil, errRefresh
	}
	p, newRefresh, rexp, err := s.refresh.Rotate(ctx, token)
	if errors.Is(err, auth.ErrRefreshInvalid) {
		return nil, errRefresh
	}
	if err != nil {
		return nil, err
	}
	if ok, err := s.IsActive(ctx, p); err != nil || !ok {
		if err == nil {
			err = errRefresh
		}
		return nil, err
	}
	access, aexp := s.tokens.Issue(p)
	return &TokenPair{access, aexp, newRefresh, rexp, p.Type, p.ID}, nil
}

// Logout ends the session of token, or every session of its owner if all.
func (s *Service) Logout(ctx context.Context, token string, all bool) error {
	if token == "" || len(token) > 128 {
		return nil
	}
	if !all {
		return s.refresh.Revoke(ctx, token)
	}
	p, err := s.refresh.Owner(ctx, token)
	if errors.Is(err, auth.ErrRefreshInvalid) {
		return errRefresh
	}
	if err != nil {
		return err
	}
	return s.refresh.RevokeAll(ctx, s.db.Primary, p)
}

// IsActive reports whether the account exists and is not deleted. Used by
// auth.Require on every guarded route.
func (s *Service) IsActive(ctx context.Context, p auth.Principal) (bool, error) {
	var q string
	if p.Type == auth.TypeUser {
		q = `SELECT 1 FROM users WHERE user_id = ? AND deleted_at IS NULL`
	} else {
		q = `SELECT 1 FROM business_accounts WHERE account_id = ?`
	}
	var one int
	err := s.db.Primary.QueryRowContext(ctx, q, p.ID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// checkPassword verifies the current password of p (for sensitive changes).
func (s *Service) checkPassword(ctx context.Context, p auth.Principal, password string) error {
	var hash string
	if err := s.db.Primary.QueryRowContext(ctx,
		`SELECT password_hash FROM `+table(p)+` WHERE `+idCol(p)+` = ?`, p.ID).Scan(&hash); err != nil {
		return err
	}
	ok, _, err := s.hasher.Verify(ctx, password, hash)
	if err != nil {
		return err
	}
	if !ok {
		return errBadPassword
	}
	return nil
}

// GetUser returns a user's own profile.
func (s *Service) GetUser(ctx context.Context, id uint32) (*User, error) {
	u := &User{UserID: id}
	var joined time.Time
	err := s.db.Primary.QueryRowContext(ctx,
		`SELECT u.username, u.email, u.join_date,
		        (SELECT COUNT(*) FROM reviews rv
		           JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
		          WHERE rv.user_id = u.user_id)
		   FROM users u WHERE u.user_id = ? AND u.deleted_at IS NULL`, id).
		Scan(&u.Username, &u.Email, &joined, &u.ReviewCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("account_not_found", "Account not found.")
	}
	u.JoinDate = httpx.Date(joined)
	return u, err
}

// UserPatch lists the fields a user may change. Nil means unchanged.
// Changing email or password requires CurrentPassword.
type UserPatch struct {
	Username        *string `json:"username"`
	Email           *string `json:"email"`
	NewPassword     *string `json:"new_password"`
	CurrentPassword string  `json:"current_password"`
}

// UpdateUser applies a patch. When the password changes, every session is
// revoked and a fresh token pair for this device is returned.
func (s *Service) UpdateUser(ctx context.Context, id uint32, p UserPatch) (*User, *TokenPair, error) {
	me := auth.Principal{Type: auth.TypeUser, ID: id}
	sets, args := []string{}, []any{}
	if p.Username != nil {
		if err := validUsername(*p.Username); err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "username = ?"), append(args, *p.Username)
	}
	if p.Email != nil || p.NewPassword != nil {
		if err := s.checkPassword(ctx, me, p.CurrentPassword); err != nil {
			return nil, nil, err
		}
	}
	if p.Email != nil {
		e, err := normalizeEmail(*p.Email)
		if err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "email = ?"), append(args, e)
	}
	if p.NewPassword != nil {
		if err := validPassword(*p.NewPassword); err != nil {
			return nil, nil, err
		}
		h, err := s.hasher.Hash(ctx, *p.NewPassword)
		if err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "password_hash = ?"), append(args, h)
	}
	if len(sets) == 0 {
		u, err := s.GetUser(ctx, id)
		return u, nil, err
	}
	var tokens *TokenPair
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE users SET `+strings.Join(sets, ", ")+
			` WHERE user_id = ? AND deleted_at IS NULL`, append(args, id)...)
		if err != nil {
			return mapDuplicate(err)
		}
		if p.NewPassword != nil {
			return s.refresh.RevokeAll(ctx, tx, me)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if p.NewPassword != nil {
		if tokens, err = s.issue(ctx, me); err != nil {
			return nil, nil, err
		}
	}
	u, err := s.GetUser(ctx, id)
	return u, tokens, err
}

// DeleteUser anonymises the account: username, email and password are
// overwritten, sessions revoked, unused coupons deleted and receipt photos
// removed from storage. Reviews stay, shown as "Deleted user", so location
// ratings stay stable. The parsed receipt data stays too: it is the evidence
// behind those reviews and prevents the receipts from being reused.
func (s *Service) DeleteUser(ctx context.Context, id uint32, password string) error {
	me := auth.Principal{Type: auth.TypeUser, ID: id}
	if err := s.checkPassword(ctx, me, password); err != nil {
		return err
	}
	var hashes []string
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		hashes = hashes[:0]
		_, err := tx.ExecContext(ctx,
			`UPDATE users
			    SET username = CONCAT('deleted_', user_id),
			        email = CONCAT('deleted_', user_id, '@deleted.invalid'),
			        password_hash = '!', deleted_at = UTC_TIMESTAMP()
			  WHERE user_id = ? AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM coupons WHERE user_id = ? AND redeemed_at IS NULL`, id); err != nil {
			return err
		}
		if err := s.refresh.RevokeAll(ctx, tx, me); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx,
			`SELECT image_sha256 FROM receipts WHERE user_id = ? AND image_sha256 IS NOT NULL`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				return err
			}
			hashes = append(hashes, h)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	keys := make([]string, len(hashes))
	for i, h := range hashes {
		keys[i] = storage.ReceiptKey(h)
	}
	go s.deleteObjects(keys)
	return nil
}

// deleteObjects removes photos in the background; the account is already
// anonymised, so the user does not wait for storage. Failures are logged for
// manual follow-up.
func (s *Service) deleteObjects(keys []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	for _, k := range keys {
		if err := s.store.Delete(ctx, k); err != nil {
			slog.Error("delete photo", "key", k, "err", err)
		}
	}
}

// GetBusinessAccount returns a business account's own profile.
func (s *Service) GetBusinessAccount(ctx context.Context, id uint32) (*BusinessAccount, error) {
	a := &BusinessAccount{AccountID: id}
	err := s.db.Primary.QueryRowContext(ctx,
		`SELECT email, receipt_name, created_at,
		        (SELECT COUNT(*) FROM businesses b WHERE b.account_id = a.account_id)
		   FROM business_accounts a WHERE account_id = ?`, id).
		Scan(&a.Email, &a.ReceiptName, &a.CreatedAt, &a.LocationCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("account_not_found", "Account not found.")
	}
	return a, err
}

// BusinessPatch lists the fields a business account may change.
type BusinessPatch struct {
	Email           *string `json:"email"`
	ReceiptName     *string `json:"receipt_name"`
	NewPassword     *string `json:"new_password"`
	CurrentPassword string  `json:"current_password"`
}

// UpdateBusinessAccount applies a patch. Every change requires the current
// password because these fields control ownership proofs and logins.
func (s *Service) UpdateBusinessAccount(ctx context.Context, id uint32, p BusinessPatch) (*BusinessAccount, *TokenPair, error) {
	me := auth.Principal{Type: auth.TypeBusiness, ID: id}
	if p.Email == nil && p.ReceiptName == nil && p.NewPassword == nil {
		a, err := s.GetBusinessAccount(ctx, id)
		return a, nil, err
	}
	if err := s.checkPassword(ctx, me, p.CurrentPassword); err != nil {
		return nil, nil, err
	}
	sets, args := []string{}, []any{}
	if p.Email != nil {
		e, err := normalizeEmail(*p.Email)
		if err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "email = ?"), append(args, e)
	}
	if p.ReceiptName != nil {
		n, err := validReceiptName(*p.ReceiptName)
		if err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "receipt_name = ?"), append(args, n)
	}
	if p.NewPassword != nil {
		if err := validPassword(*p.NewPassword); err != nil {
			return nil, nil, err
		}
		h, err := s.hasher.Hash(ctx, *p.NewPassword)
		if err != nil {
			return nil, nil, err
		}
		sets, args = append(sets, "password_hash = ?"), append(args, h)
	}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE business_accounts SET `+strings.Join(sets, ", ")+
			` WHERE account_id = ?`, append(args, id)...); err != nil {
			return mapDuplicate(err)
		}
		if p.NewPassword != nil {
			return s.refresh.RevokeAll(ctx, tx, me)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	var tokens *TokenPair
	if p.NewPassword != nil {
		if tokens, err = s.issue(ctx, me); err != nil {
			return nil, nil, err
		}
	}
	a, err := s.GetBusinessAccount(ctx, id)
	return a, tokens, err
}

// DeleteBusinessAccount removes the account. Its locations stay in the
// database but become unclaimed (businesses.account_id is set to NULL by the
// foreign key), so their reviews and partner status are unaffected and the
// location can be claimed again with a new proof.
func (s *Service) DeleteBusinessAccount(ctx context.Context, id uint32, password string) error {
	me := auth.Principal{Type: auth.TypeBusiness, ID: id}
	if err := s.checkPassword(ctx, me, password); err != nil {
		return err
	}
	var keys []string
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		keys = keys[:0]
		rows, err := tx.QueryContext(ctx,
			`SELECT DISTINCT image_sha256 FROM ocr_attempts
			  WHERE account_id = ? AND purpose = 'claim' AND outcome = 'accepted'`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, storage.ClaimKey(h))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM business_accounts WHERE account_id = ?`, id); err != nil {
			return err
		}
		return s.refresh.RevokeAll(ctx, tx, me)
	})
	if err != nil {
		return err
	}
	go s.deleteObjects(keys)
	return nil
}
