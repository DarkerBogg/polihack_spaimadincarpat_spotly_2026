package receipt

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"receiptreviews/internal/ocr"
)

// Scanner runs the full read pipeline: prepare image -> OCR -> parse fields.
// Validation is separate (Validator) because reviews and business claims
// apply different rules to the same scan.
type Scanner struct {
	engine    ocr.Engine
	parser    *Parser
	validator *Validator
	maxPixels int
}

// NewScanner wires the pipeline.
func NewScanner(e ocr.Engine, p *Parser, v *Validator, maxPixels int) *Scanner {
	return &Scanner{engine: e, parser: p, validator: v, maxPixels: maxPixels}
}

// Validator returns the validator to apply to scans.
func (s *Scanner) Validator() *Validator { return s.validator }

// Scan is everything read from one photo.
type Scan struct {
	Image  *ocr.Prepared
	OCR    *ocr.Result
	Fields Fields
}

// Read prepares and OCRs data. country guides date and currency parsing.
// Errors: ocr.ErrUnsupportedImage (bad file), ocr.ErrBusy (overloaded), or
// an engine failure.
func (s *Scanner) Read(ctx context.Context, data []byte, country string) (*Scan, error) {
	img, err := ocr.Prepare(data, s.maxPixels)
	if err != nil {
		return nil, err
	}
	res, err := s.engine.Recognize(ctx, img.Gray)
	if err != nil {
		return nil, err
	}
	return &Scan{Image: img, OCR: res, Fields: s.parser.Parse(res.Lines, country)}, nil
}

// Attempt is one row of ocr_attempts. Zero ids are stored as NULL.
type Attempt struct {
	Purpose    string // "review" or "claim"
	UserID     uint32
	AccountID  uint32
	BusinessID uint32
	ReceiptID  uint32
	SHA256     string
	Engine     string
	Confidence float64
	Accepted   bool
	Reason     string
	Fields     Fields
	Verdict    Verdict
	RawText    string
}

// Execer is satisfied by *sql.DB and *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// NewAttempt fills an Attempt from a scan and verdict.
func NewAttempt(purpose string, sc *Scan, vd Verdict) Attempt {
	return Attempt{
		Purpose: purpose, SHA256: sc.Image.SHA256, Engine: sc.OCR.Engine,
		Confidence: sc.OCR.Confidence, Accepted: vd.Accepted, Reason: vd.Reason,
		Fields: sc.Fields, Verdict: vd, RawText: sc.OCR.Text,
	}
}

// Record inserts the attempt. Pass a transaction to make it atomic with the
// receipt it produced.
func Record(ctx context.Context, ex Execer, a Attempt) error {
	parsed, _ := json.Marshal(struct {
		Fields  Fields  `json:"fields"`
		Verdict Verdict `json:"verdict"`
	}{a.Fields, a.Verdict})
	outcome := "rejected"
	if a.Accepted {
		outcome = "accepted"
	}
	_, err := ex.ExecContext(ctx,
		`INSERT INTO ocr_attempts (purpose, user_id, account_id, business_id, receipt_id,
		        image_sha256, engine, confidence, outcome, reject_reason, parsed_fields, raw_text)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Purpose, nullID(a.UserID), nullID(a.AccountID), nullID(a.BusinessID), nullID(a.ReceiptID),
		a.SHA256, truncate(a.Engine, 32), fmt.Sprintf("%.2f", a.Confidence), outcome, nullStr(a.Reason),
		string(parsed), a.RawText)
	return err
}

func nullID(id uint32) any {
	if id == 0 {
		return nil
	}
	return id
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
