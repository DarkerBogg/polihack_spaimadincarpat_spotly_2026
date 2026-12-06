// Package maps is a minimal Geoapify client (https://www.geoapify.com):
// place search, place details and time zone lookup. Geoapify serves
// OpenStreetMap data and has a free plan (3,000 credits a day, no card).
//
// It is only called when a business searches for or adds a location, never
// on the public search path. Nearby search runs in MariaDB against partner
// locations only, which is both cheaper (no per-search API cost at millions
// of users) and exact (map results would have to be filtered down to our
// partners anyway).
package maps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"receiptreviews/internal/config"
)

// Place is the subset of place data we store in businesses.
type Place struct {
	ID          string // Geoapify place_id
	Name        string
	Address     string
	City        string
	CountryCode string // ISO 3166-1 alpha-2, upper case
	Lat, Lng    float64
	Types       []string // Geoapify categories, e.g. "catering.restaurant"
	Status      string   // not provided by OpenStreetMap; always empty
	TimeZone    string   // IANA zone, e.g. "Europe/Bucharest"; empty if unknown
}

// Errors callers map to client responses.
var (
	ErrPlaceNotFound = errors.New("place not found")
	ErrUpstream      = errors.New("maps API unavailable")
)

// placeIDPattern is what Geoapify place ids look like (long hex strings);
// anything else is rejected before it reaches a URL.
var placeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{10,255}$`)

// ValidPlaceID reports whether id looks like a place id.
func ValidPlaceID(id string) bool { return placeIDPattern.MatchString(id) }

// Client calls the Geoapify API.
type Client struct {
	key     string
	http    *http.Client
	allowed []string // category prefixes accepted as "eat or drink"
	base    string   // overridable in tests
}

// New creates a client.
func New(cfg config.Maps) *Client {
	return &Client{
		key:     cfg.APIKey,
		http:    &http.Client{Timeout: cfg.Timeout.Duration},
		allowed: cfg.AllowedPlaceTypes,
		base:    "https://api.geoapify.com",
	}
}

// IsEatOrDrink reports whether the place is a food or drink venue. A
// configured category matches itself and its subcategories, so "catering"
// covers "catering.restaurant.pizza", "catering.cafe", "catering.bar"...
func (c *Client) IsEatOrDrink(p *Place) bool {
	for _, t := range p.Types {
		for _, a := range c.allowed {
			if t == a || strings.HasPrefix(t, a+".") {
				return true
			}
		}
	}
	return false
}

// timezoneJSON is Geoapify's time zone object.
type timezoneJSON struct {
	Name string `json:"name"`
}

// PlaceDetails fetches one place by the id returned from SearchText.
func (c *Client) PlaceDetails(ctx context.Context, placeID string) (*Place, error) {
	if !ValidPlaceID(placeID) {
		return nil, ErrPlaceNotFound
	}
	q := url.Values{"id": {placeID}}
	var body struct {
		Features []struct {
			Properties struct {
				FeatureType string       `json:"feature_type"`
				PlaceID     string       `json:"place_id"`
				Name        string       `json:"name"`
				Formatted   string       `json:"formatted"`
				City        string       `json:"city"`
				CountryCode string       `json:"country_code"`
				Lat         float64      `json:"lat"`
				Lon         float64      `json:"lon"`
				Categories  []string     `json:"categories"`
				Timezone    timezoneJSON `json:"timezone"`
			} `json:"properties"`
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	status, err := c.get(ctx, "/v2/place-details", q, &body)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound || status == http.StatusBadRequest {
		return nil, ErrPlaceNotFound
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%w: place details status %d", ErrUpstream, status)
	}
	// The "details" feature describes the place itself; other features
	// (when requested) describe its surroundings.
	idx := -1
	for i, f := range body.Features {
		if f.Properties.FeatureType == "details" || (idx == -1 && f.Properties.FeatureType == "") {
			idx = i
		}
	}
	if idx == -1 {
		return nil, ErrPlaceNotFound
	}
	f := body.Features[idx]
	pr := f.Properties
	p := &Place{
		ID: placeID, Name: strings.TrimSpace(pr.Name), Address: pr.Formatted, City: pr.City,
		CountryCode: strings.ToUpper(pr.CountryCode), Lat: pr.Lat, Lng: pr.Lon,
		Types: pr.Categories, TimeZone: pr.Timezone.Name,
	}
	if p.Lat == 0 && p.Lng == 0 && f.Geometry.Type == "Point" {
		var pt []float64 // GeoJSON order: [lon, lat]
		if json.Unmarshal(f.Geometry.Coordinates, &pt) == nil && len(pt) == 2 {
			p.Lng, p.Lat = pt[0], pt[1]
		}
	}
	if p.Name == "" {
		// An unnamed map object cannot be shown or matched against receipts.
		return nil, ErrPlaceNotFound
	}
	if p.Lat == 0 && p.Lng == 0 {
		return nil, fmt.Errorf("%w: place has no coordinates", ErrUpstream)
	}
	// Fill anything the details response left out from a reverse lookup.
	if len(p.CountryCode) != 2 || p.TimeZone == "" || p.City == "" {
		r, err := c.reverse(ctx, p.Lat, p.Lng)
		if err != nil {
			return nil, err
		}
		if len(p.CountryCode) != 2 {
			p.CountryCode = r.CountryCode
		}
		if p.TimeZone == "" {
			p.TimeZone = r.TimeZone
		}
		if p.City == "" {
			p.City = r.City
		}
	}
	if len(p.CountryCode) != 2 {
		return nil, fmt.Errorf("%w: incomplete place data", ErrUpstream)
	}
	return p, nil
}

// SearchBias optionally centres a search on a point (e.g. the phone's
// position), so "Meron" finds the one in your city first.
type SearchBias struct {
	Lat, Lng float64
}

// geocodeResult is one entry of a /v1/geocode response (format=json).
type geocodeResult struct {
	PlaceID     string       `json:"place_id"`
	Name        string       `json:"name"`
	Formatted   string       `json:"formatted"`
	City        string       `json:"city"`
	CountryCode string       `json:"country_code"`
	Lat         float64      `json:"lat"`
	Lon         float64      `json:"lon"`
	Category    string       `json:"category"`
	Timezone    timezoneJSON `json:"timezone"`
}

// SearchText finds businesses matching a free-text query such as
// "Meron, Str. Horea 12, Cluj-Napoca". Used by business accounts to pick the
// place they want to add.
func (c *Client) SearchText(ctx context.Context, query string, max int, bias *SearchBias) ([]Place, error) {
	q := url.Values{
		"text":   {query},
		"type":   {"amenity"},
		"limit":  {strconv.Itoa(max)},
		"format": {"json"},
	}
	if bias != nil {
		q.Set("bias", "proximity:"+coord(bias.Lng)+","+coord(bias.Lat))
	}
	var body struct {
		Results []geocodeResult `json:"results"`
	}
	status, err := c.get(ctx, "/v1/geocode/search", q, &body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%w: geocode search status %d", ErrUpstream, status)
	}
	out := make([]Place, 0, len(body.Results))
	for _, r := range body.Results {
		if !ValidPlaceID(r.PlaceID) || strings.TrimSpace(r.Name) == "" {
			continue
		}
		p := Place{ID: r.PlaceID, Name: strings.TrimSpace(r.Name), Address: r.Formatted, City: r.City,
			CountryCode: strings.ToUpper(r.CountryCode), Lat: r.Lat, Lng: r.Lon, TimeZone: r.Timezone.Name}
		if r.Category != "" {
			p.Types = []string{r.Category}
		}
		out = append(out, p)
	}
	return out, nil
}

// TimeZone returns the IANA time zone at a coordinate, e.g. "Europe/Bucharest".
func (c *Client) TimeZone(ctx context.Context, lat, lng float64) (string, error) {
	r, err := c.reverse(ctx, lat, lng)
	if err != nil {
		return "", err
	}
	if r.TimeZone == "" {
		return "", fmt.Errorf("%w: no time zone at %v,%v", ErrUpstream, lat, lng)
	}
	return r.TimeZone, nil
}

// reverse looks up the address, country and time zone at a coordinate.
func (c *Client) reverse(ctx context.Context, lat, lng float64) (*Place, error) {
	q := url.Values{"lat": {coord(lat)}, "lon": {coord(lng)}, "format": {"json"}}
	var body struct {
		Results []geocodeResult `json:"results"`
	}
	status, err := c.get(ctx, "/v1/geocode/reverse", q, &body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || len(body.Results) == 0 {
		return nil, fmt.Errorf("%w: reverse geocode status %d", ErrUpstream, status)
	}
	r := body.Results[0]
	p := &Place{City: r.City, CountryCode: strings.ToUpper(r.CountryCode), TimeZone: r.Timezone.Name}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil {
			return nil, fmt.Errorf("%w: unknown time zone %q", ErrUpstream, p.TimeZone)
		}
	}
	return p, nil
}

func coord(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

// get calls path with the query plus the API key and decodes a JSON body
// (up to 1 MiB) when the status is 200. Network failures are wrapped in
// ErrUpstream. The key travels in the URL (Geoapify's only option), so
// errors are stripped of the URL before they can reach a log.
func (c *Client) get(ctx context.Context, path string, q url.Values, dst any) (int, error) {
	q.Set("apiKey", c.key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("%w: %s: %v", ErrUpstream, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst); err != nil {
			return 0, fmt.Errorf("%w: decode: %v", ErrUpstream, err)
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	}
	return resp.StatusCode, nil
}
