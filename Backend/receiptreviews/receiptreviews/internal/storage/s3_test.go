package storage

import (
	"net/http"
	"strings"
	"testing"
)

// TestAuthorizationAWSVector checks the signer against the "GET Object"
// example in AWS's SigV4 documentation for S3.
func TestAuthorizationAWSVector(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	req.Header.Set("Range", "bytes=0-9")
	req.Header.Set("X-Amz-Content-Sha256", emptyHash)
	req.Header.Set("X-Amz-Date", "20130524T000000Z")

	got := Authorization(req, emptyHash, "AKIAIOSFODNN7EXAMPLE",
		"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", "s3", "20130524T000000Z", "20130524")

	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request," +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date," +
		"Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got != want {
		t.Fatalf("signature mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestObjectURL checks both addressing styles and key escaping.
func TestObjectURL(t *testing.T) {
	s := NewS3(cfgFor("https://minio.local:9000", true))
	if u := s.objectURL("receipts/ab/cd/x y.jpg").String(); u != "https://minio.local:9000/bucket/receipts/ab/cd/x%20y.jpg" {
		t.Fatalf("path style: %s", u)
	}
	s = NewS3(cfgFor("https://s3.eu-central-1.amazonaws.com", false))
	if u := s.objectURL("a/b.jpg").String(); !strings.HasPrefix(u, "https://bucket.s3.eu-central-1.amazonaws.com/a/b.jpg") {
		t.Fatalf("virtual host: %s", u)
	}
}
