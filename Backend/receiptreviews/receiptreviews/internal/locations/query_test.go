package locations

import (
	"strings"
	"testing"
)

func TestNormalizeQueryAndLikePattern(t *testing.T) {
	q, err := normalizeQuery("  Meron   BISTRO ")
	if err != nil || q != "meron bistro" {
		t.Errorf("normalizeQuery = %q, %v", q, err)
	}
	if _, err := normalizeQuery(strings.Repeat("a", maxQueryLen+1)); err == nil {
		t.Error("over-long query accepted")
	}
	if got := likePattern(`50%_off\`); got != `%50\%\_off\\%` {
		t.Errorf("likePattern = %q", got)
	}
	if cond, args := nameFilter(""); cond != "" || args != nil {
		t.Errorf("empty filter = %q %v", cond, args)
	}
}
