package locations

import (
	"net/http"
	"strconv"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/maps"
)

// Handler exposes locations over HTTP.
type Handler struct {
	svc            *Service
	maxUploadBytes int64
}

// NewHandler creates the handler.
func NewHandler(s *Service, maxUploadBytes int64) *Handler {
	return &Handler{svc: s, maxUploadBytes: maxUploadBytes}
}

// publicCacheSeconds lets CDNs and the app cache anonymous reads briefly.
const publicCacheSeconds = 30

// cacheIfAnonymous enables public caching for logged-out callers only.
func cacheIfAnonymous(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.FromContext(r.Context()); !ok {
		httpx.PublicCache(w, publicCacheSeconds)
	}
}

// Search handles
//
//	GET /v1/locations?lat=44.43&lng=26.10&radius_m=2000[&q=meron]
//	GET /v1/locations?city=Cluj-Napoca[&q=meron]
//
// Returns the top partner locations near a point or in a city, best score
// first. q optionally filters by name. Coordinates win when both are sent.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) error {
	qs := r.URL.Query()
	var (
		list []Location
		err  error
	)
	switch {
	case qs.Get("lat") != "" && qs.Get("lng") != "":
		lat, err := httpx.QueryFloat(r, "lat", 0)
		if err != nil {
			return err
		}
		lng, err := httpx.QueryFloat(r, "lng", 0)
		if err != nil {
			return err
		}
		radius, err := httpx.QueryFloat(r, "radius_m", 0)
		if err != nil {
			return err
		}
		list, err = h.svc.Search(r.Context(), lat, lng, radius, qs.Get("q"))
		if err != nil {
			return err
		}
	case qs.Get("city") != "":
		list, err = h.svc.SearchCity(r.Context(), qs.Get("city"), qs.Get("q"))
		if err != nil {
			return err
		}
	default:
		return httpx.BadRequest("invalid_coordinates", "Send lat and lng, or city.")
	}
	cacheIfAnonymous(w, r)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"locations": list})
	return nil
}

// Get handles GET /v1/locations/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	d, err := h.svc.Get(r.Context(), id)
	if err != nil {
		return err
	}
	cacheIfAnonymous(w, r)
	httpx.WriteJSON(w, http.StatusOK, d)
	return nil
}

// Reviews handles GET /v1/locations/{id}/reviews?limit=20&cursor=<next_cursor>.
func (h *Handler) Reviews(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	limit, err := httpx.QueryInt(r, "limit", 20, 1, 50)
	if err != nil {
		return err
	}
	// Snap to the page sizes the cache knows how to invalidate.
	switch {
	case limit <= 10:
		limit = 10
	case limit <= 20:
		limit = 20
	default:
		limit = 50
	}
	var cursor uint32
	if c := r.URL.Query().Get("cursor"); c != "" {
		v, err := strconv.ParseUint(c, 10, 32)
		if err != nil {
			return httpx.BadRequest("invalid_cursor", "cursor must be a value returned as next_cursor.")
		}
		cursor = uint32(v)
	}
	page, err := h.svc.Reviews(r.Context(), id, cursor, limit)
	if err != nil {
		return err
	}
	cacheIfAnonymous(w, r)
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}

// ListOwned handles GET /v1/business/locations.
func (h *Handler) ListOwned(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.ListOwned(r.Context(), auth.MustFromContext(r.Context()).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"locations": list})
	return nil
}

// SearchPlaces handles GET /v1/business/places?q=Meron+Cluj[&lat=&lng=].
// It lets a business account find the map place it wants to add, without
// the app needing its own maps API key. lat/lng optionally bias results
// towards the phone's position.
func (h *Handler) SearchPlaces(w http.ResponseWriter, r *http.Request) error {
	var bias *maps.SearchBias
	if qs := r.URL.Query(); qs.Get("lat") != "" && qs.Get("lng") != "" {
		lat, err := httpx.QueryFloat(r, "lat", 0)
		if err != nil {
			return err
		}
		lng, err := httpx.QueryFloat(r, "lng", 0)
		if err != nil {
			return err
		}
		if !validCoords(lat, lng) {
			return httpx.BadRequest("invalid_coordinates", "lat must be -90..90 and lng -180..180.")
		}
		bias = &maps.SearchBias{Lat: lat, Lng: lng}
	}
	list, err := h.svc.SearchPlaces(r.Context(), r.URL.Query().Get("q"), bias)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"places": list})
	return nil
}

// Claim handles POST /v1/business/locations (multipart/form-data):
//
//	place_id         place id from GET /v1/business/places (required)
//	registration_id  company id such as CUI or VAT number (optional)
//	receipt          photo of a recent receipt from this place (required)
func (h *Handler) Claim(w http.ResponseWriter, r *http.Request) error {
	up, err := httpx.ReadUpload(w, r, "receipt", h.maxUploadBytes)
	if err != nil {
		return err
	}
	o, err := h.svc.Claim(r.Context(), ClaimInput{
		AccountID:      auth.MustFromContext(r.Context()).ID,
		PlaceID:        up.Fields["place_id"],
		RegistrationID: up.Fields["registration_id"],
		Receipt:        up.File,
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, o)
	return nil
}

// Update handles PATCH /v1/business/locations/{id}.
// Body: {"registration_id": "RO123", "refresh_from_maps": true}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	o, err := h.svc.Update(r.Context(), auth.MustFromContext(r.Context()).ID, id, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, o)
	return nil
}

// Remove handles DELETE /v1/business/locations/{id}.
// Returns {"deleted": true} or {"deleted": false, "detached": true}.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	deleted, err := h.svc.Remove(r.Context(), auth.MustFromContext(r.Context()).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": deleted, "detached": !deleted})
	return nil
}
