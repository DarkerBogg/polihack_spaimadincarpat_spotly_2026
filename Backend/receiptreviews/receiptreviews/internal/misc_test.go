// Package internal_test holds small tests for helpers that have no test file
// of their own.
package internal_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"receiptreviews/internal/cache"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
)

// TestNormalizeDSN checks that required parameters are enforced.
func TestNormalizeDSN(t *testing.T) {
	got := db.NormalizeDSN("u:p@tcp(h:3306)/app_demo?parseTime=false&timeout=5s")
	for _, want := range []string{"parseTime=true", "loc=UTC", "clientFoundRows=true", "timeout=5s", "time_zone=%27%2B00%3A00%27"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing %q", got, want)
		}
	}
}

// TestCacheCoalesces checks that concurrent misses share one load.
func TestCacheCoalesces(t *testing.T) {
	c := cache.New[int](time.Minute, 100)
	var loads atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _ := c.GetOrLoad(context.Background(), "k", func(context.Context) (int, error) {
				loads.Add(1)
				time.Sleep(20 * time.Millisecond)
				return 7, nil
			})
			if v != 7 {
				t.Error("wrong value")
			}
		}()
	}
	wg.Wait()
	if loads.Load() != 1 {
		t.Fatalf("loads = %d, want 1", loads.Load())
	}
}

// TestReadUpload checks multipart parsing and the size cap.
func TestReadUpload(t *testing.T) {
	build := func(fileSize int) *http.Request {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		mw.WriteField("stars", "5")
		fw, _ := mw.CreateFormFile("receipt", "r.jpg")
		fw.Write(bytes.Repeat([]byte{1}, fileSize))
		mw.Close()
		req := httptest.NewRequest("POST", "/", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		return req
	}
	up, err := httpx.ReadUpload(httptest.NewRecorder(), build(1000), "receipt", 2000)
	if err != nil || up.Fields["stars"] != "5" || len(up.File) != 1000 {
		t.Fatalf("upload: %+v %v", up, err)
	}
	_, err = httpx.ReadUpload(httptest.NewRecorder(), build(3000), "receipt", 2000)
	if e, ok := err.(*httpx.Error); !ok || e.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize: %v", err)
	}
}
