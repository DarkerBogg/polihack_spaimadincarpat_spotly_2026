package httpx

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// countingReader records how much of the body was read.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

// An upload rejected before its body is read must still be consumed, so the
// client receives the error instead of a reset connection.
func TestWriteErrorDrainsBody(t *testing.T) {
	body := &countingReader{r: bytes.NewReader(make([]byte, 3<<20))} // a 3 MiB "photo"
	req := httptest.NewRequest(http.MethodPost, "/v1/reviews", body)
	rec := httptest.NewRecorder()
	WriteError(rec, req, Unauthorized("invalid_token", "expired"))

	if body.read != 3<<20 {
		t.Errorf("drained %d bytes, want %d", body.read, 3<<20)
	}
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"invalid_token"`) {
		t.Errorf("response = %d %s", rec.Code, rec.Body)
	}
}

// Bodies declared larger than the cap are left alone.
func TestWriteErrorSkipsHugeBody(t *testing.T) {
	body := &countingReader{r: strings.NewReader("x")}
	req := httptest.NewRequest(http.MethodPost, "/v1/reviews", body)
	req.ContentLength = maxDrainBytes + 1
	WriteError(httptest.NewRecorder(), req, TooMany("rate_limited", "slow down"))
	if body.read != 0 {
		t.Errorf("read %d bytes of an oversized body", body.read)
	}
}
