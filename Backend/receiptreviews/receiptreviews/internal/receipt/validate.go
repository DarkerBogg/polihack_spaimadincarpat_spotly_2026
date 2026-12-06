package receipt

import (
	"time"

	"receiptreviews/internal/config"
	"receiptreviews/internal/ocr"
)

// Reject reasons. Stable codes: stored in ocr_attempts.reject_reason and
// returned to the app, which can show a tailored message.
const (
	ReasonLowConfidence    = "low_confidence"
	ReasonNoDate           = "no_date"
	ReasonDateMismatch     = "date_mismatch"
	ReasonTooOld           = "too_old"
	ReasonMerchantMismatch = "merchant_mismatch"
	ReasonNoReceiptNumber  = "no_receipt_number"
	ReasonRegistrationID   = "registration_id_mismatch"
	ReasonDuplicate        = "duplicate_receipt"
	ReasonUnreadable       = "unreadable_image"
)

// Messages for the reasons, shown to users.
var reasonMessages = map[string]string{
	ReasonLowConfidence:    "The photo is too blurry or dark to read. Retake it flat, in good light.",
	ReasonNoDate:           "We could not find the date on the receipt.",
	ReasonDateMismatch:     "Only receipts from today can be used for a review.",
	ReasonTooOld:           "The receipt is too old. Use a recent one.",
	ReasonMerchantMismatch: "This receipt does not appear to be from this place.",
	ReasonNoReceiptNumber:  "We could not find the receipt number.",
	ReasonRegistrationID:   "The company registration number is not on the receipt.",
	ReasonDuplicate:        "This receipt has already been used.",
	ReasonUnreadable:       "The file is not a readable JPEG or PNG photo.",
}

// Message returns the user-facing text for a reason code.
func Message(reason string) string { return reasonMessages[reason] }

// Target describes the business a receipt must belong to.
type Target struct {
	// Names the receipt may show: the legal name from business_accounts
	// and the display name from the map. Any one is enough.
	Names          []string
	RegistrationID string         // optional company id; a match is strong evidence
	Location       *time.Location // the business's time zone
}

// Verdict is the outcome of validating one receipt.
type Verdict struct {
	Accepted       bool      `json:"accepted"`
	Reason         string    `json:"reason,omitempty"`
	ReceiptDate    time.Time `json:"receipt_date"`
	NameScore      float64   `json:"name_score"`
	RegistrationOK bool      `json:"registration_id_found"`
}

// Validator applies the acceptance rules.
type Validator struct {
	minConfidence float64
	nameThreshold float64
	graceHours    int
	claimMaxAge   int
}

// NewValidator builds a validator from config.
func NewValidator(o config.OCR, r config.Receipt) *Validator {
	return &Validator{
		minConfidence: o.MinConfidence, nameThreshold: r.NameMatchThreshold,
		graceHours: r.ReviewGraceHours, claimMaxAge: r.ClaimMaxAgeDays,
	}
}

// ForReview accepts a receipt for a user review when it is legible, from the
// target business, dated today in the business's local time (or yesterday
// during the grace hours after midnight) and has a receipt number.
//
// The business is recognised by any of its names OR its registration id, so
// a business cannot block reviews by editing the names it controls.
func (v *Validator) ForReview(res *ocr.Result, f Fields, t Target, now time.Time) Verdict {
	vd := v.merchant(res, t)
	if res.Confidence < v.minConfidence {
		return reject(vd, ReasonLowConfidence)
	}
	if vd.NameScore < v.nameThreshold && !vd.RegistrationOK {
		return reject(vd, ReasonMerchantMismatch)
	}
	if len(f.Dates) == 0 {
		return reject(vd, ReasonNoDate)
	}
	local := now.In(t.Location)
	today := civil(local)
	allowed := []time.Time{today}
	if local.Hour() < v.graceHours {
		allowed = append(allowed, today.AddDate(0, 0, -1))
	}
	date, ok := firstIn(f.Dates, allowed)
	if !ok {
		return reject(vd, ReasonDateMismatch)
	}
	vd.ReceiptDate = date
	if f.ReceiptNumber == "" {
		return reject(vd, ReasonNoReceiptNumber)
	}
	vd.Accepted = true
	return vd
}

// ForClaim accepts a receipt as proof that a business account owns a
// location. Stricter than ForReview: the account's own legal name must be on
// it (Target.Names should hold only that), the registration id too when one
// is known, and it must be recent.
func (v *Validator) ForClaim(res *ocr.Result, f Fields, t Target, now time.Time) Verdict {
	vd := v.merchant(res, t)
	if res.Confidence < v.minConfidence {
		return reject(vd, ReasonLowConfidence)
	}
	if vd.NameScore < v.nameThreshold {
		return reject(vd, ReasonMerchantMismatch)
	}
	if t.RegistrationID != "" && !vd.RegistrationOK {
		return reject(vd, ReasonRegistrationID)
	}
	if len(f.Dates) == 0 {
		return reject(vd, ReasonNoDate)
	}
	today := civil(now.In(t.Location))
	oldest := today.AddDate(0, 0, -v.claimMaxAge)
	for _, d := range f.Dates {
		if !d.Before(oldest) && !d.After(today) {
			vd.ReceiptDate = d
			vd.Accepted = true
			return vd
		}
	}
	return reject(vd, ReasonTooOld)
}

// merchant computes the name score and registration id match.
func (v *Validator) merchant(res *ocr.Result, t Target) Verdict {
	var vd Verdict
	for _, n := range t.Names {
		if s := NameScore(n, res.Lines); s > vd.NameScore {
			vd.NameScore = s
		}
	}
	if t.RegistrationID != "" {
		vd.RegistrationOK = HasRegistrationID(t.RegistrationID, res.Text)
	}
	return vd
}

func reject(vd Verdict, reason string) Verdict { vd.Accepted, vd.Reason = false, reason; return vd }

// civil returns the calendar date of t as midnight UTC, comparable with the
// parsed receipt dates.
func civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// firstIn returns the first candidate that equals one of the allowed dates.
func firstIn(cands, allowed []time.Time) (time.Time, bool) {
	for _, c := range cands {
		for _, a := range allowed {
			if c.Equal(a) {
				return c, true
			}
		}
	}
	return time.Time{}, false
}
