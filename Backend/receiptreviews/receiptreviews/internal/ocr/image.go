// Package ocr turns a receipt photo into text with a confidence score.
//
// Image preparation (this file) happens in pure Go so it behaves the same on
// every OS: decode safely, rotate upright using the EXIF orientation, shrink
// huge photos, re-encode a metadata-free JPEG for storage, and produce a
// contrast-stretched grayscale image for the OCR engine.
package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register PNG decoding
)

// ErrUnsupportedImage is returned for files that are not a JPEG or PNG image,
// or that are unreasonably large once decoded.
var ErrUnsupportedImage = errors.New("unsupported image")

const (
	maxStoredSide = 2400 // longest side kept for storage and OCR
	minOCRSide    = 1400 // smaller photos are upscaled; Tesseract likes ~300 DPI
	jpegQuality   = 85
)

// Prepared is a decoded, upright receipt photo.
type Prepared struct {
	SHA256 string      // hex SHA-256 of the uploaded bytes (duplicate detection)
	JPEG   []byte      // upright, resized, metadata-free JPEG for storage
	Gray   *image.Gray // OCR input
}

// Hash returns the hex SHA-256 of data. Cheap; call it before the expensive
// steps to reject an exact duplicate upload early.
func Hash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Prepare decodes and normalises an uploaded photo. maxPixels guards against
// "decompression bombs": a tiny file that claims enormous dimensions is
// rejected from its header, before any pixel memory is allocated.
func Prepare(data []byte, maxPixels int) (*Prepared, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, ErrUnsupportedImage
	}
	if cfg.Width < 200 || cfg.Height < 200 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrUnsupportedImage
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupportedImage
	}

	// Convert to RGBA once (draw.Draw has fast paths for JPEG's YCbCr);
	// every later step then works on plain byte slices.
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)

	rgba = downscale(rgba, maxStoredSide)
	if format == "jpeg" {
		// Phones save photos sideways and record the rotation in EXIF; Go's
		// decoder ignores it, and OCR on a sideways receipt fails.
		rgba = orient(rgba, jpegOrientation(data))
	}

	// Re-encoding drops all metadata, including the GPS position the phone
	// may have embedded. We never want to store users' locations by accident.
	var out bytes.Buffer
	if err := jpeg.Encode(&out, rgba, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, err
	}

	gray := toGray(rgba)
	stretchContrast(gray)
	if long := max(gray.Rect.Dx(), gray.Rect.Dy()); long < minOCRSide {
		gray = upscale2x(gray)
	}
	return &Prepared{SHA256: Hash(data), JPEG: out.Bytes(), Gray: gray}, nil
}

// downscale shrinks img by an integer factor (box filter: average of each
// k x k block) so its longest side is at most limit. Integer factors keep it
// fast and free of aliasing artefacts that hurt OCR.
func downscale(img *image.RGBA, limit int) *image.RGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	k := (max(w, h) + limit - 1) / limit
	if k <= 1 {
		return img
	}
	nw, nh := w/k, h/k
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	area := uint32(k * k)
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			var r, g, bl, a uint32
			for dy := 0; dy < k; dy++ {
				row := img.Pix[(y*k+dy)*img.Stride+x*k*4:]
				for dx := 0; dx < k; dx++ {
					p := row[dx*4 : dx*4+4]
					r, g, bl, a = r+uint32(p[0]), g+uint32(p[1]), bl+uint32(p[2]), a+uint32(p[3])
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/area), uint8(g/area), uint8(bl/area), uint8(a/area)
		}
	}
	return dst
}

// orient applies an EXIF orientation (1-8) so the image is upright.
func orient(img *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dw, dh := w, h
	if o >= 5 { // orientations 5-8 swap width and height
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // mirrored horizontally
				nx, ny = w-1-x, y
			case 3: // rotated 180
				nx, ny = w-1-x, h-1-y
			case 4: // mirrored vertically
				nx, ny = x, h-1-y
			case 5: // transposed
				nx, ny = y, x
			case 6: // needs 90 degrees clockwise
				nx, ny = h-1-y, x
			case 7: // transversed
				nx, ny = h-1-y, w-1-x
			case 8: // needs 90 degrees counter-clockwise
				nx, ny = y, w-1-x
			}
			copy(dst.Pix[ny*dst.Stride+nx*4:ny*dst.Stride+nx*4+4], img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4])
		}
	}
	return dst
}

// toGray converts to 8-bit luma (ITU-R BT.601 weights).
func toGray(img *image.RGBA) *image.Gray {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	g := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		src := img.Pix[y*img.Stride:]
		dst := g.Pix[y*g.Stride:]
		for x := 0; x < w; x++ {
			p := src[x*4:]
			dst[x] = uint8((299*uint32(p[0]) + 587*uint32(p[1]) + 114*uint32(p[2])) / 1000)
		}
	}
	return g
}

// stretchContrast maps the 1st-99th brightness percentiles to 0-255. Faded
// thermal receipts photographed in dim light become crisp black on white.
func stretchContrast(g *image.Gray) {
	var hist [256]int
	for _, v := range g.Pix {
		hist[v]++
	}
	total := len(g.Pix)
	lo, hi, acc := 0, 255, 0
	for i := 0; i < 256; i++ {
		acc += hist[i]
		if acc > total/100 {
			lo = i
			break
		}
	}
	acc = 0
	for i := 255; i >= 0; i-- {
		acc += hist[i]
		if acc > total/100 {
			hi = i
			break
		}
	}
	if hi-lo < 16 {
		return // nearly uniform image; stretching would only amplify noise
	}
	var lut [256]uint8
	for i := range lut {
		v := (i - lo) * 255 / (hi - lo)
		lut[i] = uint8(min(max(v, 0), 255))
	}
	for i, v := range g.Pix {
		g.Pix[i] = lut[v]
	}
}

// upscale2x doubles the size with bilinear interpolation.
func upscale2x(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	dst := image.NewGray(image.Rect(0, 0, w*2, h*2))
	at := func(x, y int) int { return int(g.Pix[min(y, h-1)*g.Stride+min(x, w-1)]) }
	for y := 0; y < h*2; y++ {
		sy, fy := y/2, y%2
		for x := 0; x < w*2; x++ {
			sx, fx := x/2, x%2
			// fx, fy are 0 or 1 (half-pixel steps): average the neighbours.
			v := at(sx, sy)*(2-fx)*(2-fy) + at(sx+1, sy)*fx*(2-fy) + at(sx, sy+1)*(2-fx)*fy + at(sx+1, sy+1)*fx*fy
			dst.Pix[y*dst.Stride+x] = uint8(v / 4)
		}
	}
	return dst
}
