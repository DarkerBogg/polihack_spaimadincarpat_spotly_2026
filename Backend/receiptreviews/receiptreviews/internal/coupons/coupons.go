// Package coupons rewards users who write reviews with discount coupons.
//
// The rules are configuration (coupons.rules in the config file), not code:
// add, change or remove rewards and restart. Each issued coupon stores a copy
// of its discount, expiry and allowed locations, so a rule change never
// alters coupons people already hold.
package coupons

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/config"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
)

// Coupon is a coupon as shown to its owner or to the redeeming business.
type Coupon struct {
	Code               string     `json:"code"`
	Description        string     `json:"description"`
	DiscountPercent    int        `json:"discount_percent"`
	AllowedBusinessIDs []uint32   `json:"allowed_business_ids"` // null = any partner location
	IssuedAt           time.Time  `json:"issued_at"`
	ExpiresAt          time.Time  `json:"expires_at"`
	RedeemedAt         *time.Time `json:"redeemed_at"`
}

// Engine issues, lists and redeems coupons.
type Engine struct {
	cfg config.Coupons
	db  *db.DB
}

// New creates the engine.
func New(cfg config.Coupons, d *db.DB) *Engine { return &Engine{cfg: cfg, db: d} }

// matches reports whether rule r rewards reaching count reviews.
func matches(r config.CouponRule, count int) bool {
	if r.Every > 0 && count > 0 && count%r.Every == 0 {
		return true
	}
	for _, n := range r.At {
		if n == count {
			return true
		}
	}
	return false
}

// IssueAfterReview runs inside the transaction that created a review, after
// the review row is inserted, so the count includes it. The caller must
// already hold a row lock on the user (SELECT ... FOR UPDATE), which
// serialises one user's concurrent submissions so no milestone is skipped or
// counted twice.
func (e *Engine) IssueAfterReview(ctx context.Context, tx *sql.Tx, userID uint32, now time.Time) ([]Coupon, error) {
	if !e.cfg.Enabled || len(e.cfg.Rules) == 0 {
		return nil, nil
	}
	countExpr := "COUNT(*)"
	if e.cfg.DistinctBusinesses {
		countExpr = "COUNT(DISTINCT rv.business_id)"
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT `+countExpr+` FROM reviews rv
		   JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
		  WHERE rv.user_id = ?`, userID).Scan(&count); err != nil {
		return nil, err
	}
	var issued []Coupon
	for _, r := range e.cfg.Rules {
		if !matches(r, count) {
			continue
		}
		// Already earned at this milestone (e.g. review deleted and re-posted)?
		var exists int
		err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM coupons WHERE user_id = ? AND rule_id = ? AND milestone = ?`,
			userID, r.ID, count).Scan(&exists)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		c, err := e.insert(ctx, tx, userID, r, count, now)
		if err != nil {
			return nil, err
		}
		issued = append(issued, *c)
	}
	return issued, nil
}

// insert creates one coupon, retrying on the (astronomically rare) code
// collision.
func (e *Engine) insert(ctx context.Context, tx *sql.Tx, userID uint32, r config.CouponRule, milestone int, now time.Time) (*Coupon, error) {
	c := &Coupon{
		Description: r.Description, DiscountPercent: r.DiscountPercent,
		IssuedAt: now.UTC().Truncate(time.Second), ExpiresAt: now.UTC().Truncate(time.Second).AddDate(0, 0, r.ValidDays),
	}
	var allowed any // NULL = any partner
	if len(r.BusinessIDs) > 0 {
		c.AllowedBusinessIDs = r.BusinessIDs
		b, _ := json.Marshal(r.BusinessIDs)
		allowed = string(b)
	}
	for attempt := 0; attempt < 3; attempt++ {
		code, err := newCode()
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO coupons (code, user_id, rule_id, milestone, discount_percent, description,
			                      allowed_business_ids, issued_at, expires_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			code, userID, r.ID, milestone, r.DiscountPercent, r.Description, allowed, c.IssuedAt, c.ExpiresAt)
		if db.DuplicateKey(err) == "code" {
			continue
		}
		if err != nil {
			return nil, err
		}
		c.Code = code
		return c, nil
	}
	return nil, errors.New("could not generate a unique coupon code")
}

// codeAlphabet omits look-alike characters (0/O, 1/I/L) so codes are easy to
// read out at a till.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// newCode returns a 12-character random code (about 59 bits of entropy:
// unguessable, and redemption attempts are rate-limited).
func newCode() (string, error) {
	b := make([]byte, 12)
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b), nil
}

