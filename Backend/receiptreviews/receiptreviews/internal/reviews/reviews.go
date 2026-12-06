// Package reviews lets users post, edit and delete reviews. Posting requires
// a same-day receipt from the location, read and checked by OCR before
// anything is written.
package reviews

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"receiptreviews/internal/coupons"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/locations"
	"receiptreviews/internal/ocr"
	"receiptreviews/internal/receipt"
	"receiptreviews/internal/storage"
	"receiptreviews/internal/tz"
)

// Limits on review content. The minimum matches the chk_length constraint
// in the schema, so the database and the API never disagree.
const (
	minTextLen = 40
	maxTextLen = 5000
)

// Service implements review operations.
type Service struct {
	db      *db.DB
	locs    *locations.Service
	scanner *receipt.Scanner
	coupons *coupons.Engine
	store   storage.Store
	now     func() time.Time
}

// NewService wires the review service.
func NewService(d *db.DB, l *locations.Service, sc *receipt.Scanner, c *coupons.Engine, st storage.Store) *Service {
	return &Service{db: d, locs: l, scanner: sc, coupons: c, store: st, now: time.Now}
}

// CreateInput is a new review with its receipt photo.
type CreateInput struct {
	UserID     uint32
	BusinessID uint32
	Stars      int
	Text       string
	PriceLevel *int // 1-4, optional
	Receipt    []byte
}

// Created is the result of a successful post.
type Created struct {
	Review         locations.Review `json:"review"`
	CouponsAwarded []coupons.Coupon `json:"coupons_awarded"`
}

// MyReview is one of the caller's own reviews, including its receipt status
// (a moderator can later reject a receipt, which hides the review).
type MyReview struct {
	locations.Review
	BusinessName  string `json:"business_name"`
	ReceiptStatus string `json:"receipt_status"` // verified | rejected | pending
}

// validate checks content fields shared by create and update. Pointers are
// nil when the field is not being changed.
func validate(stars *int, text *string, price *int) error {
	if stars != nil && (*stars < 1 || *stars > 5) {
		return httpx.BadRequest("invalid_stars", "stars must be between 1 and 5.")
	}
	if text != nil {
		*text = strings.TrimSpace(*text)
		if n := utf8.RuneCountInString(*text); n < minTextLen || n > maxTextLen {
			return httpx.BadRequest("invalid_text", "Reviews must be 40 to 5000 characters.")
		}
		if !utf8.ValidString(*text) {
			return httpx.BadRequest("invalid_text", "Review text must be valid UTF-8.")
		}
	}
	if price != nil && *price != 0 && (*price < 1 || *price > 4) {
		return httpx.BadRequest("invalid_price_level", "price_level must be 1 (cheap) to 4 (very expensive).")
	}
	return nil
}

// errDuplicate signals a receipt that was already used.
var errDuplicate = httpx.Conflict(receipt.ReasonDuplicate, receipt.Message(receipt.ReasonDuplicate))

