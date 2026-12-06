package auth

import (
	"context"
	"net/http"
	"strings"

	"receiptreviews/internal/httpx"
)

type ctxKey struct{}

// FromContext returns the authenticated caller, if any.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// MustFromContext returns the caller on routes guarded by Require. It panics
// if called on an unguarded route, which is a programming error that the
// recover middleware turns into a 500.
func MustFromContext(ctx context.Context) Principal {
	p, ok := FromContext(ctx)
	if !ok {
		panic("auth: MustFromContext on a route without Require")
	}
	return p
}

// Authenticate reads an optional "Authorization: Bearer <token>" header.
// No header means an anonymous caller (allowed on read-only routes). A header
// with a bad or expired token is rejected with 401, so the app knows to
// refresh instead of silently being treated as logged out.
func (t *Tokens) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if h == "" {
			next.ServeHTTP(w, r)
			return
		}
		raw, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			httpx.WriteError(w, r, httpx.Unauthorized("invalid_token", "Use 'Authorization: Bearer <token>'."))
			return
		}
		p, err := t.Parse(strings.TrimSpace(raw))
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			httpx.WriteError(w, r, httpx.Unauthorized("invalid_token", "Your session has expired. Please refresh or log in."))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

// ActiveChecker reports whether an account still exists and is not deleted.
type ActiveChecker func(ctx context.Context, p Principal) (bool, error)

// Require guards a route: the caller must be logged in with one of the given
// account types, and the account must still be active. The active check is a
// single primary-key lookup; it closes the window in which a deleted account
// could keep writing with an access token that has not expired yet. Reads
// that do not need Require never pay for it.
func Require(active ActiveChecker, types ...AccountType) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := FromContext(r.Context())
			if !ok {
				httpx.WriteError(w, r, httpx.Unauthorized("login_required", "Log in to do this."))
				return
			}
			allowed := false
			for _, t := range types {
				allowed = allowed || p.Type == t
			}
			if !allowed {
				httpx.WriteError(w, r, httpx.Forbidden("wrong_account_type",
					"This action needs a "+string(types[0])+" account."))
				return
			}
			ok, err := active(r.Context(), p)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			if !ok {
				httpx.WriteError(w, r, httpx.Unauthorized("account_inactive", "This account no longer exists."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