// NormalizeCode accepts codes typed with spaces, dashes or lowercase.
func NormalizeCode(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
}

// scanCoupon reads the common column list.
func scanCoupon(sc interface{ Scan(...any) error }) (*Coupon, error) {
	var (
		c       Coupon
		allowed sql.NullString
		used    sql.NullTime
	)
	if err := sc.Scan(&c.Code, &c.Description, &c.DiscountPercent, &allowed, &c.IssuedAt, &c.ExpiresAt, &used); err != nil {
		return nil, err
	}
	if allowed.Valid {
		_ = json.Unmarshal([]byte(allowed.String), &c.AllowedBusinessIDs)
	}
	if used.Valid {
		c.RedeemedAt = &used.Time
	}
	return &c, nil
}

const couponCols = `code, description, discount_percent, allowed_business_ids, issued_at, expires_at, redeemed_at`

// ListForUser returns a user's coupons, newest first: usable ones only, or
// all including used and expired.
func (e *Engine) ListForUser(ctx context.Context, userID uint32, all bool) ([]Coupon, error) {
	q := `SELECT ` + couponCols + ` FROM coupons WHERE user_id = ?`
	if !all {
		q += ` AND redeemed_at IS NULL AND expires_at > UTC_TIMESTAMP()`
	}
	rows, err := e.db.Primary.QueryContext(ctx, q+` ORDER BY issued_at DESC LIMIT 200`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Coupon{}
	for rows.Next() {
		c, err := scanCoupon(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// Redeem marks a coupon used at one of the business account's partner
// locations. The row lock makes double redemption impossible even if the
// same code is scanned at two tills at once.
func (e *Engine) Redeem(ctx context.Context, accountID, businessID uint32, code string) (*Coupon, error) {
	code = NormalizeCode(code)
	if len(code) != 12 {
		return nil, httpx.NotFound("coupon_not_found", "No coupon with that code.")
	}
	var out *Coupon
	err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		var owned int
		err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM businesses b
			   JOIN partners p ON p.business_id = b.business_id AND p.last_relevant_date >= CURRENT_DATE
			  WHERE b.business_id = ? AND b.account_id = ?`, businessID, accountID).Scan(&owned)
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.Forbidden("not_your_location", "Coupons can only be redeemed at your own active partner locations.")
		}
		if err != nil {
			return err
		}
		c, err := scanCoupon(tx.QueryRowContext(ctx,
			`SELECT `+couponCols+` FROM coupons WHERE code = ? FOR UPDATE`, code))
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.NotFound("coupon_not_found", "No coupon with that code.")
		}
		if err != nil {
			return err
		}
		switch {
		case c.RedeemedAt != nil:
			return httpx.Conflict("coupon_used", "This coupon has already been used.")
		case !time.Now().Before(c.ExpiresAt):
			return httpx.Gone("coupon_expired", "This coupon has expired.")
		case c.AllowedBusinessIDs != nil && !contains(c.AllowedBusinessIDs, businessID):
			return httpx.Forbidden("coupon_not_valid_here", "This coupon is not valid at this location.")
		}
		now := time.Now().UTC().Truncate(time.Second)
		if _, err := tx.ExecContext(ctx,
			`UPDATE coupons SET redeemed_at = ?, redeemed_business_id = ? WHERE code = ?`,
			now, businessID, code); err != nil {
			return err
		}
		c.RedeemedAt = &now
		out = c
		return nil
	})
	return out, err
}

func contains(ids []uint32, id uint32) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Handler exposes coupons over HTTP.
type Handler struct{ e *Engine }

// NewHandler creates the handler.
func NewHandler(e *Engine) *Handler { return &Handler{e: e} }

// ListMine handles GET /v1/me/coupons?all=true.
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) error {
	list, err := h.e.ListForUser(r.Context(), auth.MustFromContext(r.Context()).ID, r.URL.Query().Get("all") == "true")
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"coupons": list})
	return nil
}

// Redeem handles POST /v1/business/coupons/redeem.
// Body: {"code": "ABCD-EFGH-JKMN", "business_id": 12} -> 200 Coupon.
func (h *Handler) Redeem(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code       string `json:"code"`
		BusinessID uint32 `json:"business_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.BusinessID == 0 {
		return httpx.BadRequest("invalid_business_id", "business_id is required.")
	}
	c, err := h.e.Redeem(r.Context(), auth.MustFromContext(r.Context()).ID, in.BusinessID, in.Code)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, c)
	return nil
}
