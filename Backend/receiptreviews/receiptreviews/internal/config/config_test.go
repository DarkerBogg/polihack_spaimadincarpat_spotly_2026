package config

import (
	"strings"
	"testing"
)

// TestExampleConfig loads the shipped example with secrets from the
// environment, proving the file parses and validates.
func TestExampleConfig(t *testing.T) {
	t.Setenv("RR_DB_DSN", "u:p@tcp(localhost:3306)/app_demo")
	t.Setenv("RR_JWT_SECRET", strings.Repeat("x", 40))
	t.Setenv("RR_S3_ACCESS_KEY", "a")
	t.Setenv("RR_S3_SECRET_KEY", "b")
	t.Setenv("RR_MAPS_API_KEY", "k")
	c, err := Load("../../config.example.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Coupons.Rules) != 2 || c.Coupons.Rules[1].At[1] != 25 {
		t.Errorf("coupon rules not parsed: %+v", c.Coupons.Rules)
	}
	if c.OCR.Languages != "ron+eng" || c.Auth.AccessTTL.Minutes() != 15 {
		t.Errorf("values not parsed")
	}
	if len(c.Server.TrustedNets()) != 1 {
		t.Errorf("trusted proxies not parsed")
	}
}

// TestValidateRejectsBadRules checks a few failure modes.
func TestValidateRejectsBadRules(t *testing.T) {
	c := Defaults()
	c.Database.DSN, c.Auth.JWTSecret, c.Maps.APIKey = "x", strings.Repeat("s", 32), "k"
	c.Storage = Storage{Driver: "filesystem", Directory: "/tmp/x"}
	if err := c.Validate(); err != nil {
		t.Fatalf("defaults should validate: %v", err)
	}
	c.Coupons.Rules = []CouponRule{{ID: "a", DiscountPercent: 150, ValidDays: 1, Every: 1}, {ID: "a", DiscountPercent: 5, ValidDays: 1}}
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "discount_percent") || !strings.Contains(err.Error(), "duplicated") ||
		!strings.Contains(err.Error(), "every") {
		t.Fatalf("expected rule errors, got %v", err)
	}
}