// Create posts a review. Steps, cheapest first, so bad requests cost little:
//  1. validate fields and that the location is an active partner
//  2. reject an exact duplicate photo by hash (no OCR needed)
//  3. OCR and validate the receipt (bounded worker pool)
//  4. one transaction: receipt + review + OCR attempt + coupons
//  5. store the photo
func (s *Service) Create(ctx context.Context, in CreateInput) (*Created, error) {
	if err := validate(&in.Stars, &in.Text, in.PriceLevel); err != nil {
		return nil, err
	}
	target, err := s.locs.ReviewTarget(ctx, in.BusinessID)
	if err != nil {
		return nil, err
	}
	sha := ocr.Hash(in.Receipt)
	var one int
	switch err := s.db.Primary.QueryRowContext(ctx,
		`SELECT 1 FROM receipts WHERE image_sha256 = ?`, sha).Scan(&one); {
	case err == nil:
		return nil, errDuplicate
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}

	scan, err := s.scanner.Read(ctx, in.Receipt, target.CountryCode)
	if err != nil {
		return nil, locations.MapScanErr(err)
	}
	now := s.now()
	loc := tz.Load(target.TimeZone)
	vd := s.scanner.Validator().ForReview(scan.OCR, scan.Fields, receipt.Target{
		Names: target.Names, RegistrationID: target.RegistrationID, Location: loc,
	}, now)
	attempt := receipt.NewAttempt("review", scan, vd)
	attempt.UserID, attempt.BusinessID = in.UserID, in.BusinessID
	if !vd.Accepted {
		s.recordRejected(ctx, attempt)
		return nil, &httpx.DetailedError{
			Err:     httpx.Unprocessable("receipt_rejected", receipt.Message(vd.Reason)),
			Details: map[string]any{"reason": vd.Reason, "confidence": math.Round(scan.OCR.Confidence)},
		}
	}

	var (
		reviewID uint32
		awarded  []coupons.Coupon
	)
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		// Locks the user row: serialises this user's concurrent posts (for
		// exact coupon counting) and confirms the account is still active.
		if err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM users WHERE user_id = ? AND deleted_at IS NULL FOR UPDATE`, in.UserID).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return httpx.Unauthorized("account_inactive", "This account no longer exists.")
			}
			return err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO receipts (user_id, business_id, receipt_number, receipt_date, ocr_raw_text,
			                      total_amount, currency, image_sha256, status, ocr_confidence)
			VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, 'verified', ?)`,
			in.UserID, in.BusinessID, trunc(scan.Fields.ReceiptNumber, 64), vd.ReceiptDate.Format(time.DateOnly),
			scan.OCR.Text, scan.Fields.Total, scan.Fields.Currency, sha,
			strconv.FormatFloat(scan.OCR.Confidence, 'f', 2, 64))
		if db.IsDuplicate(err) { // same paper receipt (uq_receipt) or same photo
			return errDuplicate
		}
		if err != nil {
			return err
		}
		rid, _ := res.LastInsertId()
		res, err = tx.ExecContext(ctx, `
			INSERT INTO reviews (receipt_id, user_id, business_id, post_date, stars, review_text, price_level)
			VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, 0))`,
			rid, in.UserID, in.BusinessID, now.In(loc).Format(time.DateOnly), in.Stars, in.Text, deref(in.PriceLevel))
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		reviewID = uint32(id)
		attempt.ReceiptID = uint32(rid)
		if err := receipt.Record(ctx, tx, attempt); err != nil {
			return err
		}
		awarded, err = s.coupons.IssueAfterReview(ctx, tx, in.UserID, now)
		return err
	})
	if errors.Is(err, errDuplicate) {
		attempt.Accepted, attempt.Reason = false, receipt.ReasonDuplicate
		s.recordRejected(ctx, attempt)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	// Evidence photo. The review is already valid without it (the OCR text
	// is stored), so a storage hiccup is logged rather than failing the post.
	if err := s.store.Put(ctx, storage.ReceiptKey(sha), "image/jpeg", scan.Image.JPEG); err != nil {
		slog.ErrorContext(ctx, "store receipt photo", "err", err, "review_id", reviewID)
	}
	s.locs.Invalidate(in.BusinessID)
	r, err := s.get(ctx, reviewID)
	if err != nil {
		return nil, err
	}
	if awarded == nil {
		awarded = []coupons.Coupon{}
	}
	return &Created{Review: r.Review, CouponsAwarded: awarded}, nil
}

// recordRejected logs a rejected attempt; failure to log never fails the
// request.
func (s *Service) recordRejected(ctx context.Context, a receipt.Attempt) {
	if err := receipt.Record(ctx, s.db.Primary, a); err != nil {
		slog.ErrorContext(ctx, "record ocr attempt", "err", err)
	}
}

// Patch lists editable fields; nil leaves a field unchanged. PriceLevel 0
// clears it.
type Patch struct {
	Stars      *int    `json:"stars"`
	Text       *string `json:"review_text"`
	PriceLevel *int    `json:"price_level"`
}

