package receipt

import (
	"strings"
	"testing"
	"time"

	"receiptreviews/internal/config"
	"receiptreviews/internal/ocr"
)

// sample is OCR output resembling a Romanian receipt, with typical noise
// ("O" for zero, missing diacritics).
var sample = strings.Split(`LA MAMA S.R.L.
Str. Episcopiei 9, Bucuresti
C.U.I.: RO 1234 5678
BON FISCAL NR: 0042
Data: O6.12.2O26 Ora: 23:45
Ciorba de burta 1 x 18,50
SUBTOTAL 69,50
TOTAL TVA 6,26
TOTAL LEI 69,50
NUMERAR 70,00
REST 0,50
Tel. nr 0721 000 111`, "\n")

func TestParse(t *testing.T) {
	p := NewParser(config.Defaults().Receipt)
	f := p.Parse(sample, "RO")
	if len(f.Dates) == 0 || f.Dates[0].Format(time.DateOnly) != "2026-12-06" {
		t.Errorf("dates = %v", f.Dates)
	}
	if f.ReceiptNumber != "0042" {
		t.Errorf("receipt number = %q", f.ReceiptNumber)
	}
	if f.Total != "69.50" || f.Currency != "RON" {
		t.Errorf("total = %q %q", f.Total, f.Currency)
	}
}

func TestParseUSDateAndDollar(t *testing.T) {
	p := NewParser(config.Defaults().Receipt)
	f := p.Parse([]string{"JOE'S DINER", "Check #A-1187", "12/06/2026 7:02 PM", "Amount Due $1,234.56"}, "US")
	if f.Dates[0].Format(time.DateOnly) != "2026-12-06" {
		t.Errorf("US date = %v", f.Dates)
	}
	if f.ReceiptNumber != "A-1187" {
		t.Errorf("receipt number = %q", f.ReceiptNumber)
	}
	if f.Total != "1234.56" || f.Currency != "USD" {
		t.Errorf("total = %q %q", f.Total, f.Currency)
	}
}

func TestNameScore(t *testing.T) {
	cases := []struct {
		name string
		min  float64
	}{
		{"La Mama SRL", 1},           // legal form ignored
		{"Restaurant La Mamă", 0.66}, // diacritics folded, 2 of 3 words
		{"LAMAMA", 1},                // glued by OCR
		{"Caru' cu Bere", -1},        // different place
	}
	for _, c := range cases {
		s := NameScore(c.name, sample)
		if c.min < 0 && s >= 0.5 {
			t.Errorf("%q matched with %.2f", c.name, s)
		}
		if c.min >= 0 && s < c.min {
			t.Errorf("%q score %.2f < %.2f", c.name, s, c.min)
		}
	}
}

func TestRegistrationID(t *testing.T) {
	text := strings.Join(sample, "\n")
	for _, id := range []string{"RO12345678", "12345678", "ro 1234-5678"} {
		if !HasRegistrationID(id, text) {
			t.Errorf("%q not found", id)
		}
	}
	if HasRegistrationID("87654321", text) || HasRegistrationID("123", text) {
		t.Error("false positive")
	}
}

func TestValidateReview(t *testing.T) {
	cfg := config.Defaults()
	v := NewValidator(cfg.OCR, cfg.Receipt)
	p := NewParser(cfg.Receipt)
	res := &ocr.Result{Lines: sample, Text: strings.Join(sample, "\n"), Confidence: 85}
	f := p.Parse(sample, "RO")
	buc, _ := time.LoadLocation("Europe/Bucharest")
	target := Target{Names: []string{"LA MAMA SRL"}, Location: buc}

	// Same local day: accepted.
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, buc)
	if vd := v.ForReview(res, f, target, now); !vd.Accepted {
		t.Fatalf("same day rejected: %+v", vd)
	}
	// 01:30 the next day, inside the 4h grace window: accepted.
	if vd := v.ForReview(res, f, target, now.Add(5*time.Hour+30*time.Minute)); !vd.Accepted {
		t.Fatalf("grace window rejected: %+v", vd)
	}
	// Next day afternoon: rejected.
	if vd := v.ForReview(res, f, target, now.Add(20*time.Hour)); vd.Reason != ReasonDateMismatch {
		t.Fatalf("next day: %+v", vd)
	}
	// Wrong business, but registration id matches: accepted (owner cannot
	// block reviews by renaming).
	other := Target{Names: []string{"Totally Different"}, RegistrationID: "RO12345678", Location: buc}
	if vd := v.ForReview(res, f, other, now); !vd.Accepted {
		t.Fatalf("registration id match rejected: %+v", vd)
	}
	// Wrong business: rejected.
	if vd := v.ForReview(res, f, Target{Names: []string{"Caru cu Bere"}, Location: buc}, now); vd.Reason != ReasonMerchantMismatch {
		t.Fatalf("wrong business: %+v", vd)
	}
	// Blurry: rejected.
	low := *res
	low.Confidence = 40
	if vd := v.ForReview(&low, f, target, now); vd.Reason != ReasonLowConfidence {
		t.Fatalf("low confidence: %+v", vd)
	}
}

func TestValidateClaim(t *testing.T) {
	cfg := config.Defaults()
	v := NewValidator(cfg.OCR, cfg.Receipt)
	res := &ocr.Result{Lines: sample, Text: strings.Join(sample, "\n"), Confidence: 85}
	f := NewParser(cfg.Receipt).Parse(sample, "RO")
	buc, _ := time.LoadLocation("Europe/Bucharest")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, buc) // 3 days later
	ok := Target{Names: []string{"La Mama SRL"}, RegistrationID: "RO12345678", Location: buc}
	if vd := v.ForClaim(res, f, ok, now); !vd.Accepted {
		t.Fatalf("claim rejected: %+v", vd)
	}
	bad := Target{Names: []string{"La Mama SRL"}, RegistrationID: "RO99999999", Location: buc}
	if vd := v.ForClaim(res, f, bad, now); vd.Reason != ReasonRegistrationID {
		t.Fatalf("wrong id: %+v", vd)
	}
	if vd := v.ForClaim(res, f, ok, now.AddDate(0, 0, 10)); vd.Reason != ReasonTooOld {
		t.Fatalf("old receipt: %+v", vd)
	}
}
