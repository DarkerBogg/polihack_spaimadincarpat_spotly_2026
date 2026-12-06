package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"receiptreviews/internal/config"
)

// S3 talks to any S3-compatible service (AWS S3, Cloudflare R2, Backblaze B2,
// MinIO, ...) with AWS Signature Version 4. Only PUT and DELETE are needed,
// which is about 100 lines with the standard library, instead of pulling in a
// full SDK and its dependency tree.
type S3 struct {
	endpoint  *url.URL
	region    string
	bucket    string
	pathStyle bool
	accessKey string
	secretKey string
	client    *http.Client
	now       func() time.Time // replaceable in tests
}

// NewS3 creates an S3 client from config (already validated).
func NewS3(cfg config.Storage) *S3 {
	u, _ := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	return &S3{
		endpoint: u, region: cfg.Region, bucket: cfg.Bucket, pathStyle: cfg.UsePathStyle,
		accessKey: cfg.AccessKey, secretKey: cfg.SecretKey,
		client: &http.Client{Timeout: 30 * time.Second},
		now:    time.Now,
	}
}

// objectURL returns the URL for key in path style (endpoint/bucket/key) or
// virtual-hosted style (bucket.endpoint/key).
func (s *S3) objectURL(key string) *url.URL {
	u := *s.endpoint
	escaped := escapePath(key)
	if s.pathStyle {
		u.Path = "/" + s.bucket + "/" + key
		u.RawPath = "/" + s.bucket + "/" + escaped
	} else {
		u.Host = s.bucket + "." + u.Host
		u.Path = "/" + key
		u.RawPath = "/" + escaped
	}
	return &u
}

// Put uploads data under key.
func (s *S3) Put(ctx context.Context, key, contentType string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.objectURL(key).String(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", contentType)
	s.sign(req, data)
	return s.do(req, http.StatusOK)
}

// Delete removes key (S3 returns 204 whether or not it existed).
func (s *S3) Delete(ctx context.Context, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.objectURL(key).String(), nil)
	if err != nil {
		return err
	}
	s.sign(req, nil)
	return s.do(req, http.StatusNoContent, http.StatusOK, http.StatusNotFound)
}

// do sends req and checks the status.
func (s *S3) do(req *http.Request, okStatus ...int) error {
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	for _, c := range okStatus {
		if resp.StatusCode == c {
			_, _ = io.Copy(io.Discard, resp.Body)
			return nil
		}
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return fmt.Errorf("s3 %s %s: %s: %s", req.Method, req.URL.Path, resp.Status, msg)
}

// sign adds SigV4 headers to req for the given payload.
func (s *S3) sign(req *http.Request, payload []byte) {
	t := s.now().UTC()
	amzDate := t.Format("20060102T150405Z")
	day := t.Format("20060102")
	payloadHash := sha256Hex(payload)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Authorization", Authorization(req, payloadHash, s.accessKey, s.secretKey, s.region, "s3", amzDate, day))
}

// Authorization computes the SigV4 Authorization header value for req.
// All headers already set on req, plus Host, are signed. Exported so it can be
// checked against AWS's published test vectors.
func Authorization(req *http.Request, payloadHash, accessKey, secretKey, region, service, amzDate, day string) string {
	// 1. Canonical headers: lowercase names, trimmed values, sorted.
	headers := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		headers[strings.ToLower(k)] = strings.Join(strings.Fields(strings.Join(v, ",")), " ")
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + headers[k] + "\n")
	}
	signed := strings.Join(names, ";")

	// 2. Canonical request.
	canonical := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		canonicalQuery(req.URL.Query()),
		canonHeaders.String(),
		signed,
		payloadHash,
	}, "\n")

	// 3. String to sign.
	scope := day + "/" + region + "/" + service + "/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonical))

	// 4. Signing key: HMAC chain over date, region, service.
	k := hmacSHA256([]byte("AWS4"+secretKey), day)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))

	return "AWS4-HMAC-SHA256 Credential=" + accessKey + "/" + scope +
		",SignedHeaders=" + signed + ",Signature=" + sig
}

// canonicalQuery sorts and strictly encodes query parameters.
func canonicalQuery(v url.Values) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), v[k]...)
		sort.Strings(vals)
		for _, val := range vals {
			parts = append(parts, awsEscape(k)+"="+awsEscape(val))
		}
	}
	return strings.Join(parts, "&")
}

// escapePath URI-encodes each segment of an object key as SigV4 requires.
func escapePath(key string) string {
	segs := strings.Split(key, "/")
	for i, s := range segs {
		segs[i] = awsEscape(s)
	}
	return strings.Join(segs, "/")
}

// awsEscape percent-encodes everything except unreserved characters
// (A-Z a-z 0-9 - _ . ~), exactly as SigV4 specifies.
func awsEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}
