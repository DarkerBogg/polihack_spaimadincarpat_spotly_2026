// Package accounts implements registration, login, sessions and profile
// management for both account kinds: users (who review) and business
// accounts (who own locations).
package accounts

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/httpx"
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,50}$`)

// validUsername allows 3-50 letters, digits, "_", "." and "-". The
// "deleted_" prefix is reserved for anonymised accounts.
func validUsername(u string) error {
	if !usernamePattern.MatchString(u) || strings.HasPrefix(strings.ToLower(u), "deleted_") {
		return httpx.BadRequest("invalid_username", "Usernames are 3-50 characters: letters, digits, _ . -")
	}
	return nil
}

// normalizeEmail validates an address and lowercases it, so "A@x.com" and
// "a@x.com" cannot register twice.
func normalizeEmail(e string) (string, error) {
	e = strings.ToLower(strings.TrimSpace(e))
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e || len(e) > 254 || !strings.Contains(e[strings.LastIndex(e, "@"):], ".") {
		return "", httpx.BadRequest("invalid_email", "Enter a valid email address.")
	}
	return e, nil
}

// validPassword enforces length only, per NIST SP 800-63B: long passphrases
// beat composition rules. The upper bound protects the hasher.
func validPassword(pw string, others ...string) error {
	n := utf8.RuneCountInString(pw)
	if n < 10 || len(pw) > auth.MaxPasswordLen {
		return httpx.BadRequest("weak_password", "Passwords must be 10 to 256 characters.")
	}
	for _, o := range others {
		if o != "" && strings.EqualFold(pw, o) {
			return httpx.BadRequest("weak_password", "The password must not be your username or email.")
		}
	}
	return nil
}

// validReceiptName checks the legal name printed on receipts.
func validReceiptName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) < 2 || len(s) > 200 {
		return "", httpx.BadRequest("invalid_receipt_name",
			"Enter the company's legal name exactly as printed on receipts (2-200 characters).")
	}
	return s, nil
}
