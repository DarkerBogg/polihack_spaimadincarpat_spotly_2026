// Package storage keeps receipt photos in object storage.
//
// The database stores only the image's SHA-256; the object key is derived
// from it (see ReceiptKey), so no extra column is needed and the same photo
// always maps to the same key.
package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"receiptreviews/internal/config"
)

// Store is the minimal object-storage interface the services need.
type Store interface {
	// Put writes data under key, replacing any existing object.
	Put(ctx context.Context, key, contentType string, data []byte) error
	// Delete removes key. Deleting a missing key is not an error.
	Delete(ctx context.Context, key string) error
}

// ReceiptKey returns the object key for a review receipt photo. The two-level
// prefix spreads objects evenly, which some S3-compatible services need for
// throughput.
func ReceiptKey(sha256hex string) string {
	return "receipts/" + sha256hex[:2] + "/" + sha256hex[2:4] + "/" + sha256hex + ".jpg"
}

// ClaimKey returns the object key for a business ownership-proof photo.
func ClaimKey(sha256hex string) string {
	return "claims/" + sha256hex[:2] + "/" + sha256hex + ".jpg"
}

// New builds the configured Store.
func New(cfg config.Storage) (Store, error) {
	switch cfg.Driver {
	case "s3":
		return NewS3(cfg), nil
	case "filesystem":
		if err := os.MkdirAll(cfg.Directory, 0o750); err != nil {
			return nil, err
		}
		return &FS{root: cfg.Directory}, nil
	}
	return nil, fmt.Errorf("unknown storage driver %q", cfg.Driver)
}

// FS stores objects as files under a root directory. Intended for local
// development; it works on every OS but does not scale beyond one server.
type FS struct{ root string }

// path maps a key to a file path, refusing anything that could escape root.
func (f *FS) path(key string) (string, error) {
	if key == "" || strings.Contains(key, "..") || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") {
		return "", errors.New("invalid storage key")
	}
	return filepath.Join(f.root, filepath.FromSlash(key)), nil
}

// Put writes the file atomically (temp file + rename).
func (f *FS) Put(_ context.Context, key, _ string, data []byte) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Delete removes the file if it exists.
func (f *FS) Delete(_ context.Context, key string) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
