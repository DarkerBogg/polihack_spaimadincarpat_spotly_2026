// Package locations serves the public map (nearby partner search, location
// details, reviews of a location) and lets business accounts add, claim,
// update and remove their locations.
package locations

import (
	"fmt"
	"math"
)

// metersPerDegreeLat is the length of one degree of latitude (nearly
// constant over the globe).
const metersPerDegreeLat = 111_320.0

// box is a latitude/longitude rectangle.
type box struct{ minLat, maxLat, minLng, maxLng float64 }

// boundingBox returns the rectangle enclosing the circle of radius r metres
// around (lat, lng). Search uses it as a cheap pre-filter before the exact
// circle test (ST_Distance_Sphere).
//
// Near the poles or across the antimeridian the box is clamped, which can
// only miss places in those regions (e.g. across the 180th meridian in Fiji).
func boundingBox(lat, lng, r float64) box {
	dLat := r / metersPerDegreeLat
	cos := math.Cos(lat * math.Pi / 180)
	dLng := 180.0
	if cos > 1e-6 {
		dLng = math.Min(r/(metersPerDegreeLat*cos), 180)
	}
	return box{
		minLat: math.Max(lat-dLat, -90), maxLat: math.Min(lat+dLat, 90),
		minLng: math.Max(lng-dLng, -180), maxLng: math.Min(lng+dLng, 180),
	}
}

// boundingBoxWKT is boundingBox as a WKT polygon, for spatial functions.
func boundingBoxWKT(lat, lng, r float64) string {
	b := boundingBox(lat, lng, r)
	minLat, maxLat, minLng, maxLng := b.minLat, b.maxLat, b.minLng, b.maxLng
	// MariaDB POINTs are (x=longitude y=latitude).
	return fmt.Sprintf("POLYGON((%[1]f %[3]f,%[2]f %[3]f,%[2]f %[4]f,%[1]f %[4]f,%[1]f %[3]f))",
		minLng, maxLng, minLat, maxLat)
}

// validCoords checks a latitude/longitude pair.
func validCoords(lat, lng float64) bool {
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 &&
		!math.IsNaN(lat) && !math.IsNaN(lng)
}
