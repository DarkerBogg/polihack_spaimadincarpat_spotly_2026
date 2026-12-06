package maps

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"receiptreviews/internal/config"
)

const testPlaceID = "51a5c2f0e2d4b3374059f8b2e7d0aa5d4740f00103f901d2c3b4a500000000c00201"

// fakeGeoapify answers the three endpoints the client uses.
func fakeGeoapify(t *testing.T, detailsBody string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apiKey") != "key" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v2/place-details":
			if q.Get("id") != testPlaceID {
				w.WriteHeader(400)
				return
			}
			w.Write([]byte(detailsBody))
		case "/v1/geocode/search":
			if q.Get("text") != "La Mama" { // simulate an upstream error
				w.WriteHeader(400)
				return
			}
			if q.Get("type") != "amenity" || q.Get("format") != "json" || q.Get("limit") != "5" ||
				q.Get("bias") != "proximity:26.100000,44.400000" {
				t.Errorf("search query = %v", q)
				w.WriteHeader(400)
				return
			}
			w.Write([]byte(`{"results":[
			  {"place_id":"` + testPlaceID + `","name":"La Mama","formatted":"La Mama, Strada Episcopiei 9, București, Romania",
			   "city":"București","country_code":"ro","lat":44.4405,"lon":26.0969,"category":"catering.restaurant",
			   "timezone":{"name":"Europe/Bucharest"}},
			  {"place_id":"bad id!","name":"Broken"},
			  {"place_id":"51ffffffffffffffffff","name":""}]}`))
		case "/v1/geocode/reverse":
			w.Write([]byte(`{"results":[{"city":"București","country_code":"ro","timezone":{"name":"Europe/Bucharest"}}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
}

func newTestClient(base string) *Client {
	c := New(config.Maps{APIKey: "key", Timeout: config.Duration{Duration: time.Second},
		AllowedPlaceTypes: []string{"catering", "commercial.food_and_drink.bakery"}})
	c.base = base
	return c
}

func TestPlaceDetails(t *testing.T) {
	srv := fakeGeoapify(t, `{"type":"FeatureCollection","features":[{"type":"Feature",
	  "properties":{"feature_type":"details","place_id":"`+testPlaceID+`","name":"La Mama",
	    "formatted":"La Mama, Strada Episcopiei 9, București, Romania","city":"București","country_code":"ro",
	    "lat":44.4405,"lon":26.0969,"categories":["catering","catering.restaurant","catering.restaurant.romanian"],
	    "timezone":{"name":"Europe/Bucharest"}},
	  "geometry":{"type":"Point","coordinates":[26.0969,44.4405]}}]}`)
	defer srv.Close()
	c := newTestClient(srv.URL)

	p, err := c.PlaceDetails(context.Background(), testPlaceID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "La Mama" || p.CountryCode != "RO" || p.City != "București" || p.Lat != 44.4405 ||
		p.TimeZone != "Europe/Bucharest" {
		t.Errorf("place = %+v", p)
	}
	if !c.IsEatOrDrink(p) { // "catering" covers its subcategories
		t.Error("restaurant not recognised")
	}
	if c.IsEatOrDrink(&Place{Types: []string{"commercial.supermarket", "cateringx"}}) {
		t.Error("non-food place accepted")
	}
	if _, err := c.PlaceDetails(context.Background(), "51missing0000"); err != ErrPlaceNotFound {
		t.Errorf("missing place: %v", err)
	}
	if _, err := c.PlaceDetails(context.Background(), "../../etc"); err != ErrPlaceNotFound {
		t.Errorf("invalid id not rejected: %v", err)
	}
}

// When details lack country, city and time zone, they come from a reverse
// lookup; coordinates may come from the geometry.
func TestPlaceDetailsFallbacks(t *testing.T) {
	srv := fakeGeoapify(t, `{"features":[{"properties":{"feature_type":"details","name":"Cafe X",
	  "categories":["catering.cafe"]},"geometry":{"type":"Point","coordinates":[26.1,44.4]}}]}`)
	defer srv.Close()
	p, err := newTestClient(srv.URL).PlaceDetails(context.Background(), testPlaceID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Lat != 44.4 || p.Lng != 26.1 || p.CountryCode != "RO" || p.TimeZone != "Europe/Bucharest" || p.City != "București" {
		t.Errorf("place = %+v", p)
	}
}

func TestPlaceDetailsUnnamed(t *testing.T) {
	srv := fakeGeoapify(t, `{"features":[{"properties":{"feature_type":"details","lat":1,"lon":2}}]}`)
	defer srv.Close()
	if _, err := newTestClient(srv.URL).PlaceDetails(context.Background(), testPlaceID); err != ErrPlaceNotFound {
		t.Errorf("unnamed place: %v", err)
	}
}

func TestSearchTextAndTimeZone(t *testing.T) {
	srv := fakeGeoapify(t, `{}`)
	defer srv.Close()
	c := newTestClient(srv.URL)

	got, err := c.SearchText(context.Background(), "La Mama", 5, &SearchBias{Lat: 44.4, Lng: 26.1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != testPlaceID || got[0].CountryCode != "RO" ||
		len(got[0].Types) != 1 || got[0].Types[0] != "catering.restaurant" {
		t.Errorf("places = %+v", got)
	}
	if _, err := c.SearchText(context.Background(), "other", 5, nil); err == nil {
		t.Error("upstream 400 not reported")
	}
	zone, err := c.TimeZone(context.Background(), 44.44, 26.09)
	if err != nil || zone != "Europe/Bucharest" {
		t.Errorf("zone = %q %v", zone, err)
	}
}

// The API key is in the URL, so network errors must not repeat the URL.
func TestErrorsHideAPIKey(t *testing.T) {
	c := newTestClient("http://127.0.0.1:1") // nothing listens here
	c.key = "secret-key-123"
	_, err := c.TimeZone(context.Background(), 1, 2)
	if !errors.Is(err, ErrUpstream) || strings.Contains(err.Error(), "secret-key-123") {
		t.Errorf("err = %v", err)
	}
}
