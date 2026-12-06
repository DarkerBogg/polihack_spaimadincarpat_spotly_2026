package ocr

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"receiptreviews/internal/config"
)

// TestRecognizeRotatedReceipt runs the real pipeline on a sideways phone
// photo (EXIF orientation 6). Skipped when Tesseract is not installed.
func TestRecognizeRotatedReceipt(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract not installed")
	}
	data, err := os.ReadFile("testdata/receipt_rotated.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if o := jpegOrientation(data); o != 6 {
		t.Fatalf("orientation = %d, want 6", o)
	}
	img, err := Prepare(data, 40_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Gray.Bounds(); b.Dx() >= b.Dy() {
		t.Fatalf("image not rotated upright: %v", b)
	}
	cfg := config.Defaults().OCR
	eng, err := NewTesseract(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res, err := eng.Recognize(context.Background(), img.Gray)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("engine=%s confidence=%.1f took=%s\n%s", res.Engine, res.Confidence, time.Since(start), res.Text)
	for _, want := range []string{"LA MAMA", "0042", "06.12.2026", "69.50"} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("OCR text missing %q", want)
		}
	}
	if res.Confidence < 70 {
		t.Errorf("confidence %.1f below default threshold", res.Confidence)
	}
}

// TestPrepareRejectsGarbage checks that non-images are refused.
func TestPrepareRejectsGarbage(t *testing.T) {
	if _, err := Prepare([]byte("not an image"), 1000); err != ErrUnsupportedImage {
		t.Fatalf("err = %v", err)
	}
}