// Update edits a review. Only its author may do so.
func (s *Service) Update(ctx context.Context, userID, reviewID uint32, p Patch) (*MyReview, error) {
	if err := validate(p.Stars, p.Text, p.PriceLevel); err != nil {
		return nil, err
	}
	sets, args := []string{"edited_at = UTC_TIMESTAMP()"}, []any{}
	if p.Stars != nil {
		sets, args = append(sets, "stars = ?"), append(args, *p.Stars)
	}
	if p.Text != nil {
		sets, args = append(sets, "review_text = ?"), append(args, *p.Text)
	}
	if p.PriceLevel != nil {
		sets, args = append(sets, "price_level = NULLIF(?, 0)"), append(args, *p.PriceLevel)
	}
	if len(sets) == 1 {
		return nil, httpx.BadRequest("nothing_to_update", "Send stars, review_text or price_level.")
	}
	res, err := s.db.Primary.ExecContext(ctx,
		`UPDATE reviews SET `+strings.Join(sets, ", ")+` WHERE rec_id = ? AND user_id = ?`,
		append(args, reviewID, userID)...)
	if db.IsTriggerSignal(err) { // reviews_need_verified_update
		return nil, httpx.Conflict("receipt_rejected", "This review's receipt was rejected, so it can no longer be edited.")
	}
	if db.IsCheckViolation(err) {
		return nil, httpx.BadRequest("invalid_review", "The review does not meet the content rules.")
	}
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, s.notMine(ctx, reviewID)
	}
	r, err := s.get(ctx, reviewID)
	if err == nil {
		s.locs.Invalidate(r.BusinessID)
	}
	return r, err
}

// Delete removes a review. Only its author may do so. The receipt stays, so
// it cannot be used again for a new review.
func (s *Service) Delete(ctx context.Context, userID, reviewID uint32) error {
	var businessID uint32
	err := s.db.Primary.QueryRowContext(ctx,
		`SELECT business_id FROM reviews WHERE rec_id = ? AND user_id = ?`, reviewID, userID).Scan(&businessID)
	if errors.Is(err, sql.ErrNoRows) {
		return s.notMine(ctx, reviewID)
	}
	if err != nil {
		return err
	}
	if _, err := s.db.Primary.ExecContext(ctx,
		`DELETE FROM reviews WHERE rec_id = ? AND user_id = ?`, reviewID, userID); err != nil {
		return err
	}
	s.locs.Invalidate(businessID)
	return nil
}

// notMine distinguishes "no such review" (404) from "someone else's" (403).
// Review ids are public (they appear in listings), so this leaks nothing.
func (s *Service) notMine(ctx context.Context, reviewID uint32) error {
	var one int
	err := s.db.Primary.QueryRowContext(ctx, `SELECT 1 FROM reviews WHERE rec_id = ?`, reviewID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.NotFound("review_not_found", "Review not found.")
	}
	if err != nil {
		return err
	}
	return httpx.Forbidden("not_author", "Only the author can change this review.")
}

const myCols = locations.ReviewCols + `, b.business_name, rc.status`

const myJoins = ` FROM reviews rv
	JOIN receipts rc ON rc.receipt_id = rv.receipt_id
	JOIN users u ON u.user_id = rv.user_id
	JOIN businesses b ON b.business_id = rv.business_id`

// scanMine reads myCols.
func scanMine(sc interface{ Scan(...any) error }) (*MyReview, error) {
	var (
		m      MyReview
		extra  = []any{&m.BusinessName, &m.ReceiptStatus}
		holder = scanner{sc, extra}
	)
	r, err := locations.ScanReview(holder)
	m.Review = r
	return &m, err
}

// scanner appends extra destinations to a Scan call, so ScanReview can be
// reused for queries that select more columns.
type scanner struct {
	inner interface{ Scan(...any) error }
	extra []any
}

func (s scanner) Scan(dest ...any) error { return s.inner.Scan(append(dest, s.extra...)...) }

// get loads one review from the primary (fresh after a write).
func (s *Service) get(ctx context.Context, id uint32) (*MyReview, error) {
	m, err := scanMine(s.db.Primary.QueryRowContext(ctx, `SELECT `+myCols+myJoins+` WHERE rv.rec_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("review_not_found", "Review not found.")
	}
	return m, err
}

// ListMine returns the caller's reviews, newest first, with keyset paging.
func (s *Service) ListMine(ctx context.Context, userID, cursor uint32, limit int) ([]MyReview, string, error) {
	if cursor == 0 {
		cursor = math.MaxUint32
	}
	rows, err := s.db.Primary.QueryContext(ctx,
		`SELECT `+myCols+myJoins+` WHERE rv.user_id = ? AND rv.rec_id < ? ORDER BY rv.rec_id DESC LIMIT ?`,
		userID, cursor, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []MyReview{}
	for rows.Next() {
		m, err := scanMine(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, *m)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = strconv.FormatUint(uint64(out[limit-1].ReviewID), 10)
	}
	return out, next, rows.Err()
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
