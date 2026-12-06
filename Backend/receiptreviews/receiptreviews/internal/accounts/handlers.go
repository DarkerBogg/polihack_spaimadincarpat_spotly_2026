package accounts

import (
	"net/http"
	"strings"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/ratelimit"
)

// Handler exposes the account service over HTTP. Routes are registered in
// internal/server/routes.go.
type Handler struct {
	svc *Service
	// perLogin limits attempts per login name, on top of the per-IP limit on
	// the route, so a botnet spread over many IPs still cannot brute-force one
	// account quickly.
	perLogin ratelimit.Limiter
}

// NewHandler creates the handler.
func NewHandler(s *Service, perLogin ratelimit.Limiter) *Handler {
	return &Handler{svc: s, perLogin: perLogin}
}

// RegisterUser handles POST /v1/auth/users/register.
// Body: {"username","email","password"} -> 201 TokenPair.
func (h *Handler) RegisterUser(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Email, Password string }
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	tp, err := h.svc.RegisterUser(r.Context(), in.Username, in.Email, in.Password)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, tp)
	return nil
}

// RegisterBusiness handles POST /v1/auth/businesses/register.
// Body: {"email","password","receipt_name"} -> 201 TokenPair.
func (h *Handler) RegisterBusiness(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		ReceiptName string `json:"receipt_name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	tp, err := h.svc.RegisterBusiness(r.Context(), in.Email, in.Password, in.ReceiptName)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, tp)
	return nil
}

// LoginBody is the body of POST /v1/auth/login.
type LoginBody struct {
	AccountType auth.AccountType `json:"account_type"` // "user" or "business"
	Login       string           `json:"login"`        // username or email
	Password    string           `json:"password"`
}

// Login handles POST /v1/auth/login -> 200 TokenPair.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) error {
	var in LoginBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if !h.perLogin.Allow(strings.ToLower(strings.TrimSpace(in.Login))) {
		w.Header().Set("Retry-After", "60")
		return httpx.TooMany("rate_limited", "Too many login attempts. Try again in a minute.")
	}
	tp, err := h.svc.Login(r.Context(), in.AccountType, in.Login, in.Password)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, tp)
	return nil
}

// Refresh handles POST /v1/auth/refresh. Body: {"refresh_token"} -> TokenPair.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	tp, err := h.svc.Refresh(r.Context(), in.RefreshToken)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, tp)
	return nil
}

// Logout handles POST /v1/auth/logout. Body: {"refresh_token", "all"} -> 204.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		RefreshToken string `json:"refresh_token"`
		All          bool   `json:"all"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := h.svc.Logout(r.Context(), in.RefreshToken, in.All); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// GetMe handles GET /v1/me (user).
func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) error {
	u, err := h.svc.GetUser(r.Context(), auth.MustFromContext(r.Context()).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, u)
	return nil
}

// UpdateMe handles PATCH /v1/me (user). Body: UserPatch. When the password
// changed, the response includes new tokens: {"user":..., "tokens":...}.
func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) error {
	var in UserPatch
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, tp, err := h.svc.UpdateUser(r.Context(), auth.MustFromContext(r.Context()).ID, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": u, "tokens": tp})
	return nil
}

// DeleteMe handles DELETE /v1/me (user). Body: {"password"} -> 204.
func (h *Handler) DeleteMe(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Password string }
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := h.svc.DeleteUser(r.Context(), auth.MustFromContext(r.Context()).ID, in.Password); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// GetBusinessMe handles GET /v1/business/me.
func (h *Handler) GetBusinessMe(w http.ResponseWriter, r *http.Request) error {
	a, err := h.svc.GetBusinessAccount(r.Context(), auth.MustFromContext(r.Context()).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, a)
	return nil
}

// UpdateBusinessMe handles PATCH /v1/business/me. Body: BusinessPatch.
func (h *Handler) UpdateBusinessMe(w http.ResponseWriter, r *http.Request) error {
	var in BusinessPatch
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	a, tp, err := h.svc.UpdateBusinessAccount(r.Context(), auth.MustFromContext(r.Context()).ID, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"account": a, "tokens": tp})
	return nil
}

// DeleteBusinessMe handles DELETE /v1/business/me. Body: {"password"} -> 204.
func (h *Handler) DeleteBusinessMe(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Password string }
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := h.svc.DeleteBusinessAccount(r.Context(), auth.MustFromContext(r.Context()).ID, in.Password); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
