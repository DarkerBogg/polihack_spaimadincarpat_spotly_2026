package reviews

import (
	"net/http"
	"strconv"
	"strings"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/httpx"
)

// Handler exposes reviews over HTTP.
type Handler struct {
	svc            *Service
	maxUploadBytes int64
}

// NewHandler creates the handler.
func NewHandler(s *Service, maxUploadBytes int64) *Handler {
	return &Handler{svc: s, maxUploadBytes: maxUploadBytes}
}

// Create handles POST /v1/reviews (multipart/form-data):
//
//	business_id   location id (required)
//	stars         1-5 (required)
//	review_text   40-5000 characters (required)
//	price_level   1-4 (optional)
//	receipt       photo of today's receipt from the location (required)
//
// 201 -> {"review": {...}, "coupons_awarded": [...]}
// 422 -> receipt_rejected with details.reason (low_confidence, date_mismatch, ...)
// 409 -> duplicate_receipt
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) error {
	up, err := httpx.ReadUpload(w, r, "receipt", h.maxUploadBytes)
	if err != nil {
		return err
	}
	in := CreateInput{UserID: auth.MustFromContext(r.Context()).ID, Text: up.Fields["review_text"], Receipt: up.File}
	bid, err := strconv.ParseUint(strings.TrimSpace(up.Fields["business_id"]), 10, 32)
	if err != nil || bid == 0 {
		return httpx.BadRequest("invalid_business_id", "business_id is required.")
	}
	in.BusinessID = uint32(bid)
	if in.Stars, err = strconv.Atoi(strings.TrimSpace(up.Fields["stars"])); err != nil {
		return httpx.BadRequest("invalid_stars", "stars must be between 1 and 5.")
	}
	if p := strings.TrimSpace(up.Fields["price_level"]); p != "" {
		v, err := strconv.Atoi(p)
		if err != nil {
			return httpx.BadRequest("invalid_price_level", "price_level must be 1 to 4.")
		}
		in.PriceLevel = &v
	}
	out, err := h.svc.Create(r.Context(), in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
	return nil
}

// Update handles PATCH /v1/reviews/{id}.
// Body: {"stars": 4, "review_text": "...", "price_level": 2} (any subset).
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var p Patch
	if err := httpx.DecodeJSON(w, r, &p); err != nil {
		return err
	}
	out, err := h.svc.Update(r.Context(), auth.MustFromContext(r.Context()).ID, id, p)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// Delete handles DELETE /v1/reviews/{id} -> 204.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), auth.MustFromContext(r.Context()).ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ListMine handles GET /v1/me/reviews?limit=20&cursor=<next_cursor>.
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) error {
	limit, err := httpx.QueryInt(r, "limit", 20, 1, 50)
	if err != nil {
		return err
	}
	var cursor uint32
	if c := r.URL.Query().Get("cursor"); c != "" {
		v, err := strconv.ParseUint(c, 10, 32)
		if err != nil {
			return httpx.BadRequest("invalid_cursor", "cursor must be a value returned as next_cursor.")
		}
		cursor = uint32(v)
	}
	list, next, err := h.svc.ListMine(r.Context(), auth.MustFromContext(r.Context()).ID, cursor, limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"reviews": list, "next_cursor": next})
	return nil
}
