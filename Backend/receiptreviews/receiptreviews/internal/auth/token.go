package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// AccountType distinguishes the two login tables.
type AccountType string

const (
	TypeUser     AccountType = "user"     // row in users
	TypeBusiness AccountType = "business" // row in business_accounts
)

// Valid reports whether t is a known account type.
func (t AccountType) Valid() bool { return t == TypeUser || t == TypeBusiness }

// Principal is the authenticated caller.
type Principal struct {
	Type AccountType
	ID   uint32
}

// Key returns a short string identifying the principal (for rate limits).
func (p Principal) Key() string { return string(p.Type) + ":" + strconv.FormatUint(uint64(p.ID), 10) }

// Tokens issues and verifies short-lived access tokens: standard JWTs signed
// with HMAC-SHA256. They are stateless, so checking one costs no database
// query; that is what keeps authenticated reads cheap at millions of users.
// Revocation is handled by keeping them short-lived (15 minutes by default)
// and revoking the refresh token that mints new ones.
type Tokens struct {
	current  []byte
	previous []byte // accepted for verification only, during secret rotation
	issuer   string
	ttl      time.Duration
	now      func() time.Time // replaceable in tests
}

// NewTokens creates a token issuer. previous may be empty.
func NewTokens(secret, previous, issuer string, ttl time.Duration) *Tokens {
	t := &Tokens{current: []byte(secret), issuer: issuer, ttl: ttl, now: time.Now}
	if previous != "" {
		t.previous = []byte(previous)
	}
	return t
}

// The JWT header never changes, so it is encoded once.
var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// claims is the JWT payload. "sub" is the account id, "typ" the account type.
type claims struct {
	Iss string      `json:"iss"`
	Sub string      `json:"sub"`
	Typ AccountType `json:"typ"`
	Iat int64       `json:"iat"`
	Exp int64       `json:"exp"`
}

// ErrInvalidToken is returned for any malformed, forged or expired token.
// Callers must not distinguish the reasons to clients.
var ErrInvalidToken = errors.New("invalid token")

// Issue returns a signed access token for p and its expiry time.
func (t *Tokens) Issue(p Principal) (string, time.Time) {
	now := t.now()
	exp := now.Add(t.ttl)
	payload, _ := json.Marshal(claims{
		Iss: t.issuer, Sub: strconv.FormatUint(uint64(p.ID), 10), Typ: p.Type,
		Iat: now.Unix(), Exp: exp.Unix(),
	})
	signing := jwtHeader + "." + base64.RawURLEncoding.EncodeToString(payload)
	return signing + "." + sign(t.current, signing), exp
}

// Parse verifies the signature, issuer and expiry and returns the principal.
func (t *Tokens) Parse(token string) (Principal, error) {
	if len(token) > 2048 {
		return Principal{}, ErrInvalidToken
	}
	parts := strings.Split(token, ".")
	// Requiring our exact header rejects "alg":"none" and algorithm-confusion
	// attacks outright: only HS256 tokens we produced can pass.
	if len(parts) != 3 || parts[0] != jwtHeader {
		return Principal{}, ErrInvalidToken
	}
	signing := parts[0] + "." + parts[1]
	if !t.validSig(signing, parts[2]) {
		return Principal{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return Principal{}, ErrInvalidToken
	}
	if c.Iss != t.issuer || !c.Typ.Valid() || t.now().Unix() >= c.Exp {
		return Principal{}, ErrInvalidToken
	}
	id, err := strconv.ParseUint(c.Sub, 10, 32)
	if err != nil || id == 0 {
		return Principal{}, ErrInvalidToken
	}
	return Principal{Type: c.Typ, ID: uint32(id)}, nil
}

// validSig checks the signature against the current and previous secrets in
// constant time.
func (t *Tokens) validSig(signing, sig string) bool {
	if hmac.Equal([]byte(sig), []byte(sign(t.current, signing))) {
		return true
	}
	return t.previous != nil && hmac.Equal([]byte(sig), []byte(sign(t.previous, signing)))
}

// sign returns the base64url HMAC-SHA256 of s.
func sign(key []byte, s string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
