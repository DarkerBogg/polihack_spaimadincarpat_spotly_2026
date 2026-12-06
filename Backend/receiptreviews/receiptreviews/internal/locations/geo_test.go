package locations

import "testing"

func TestBoundingBox(t *testing.T) {
	// 1 km around central Bucharest: about ±0.009° lat and ±0.0126° lng.
	got := boundingBoxWKT(44.4268, 26.1025, 1000)
	want := "POLYGON((26.089921 44.417817,26.115079 44.417817,26.115079 44.435783,26.089921 44.435783,26.089921 44.417817))"
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	// Clamped at the pole and the antimeridian.
	if s := boundingBoxWKT(89.999, 179.9, 50000); s[:9] != "POLYGON((" {
		t.Error(s)
	}
	if validCoords(91, 0) || !validCoords(-90, 180) {
		t.Error("validCoords")
	}
}

func TestBoundingBoxNumeric(t *testing.T) {
	b := boundingBox(44.4268, 26.1025, 1000) // 1 km around Piața Unirii
	if !(b.minLat < 44.4268 && b.maxLat > 44.4268 && b.minLng < 26.1025 && b.maxLng > 26.1025) {
		t.Fatalf("box does not contain its centre: %+v", b)
	}
	if d := (b.maxLat - b.minLat) * metersPerDegreeLat; d < 1999 || d > 2001 {
		t.Errorf("height = %.0f m, want 2000", d)
	}
	if b := boundingBox(89.999, 179.9, 50000); b.maxLat > 90 || b.maxLng > 180 {
		t.Errorf("not clamped: %+v", b)
	}
}
