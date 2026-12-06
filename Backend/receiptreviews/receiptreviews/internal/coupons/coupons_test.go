package coupons

import (
	"strings"
	"testing"

	"receiptreviews/internal/config"
)

func TestMatches(t *testing.T) {
	every5 := config.CouponRule{Every: 5}
	at := config.CouponRule{At: []int{3, 25}}
	for n, want := range map[int]bool{0: false, 3: false, 5: true, 10: true, 11: false} {
		if matches(every5, n) != want {
			t.Errorf("every5(%d) != %v", n, want)
		}
	}
	if !matches(at, 3) || !matches(at, 25) || matches(at, 5) {
		t.Error("at rule wrong")
	}
}

func TestCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := newCode()
		if err != nil || len(c) != 12 || strings.ContainsAny(c, "01ILO") || seen[c] {
			t.Fatalf("bad code %q (%v)", c, err)
		}
		seen[c] = true
	}
	if NormalizeCode(" abcd-efgh-jkmn ") != "ABCDEFGHJKMN" {
		t.Error("normalize")
	}
}
