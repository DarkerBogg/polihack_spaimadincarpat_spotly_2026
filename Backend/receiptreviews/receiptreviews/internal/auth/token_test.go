package auth

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"receiptreviews/internal/config"
)

func TestTokenRoundTripAndExpiry(t *testing.T) {
	tk := NewTokens(strings.Repeat("k", 32), "", "test", time.Minute)
	tok, _ := tk.Issue(Principal{Type: TypeUser, ID: 42})
	p, err := tk.Parse(tok)
	if err != nil || p.ID != 42 || p.Type != TypeUser {
		t.Fatalf("round trip: %+v %v", p, err)
	}
	tk.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := tk.Parse(tok); err != ErrInvalidToken {
		t.Fatal("expired token accepted")
	}
}

func TestTokenRejectsForgeries(t *testing.T) {
	tk := NewTokens(strings.Repeat("k", 32), "", "test", time.Minute)
	tok, _ := tk.Issue(Principal{Type: TypeUser, ID: 1})
	parts := strings.Split(tok, ".")

	// Payload changed to a business account, signature kept.
	evil := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"test","sub":"1","typ":"business","iat":1,"exp":9999999999}`))
	// "alg":"none" header.
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	other := NewTokens(strings.Repeat("z", 32), "", "test", time.Minute)
	otherTok, _ := other.Issue(Principal{Type: TypeUser, ID: 1})

	for name, bad := range map[string]string{
		"tampered payload": parts[0] + "." + evil + "." + parts[2],
		"alg none":         none + "." + parts[1] + ".",
		"other secret":     otherTok,
		"garbage":          "a.b.c",
	} {
		if _, err := tk.Parse(bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestTokenSecretRotation(t *testing.T) {
	old := NewTokens(strings.Repeat("o", 32), "", "test", time.Minute)
	tok, _ := old.Issue(Principal{Type: TypeBusiness, ID: 7})
	rotated := NewTokens(strings.Repeat("n", 32), strings.Repeat("o", 32), "test", time.Minute)
	if p, err := rotated.Parse(tok); err != nil || p.ID != 7 {
		t.Fatalf("token from previous secret rejected: %v", err)
	}
}

// TestPasswordHashFormat checks the PHC encoding and verification logic.
// (Argon2 itself is golang.org/x/crypto's, tested upstream.)
func TestPasswordHashFormat(t *testing.T) {
	h := NewHasher(config.Argon2{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1}, 2)
	ctx := context.Background()
	enc, err := h.Hash(ctx, "correct horse battery")
	if err != nil || !strings.HasPrefix(enc, "$argon2id$v=19$m=8192,t=1,p=1$") {
		t.Fatalf("hash %q %v", enc, err)
	}
	if ok, _, _ := h.Verify(ctx, "correct horse battery", enc); !ok {
		t.Fatal("correct password rejected")
	}
	if ok, _, _ := h.Verify(ctx, "wrong", enc); ok {
		t.Fatal("wrong password accepted")
	}
	if ok, _, _ := h.Verify(ctx, "x", "!"); ok {
		t.Fatal("anonymised account accepted")
	}
	stronger := NewHasher(config.Argon2{MemoryKiB: 19 * 1024, Iterations: 2, Parallelism: 1}, 2)
	if _, rehash, _ := stronger.Verify(ctx, "correct horse battery", enc); !rehash {
		t.Fatal("weaker hash not flagged for rehash")
	}
}
