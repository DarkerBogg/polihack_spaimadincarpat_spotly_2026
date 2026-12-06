// Package auth handles password hashing, access tokens (JWT), refresh-token
// sessions and the HTTP middleware that identifies the caller.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"receiptreviews/internal/config"
)

// Hasher hashes and verifies passwords with Argon2id, the current OWASP
// recommendation. Hashes are stored in the standard PHC string format:
//
//	$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>
//
// so the parameters travel with each hash and can be raised later: old hashes
// still verify, and Verify reports when one should be re-hashed.
type Hasher struct {
	params config.Argon2
	sem    chan struct{} // bounds concurrent hashing (each uses params.MemoryKiB)
	dummy  string        // hash of a random value, for constant-time "no such user"
}

const (
	saltLen = 16
	keyLen  = 32
	// MaxPasswordLen caps input so nobody can make us hash megabytes.
	MaxPasswordLen = 256
)

// NewHasher creates a Hasher allowing maxConcurrent hashes at once.
func NewHasher(p config.Argon2, maxConcurrent int) *Hasher {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	h := &Hasher{params: p, sem: make(chan struct{}, maxConcurrent)}
	var junk [16]byte
	_, _ = rand.Read(junk[:])
	h.dummy, _ = h.Hash(context.Background(), base64.RawStdEncoding.EncodeToString(junk[:]))
	return h
}

// acquire waits for a hashing slot or for ctx to end.
func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.sem }

// Hash returns the PHC-encoded Argon2id hash of password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if len(password) > MaxPasswordLen {
		return "", errors.New("password too long")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, h.params.Iterations, h.params.MemoryKiB, h.params.Parallelism, keyLen)
	h.release()
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		h.params.MemoryKiB, h.params.Iterations, h.params.Parallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify checks password against an encoded hash. needsRehash is true when
// the hash was made with weaker parameters than the current ones, so the
// caller can store a fresh hash after a successful login.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (ok, needsRehash bool, err error) {
	if len(password) > MaxPasswordLen {
		return false, false, nil
	}
	p, salt, want, perr := decodePHC(encoded)
	if perr != nil {
		// Unusable stored hash (e.g. "!" on an anonymised account): burn the
		// same time as a real check so timing reveals nothing, then fail.
		h.VerifyDummy(ctx, password)
		return false, false, nil
	}
	if err := h.acquire(ctx); err != nil {
		return false, false, err
	}
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want)))
	h.release()
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	needsRehash = p.MemoryKiB < h.params.MemoryKiB || p.Iterations < h.params.Iterations ||
		p.Parallelism < h.params.Parallelism
	return true, needsRehash, nil
}

// VerifyDummy spends the same effort as a real verification. Call it when
// the account does not exist, so response time does not reveal which emails
// are registered.
func (h *Hasher) VerifyDummy(ctx context.Context, password string) {
	p, salt, want, err := decodePHC(h.dummy)
	if err != nil || h.acquire(ctx) != nil {
		return
	}
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want)))
	h.release()
	_ = subtle.ConstantTimeCompare(got, want)
}

// decodePHC parses "$argon2id$v=19$m=..,t=..,p=..$salt$hash".
func decodePHC(s string) (config.Argon2, []byte, []byte, error) {
	var p config.Argon2
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, errors.New("not an argon2id hash")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, nil, nil, errors.New("unsupported argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return p, nil, nil, errors.New("bad argon2 parameters")
	}
	// Refuse absurd parameters from a tampered row (memory DoS).
	if p.MemoryKiB == 0 || p.MemoryKiB > 1<<20 || p.Iterations == 0 || p.Iterations > 20 || p.Parallelism == 0 {
		return p, nil, nil, errors.New("argon2 parameters out of range")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return p, nil, nil, err
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return p, nil, nil, errors.New("bad argon2 key")
	}
	return p, salt, key, nil
}
