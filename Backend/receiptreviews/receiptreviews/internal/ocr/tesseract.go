package ocr

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"receiptreviews/internal/config"
)

// Result is the OCR output for one image.
type Result struct {
	Text       string   // full text, one line per receipt line
	Lines      []string // the same, split
	Confidence float64  // 0-100, mean word confidence weighted by word length
	Engine     string   // engine name and version, stored with each attempt
}

// Engine recognises text in a grayscale image. Tesseract implements it; a
// cloud OCR can be added later without touching any caller.
type Engine interface {
	Recognize(ctx context.Context, img *image.Gray) (*Result, error)
	Name() string
}

// ErrBusy means every OCR slot stayed taken for the whole queue timeout.
// Handlers turn it into 503 + Retry-After so the app retries shortly.
var ErrBusy = errors.New("ocr engine busy")

// Tesseract runs the tesseract command-line program, one process per image.
//
// Running the program rather than linking its C library keeps the Go build
// pure (no C toolchain, trivial cross-compiling for every OS and CPU) and
// isolates crashes: a bad image can kill a tesseract process, never the
// server.
type Tesseract struct {
	path    string
	langs   string
	psm     int
	timeout time.Duration
	queue   time.Duration
	slots   chan struct{} // bounds concurrent processes
	name    string
}

// NewTesseract checks that tesseract runs and has the configured languages,
// so a broken install fails at startup, not on the first upload.
func NewTesseract(ctx context.Context, cfg config.OCR) (*Tesseract, error) {
	out, err := exec.CommandContext(ctx, cfg.TesseractPath, "--version").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("run %q --version: %w (is Tesseract installed?)", cfg.TesseractPath, err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	name := strings.ReplaceAll(strings.TrimSpace(first), " ", "-") // "tesseract-5.3.4"

	list, err := exec.CommandContext(ctx, cfg.TesseractPath, "--list-langs").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("tesseract --list-langs: %w", err)
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(list), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(cfg.Languages, "+") {
		if !have[l] {
			return nil, fmt.Errorf("tesseract language %q is not installed (install its .traineddata)", l)
		}
	}
	n := cfg.MaxConcurrent
	if n < 1 {
		n = 1
	}
	return &Tesseract{
		path: cfg.TesseractPath, langs: cfg.Languages, psm: cfg.PSM,
		timeout: cfg.Timeout.Duration, queue: cfg.QueueTimeout.Duration,
		slots: make(chan struct{}, n), name: name,
	}, nil
}

// Name returns e.g. "tesseract-5.3.4".
func (t *Tesseract) Name() string { return t.name }

// Recognize OCRs img. It waits for a free slot for at most the queue timeout.
func (t *Tesseract) Recognize(ctx context.Context, img *image.Gray) (*Result, error) {
	wait := time.NewTimer(t.queue)
	defer wait.Stop()
	select {
	case t.slots <- struct{}{}:
	case <-wait.C:
		return nil, ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-t.slots }()

	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	// "stdin stdout ... tsv": read the image from stdin, write word-level
	// TSV (text + confidence per word) to stdout. No temp files.
	cmd := exec.CommandContext(ctx, t.path, "stdin", "stdout",
		"-l", t.langs, "--psm", strconv.Itoa(t.psm), "tsv")
	cmd.Stdin = bytes.NewReader(encodePGM(img))
	// One thread per process: we already run one process per CPU, and
	// Tesseract's own threading would oversubscribe the machine.
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("tesseract timed out: %w", ctx.Err())
		}
		return nil, fmt.Errorf("tesseract: %w: %s", err, firstLine(stderr.String()))
	}
	res := parseTSV(stdout.Bytes())
	res.Engine = t.name
	return res, nil
}

// encodePGM writes img as binary PGM (netpbm). Tesseract reads it natively
// and, unlike PNG, it costs nothing to encode.
func encodePGM(img *image.Gray) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	header := fmt.Sprintf("P5\n%d %d\n255\n", w, h)
	buf := make([]byte, 0, len(header)+w*h)
	buf = append(buf, header...)
	for y := 0; y < h; y++ {
		buf = append(buf, img.Pix[y*img.Stride:y*img.Stride+w]...)
	}
	return buf
}

// parseTSV rebuilds lines and the confidence from Tesseract's TSV output.
// Columns: level page block par line word left top width height conf text.
// Level 5 rows are words; conf is -1 for non-text rows.
func parseTSV(b []byte) *Result {
	type lineKey struct{ block, par, line int }
	var (
		order   []lineKey
		lines   = map[lineKey][]string{}
		weight  float64
		weighed float64
	)
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	first := true
	for sc.Scan() {
		if first { // header row
			first = false
			continue
		}
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 12 || f[0] != "5" {
			continue
		}
		text := strings.TrimSpace(f[11])
		conf, err := strconv.ParseFloat(f[10], 64)
		if text == "" || err != nil || conf < 0 {
			continue
		}
		block, _ := strconv.Atoi(f[2])
		par, _ := strconv.Atoi(f[3])
		line, _ := strconv.Atoi(f[4])
		k := lineKey{block, par, line}
		if _, ok := lines[k]; !ok {
			order = append(order, k)
		}
		lines[k] = append(lines[k], text)
		// Longer words weigh more: a misread one-letter word matters less
		// than a garbled business name.
		n := float64(utf8.RuneCountInString(text))
		weight += n
		weighed += conf * n
	}
	res := &Result{}
	for _, k := range order {
		res.Lines = append(res.Lines, strings.Join(lines[k], " "))
	}
	res.Text = strings.Join(res.Lines, "\n")
	if weight > 0 {
		res.Confidence = weighed / weight
	}
	return res
}

func firstLine(s string) string { l, _, _ := strings.Cut(strings.TrimSpace(s), "\n"); return l }
