package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"receiptreviews/internal/accounts"
	"receiptreviews/internal/auth"
	"receiptreviews/internal/config"
	"receiptreviews/internal/coupons"
	"receiptreviews/internal/locations"
	"receiptreviews/internal/reviews"
)

// TestAccessRules checks the route table's guards without a database: every
// request here is decided by middleware before any handler runs.
func TestAccessRules(t *testing.T) {
	cfg := config.Defaults()
	tokens := auth.NewTokens(strings.Repeat("s", 32), "", "test", time.Minute)
	active := func(ctx context.Context, p auth.Principal) (bool, error) { return p.ID != 99, nil }
	h := New(Deps{
		Config: cfg, Tokens: tokens, Active: active,
		Accounts: &accounts.Handler{}, Locations: &locations.Handler{},
		Reviews: &reviews.Handler{}, Coupons: &coupons.Handler{},
	})
	userTok, _ := tokens.Issue(auth.Principal{Type: auth.TypeUser, ID: 1})
	bizTok, _ := tokens.Issue(auth.Principal{Type: auth.TypeBusiness, ID: 1})
	deletedTok, _ := tokens.Issue(auth.Principal{Type: auth.TypeUser, ID: 99})

	cases := []struct {
		method, path, token string
		want                int
	}{
		{"POST", "/v1/reviews", "", 401},                      // anonymous cannot write
		{"PATCH", "/v1/reviews/1", "", 401},                   // anonymous cannot edit
		{"DELETE", "/v1/business/locations/1", "", 401},       // anonymous cannot remove
		{"POST", "/v1/business/locations", userTok, 403},      // users cannot add locations
		{"POST", "/v1/reviews", bizTok, 403},                  // businesses cannot review
		{"POST", "/v1/business/coupons/redeem", userTok, 403}, // users cannot redeem
		{"GET", "/v1/me", deletedTok, 401},                    // deleted account
		{"GET", "/v1/me", "garbage", 401},                     // bad token
		{"GET", "/v1/business/places?q=x", "", 401},           // anonymous cannot search places
		{"GET", "/v1/business/places?q=x", userTok, 403},      // users cannot search places
		{"GET", "/v1/locations", "", 400},                     // public, but lat/lng or city required
		{"GET", "/v1/nope", "", 404},
		{"GET", "/healthz", "", 200},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s (token=%v): got %d want %d: %s", c.method, c.path, c.token != "", rec.Code, c.want, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s %s: content-type %q", c.method, c.path, ct)
		}
	}
}

// TestRateLimit checks that the per-IP limiter answers 429.
func TestRateLimit(t *testing.T) {
	cfg := config.Defaults()
	cfg.RateLimits.PerIPPerMinute = 3
	tokens := auth.NewTokens(strings.Repeat("s", 32), "", "test", time.Minute)
	h := New(Deps{Config: cfg, Tokens: tokens, Accounts: &accounts.Handler{}, Locations: &locations.Handler{},
		Reviews: &reviews.Handler{}, Coupons: &coupons.Handler{}})
	codes := []int{}
	for i := 0; i < 5; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		codes = append(codes, rec.Code)
	}
	if codes[2] != 200 || codes[3] != 429 {
		t.Fatalf("codes = %v", codes)
	}
}

// TestCORS checks preflight handling for allowed and unknown origins, and
// that CORS is off when no origins are configured.
func TestCORS(t *testing.T) {
	newHandler := func(origins ...string) http.Handler {
		cfg := config.Defaults()
		cfg.Server.CORSAllowedOrigins = origins
		tokens := auth.NewTokens(strings.Repeat("s", 32), "", "test", time.Minute)
		return New(Deps{Config: cfg, Tokens: tokens, Accounts: &accounts.Handler{}, Locations: &locations.Handler{},
			Reviews: &reviews.Handler{}, Coupons: &coupons.Handler{}})
	}
	preflight := func(h http.Handler, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodOptions, "/v1/reviews", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	h := newHandler("http://localhost:8081/")
	rec := preflight(h, "http://localhost:8081")
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:8081" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Errorf("allowed origin preflight: %d %v", rec.Code, rec.Header())
	}
	if rec := preflight(h, "https://evil.example"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("unknown origin got CORS headers: %v", rec.Header())
	}
	// Simple request: the header must be on the real response too.
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:8081")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:8081" {
		t.Errorf("simple request: %d %v", rec.Code, rec.Header())
	}

	if rec := preflight(newHandler("*"), "https://anything.example"); rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("wildcard: %v", rec.Header())
	}
	if rec := preflight(newHandler(), "http://localhost:8081"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("CORS should be off with no origins: %v", rec.Header())
	}
}
