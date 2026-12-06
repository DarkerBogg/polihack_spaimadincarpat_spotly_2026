// Package server assembles the HTTP API: every route, its access rule and
// its rate limit are listed in one table in this file, so the whole surface
// can be reviewed at a glance.
package server

import (
	"context"
	"net/http"
	"time"

	"receiptreviews/internal/accounts"
	"receiptreviews/internal/auth"
	"receiptreviews/internal/config"
	"receiptreviews/internal/coupons"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/locations"
	"receiptreviews/internal/ratelimit"
	"receiptreviews/internal/reviews"
)

// Deps are the handlers and services the routes need.
type Deps struct {
	Config    *config.Config
	DB        *db.DB
	Tokens    *auth.Tokens
	Accounts  *accounts.Handler
	Active    auth.ActiveChecker
	Locations *locations.Handler
	Reviews   *reviews.Handler
	Coupons   *coupons.Handler
}

// New returns the complete HTTP handler.
func New(d Deps) http.Handler {
	rl := d.Config.RateLimits
	byIP := func(r *http.Request) string { return httpx.ClientIP(r.Context()) }
	byAccount := func(r *http.Request) string {
		if p, ok := auth.FromContext(r.Context()); ok {
			return p.Key()
		}
		return ""
	}

	// Rate limiters (token buckets, per server process).
	ipLimit := ratelimit.Middleware(ratelimit.New(rl.PerIPPerMinute, time.Minute), time.Minute, byIP)
	loginIP := ratelimit.Middleware(ratelimit.New(rl.LoginPerMinute, time.Minute), time.Minute, byIP)
	writes := ratelimit.Middleware(ratelimit.New(rl.PerAccountPerMinute, time.Minute), time.Minute, byAccount)
	uploads := ratelimit.Middleware(ratelimit.New(rl.UploadsPerHour, time.Hour), 10*time.Minute, byAccount)
	redeems := ratelimit.Middleware(ratelimit.New(rl.RedeemPerMinute, time.Minute), time.Minute, byAccount)

	// Access rules.
	user := auth.Require(d.Active, auth.TypeUser)
	business := auth.Require(d.Active, auth.TypeBusiness)

	mux := http.NewServeMux()
	route := func(pattern string, h httpx.HandlerFunc, mw ...httpx.Middleware) {
		mux.Handle(pattern, httpx.Chain(httpx.H(h), mw...))
	}

	// ---- Health (load balancer probes) -------------------------------------
	route("GET /healthz", func(w http.ResponseWriter, r *http.Request) error {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	})
	route("GET /readyz", func(w http.ResponseWriter, r *http.Request) error {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.DB.Primary.PingContext(ctx); err != nil {
			return httpx.Unavailable("db_unavailable", "Database unreachable.")
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
		return nil
	})

	// ---- Public: anyone, logged in or not (read only) ----------------------
	route("GET /v1/locations", d.Locations.Search)
	route("GET /v1/locations/{id}", d.Locations.Get)
	route("GET /v1/locations/{id}/reviews", d.Locations.Reviews)

	// ---- Authentication ----------------------------------------------------
	route("POST /v1/auth/users/register", d.Accounts.RegisterUser, loginIP)
	route("POST /v1/auth/businesses/register", d.Accounts.RegisterBusiness, loginIP)
	route("POST /v1/auth/login", d.Accounts.Login, loginIP)
	route("POST /v1/auth/refresh", d.Accounts.Refresh, loginIP)
	route("POST /v1/auth/logout", d.Accounts.Logout)

	// ---- Users -------------------------------------------------------------
	route("GET /v1/me", d.Accounts.GetMe, user)
	route("PATCH /v1/me", d.Accounts.UpdateMe, user, writes)
	route("DELETE /v1/me", d.Accounts.DeleteMe, user, writes)
	route("GET /v1/me/reviews", d.Reviews.ListMine, user)
	route("GET /v1/me/coupons", d.Coupons.ListMine, user)
	route("POST /v1/reviews", d.Reviews.Create, user, writes, uploads)
	route("PATCH /v1/reviews/{id}", d.Reviews.Update, user, writes) // author only (checked in service)
	route("DELETE /v1/reviews/{id}", d.Reviews.Delete, user, writes)

	// ---- Business accounts -------------------------------------------------
	route("GET /v1/business/me", d.Accounts.GetBusinessMe, business)
	route("PATCH /v1/business/me", d.Accounts.UpdateBusinessMe, business, writes)
	route("DELETE /v1/business/me", d.Accounts.DeleteBusinessMe, business, writes)
	route("GET /v1/business/places", d.Locations.SearchPlaces, business, writes) // uses maps API credits: per-account limit
	route("GET /v1/business/locations", d.Locations.ListOwned, business)
	route("POST /v1/business/locations", d.Locations.Claim, business, writes, uploads)
	route("PATCH /v1/business/locations/{id}", d.Locations.Update, business, writes) // owner only
	route("DELETE /v1/business/locations/{id}", d.Locations.Remove, business, writes)
	route("POST /v1/business/coupons/redeem", d.Coupons.Redeem, business, redeems)

	// Anything else: JSON 404 instead of net/http's plain-text page.
	route("/", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.NotFound("not_found", "No such endpoint.")
	})

	// Outermost first: every request is recovered, tagged, attributed to a
	// client IP, logged, given security headers, IP-rate-limited and
	// (optionally) authenticated before reaching its route.
	return httpx.Chain(mux,
		httpx.WithRecover,
		httpx.WithRequestID,
		httpx.WithClientIP(d.Config.Server.TrustedNets()),
		httpx.WithAccessLog,
		httpx.WithSecurityHeaders,
		httpx.WithCORS(d.Config.Server.CORSAllowedOrigins),
		ipLimit,
		d.Tokens.Authenticate,
	)
}
