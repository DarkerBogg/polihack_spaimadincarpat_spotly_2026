// Package receipt extracts fields from OCR text (date, receipt number,
// total, currency), checks that a receipt belongs to a given business and
// date, and records every attempt in ocr_attempts.
package receipt

import (
	"strings"
	"unicode"
)

// fold maps accented Latin letters to ASCII. Receipts and business names mix
// "Ș", "ş", "s" freely, and OCR often drops diacritics, so all comparisons
// happen on folded text. (golang.org/x/text would do full Unicode
// normalisation; this table covers European receipts without a dependency.)
var fold = strings.NewReplacer(
	"ă", "a", "â", "a", "à", "a", "á", "a", "ä", "a", "ã", "a", "å", "a", "ą", "a",
	"î", "i", "í", "i", "ì", "i", "ï", "i",
	"ș", "s", "ş", "s", "ś", "s", "š", "s", "ß", "ss",
	"ț", "t", "ţ", "t",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "ę", "e", "ě", "e",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o", "ő", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ű", "u", "ů", "u",
	"ç", "c", "ć", "c", "č", "c", "ñ", "n", "ń", "n", "ň", "n",
	"ł", "l", "ž", "z", "ź", "z", "ż", "z", "ř", "r", "ý", "y", "đ", "d", "ď", "d",
)

// Normalize lowercases, folds diacritics, turns every non-alphanumeric
// character into a space and collapses runs of spaces.
func Normalize(s string) string {
	s = fold.Replace(strings.ToLower(s))
	var b strings.Builder
	space := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// compact returns s uppercased with everything but letters and digits removed
// ("C.U.I.: RO 123 456" -> "CUIRO123456"), for matching ids that OCR may
// space or punctuate differently.
func compact(s string) string {
	s = fold.Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// fixDigits repairs the classic OCR confusions (O->0, l/I->1) inside tokens
// that are mostly digits, such as "O6.l2.2O26". Words are left untouched.
func fixDigits(line string) string {
	fields := strings.Fields(line)
	for i, f := range fields {
		digits, letters := 0, 0
		for _, r := range f {
			switch {
			case unicode.IsDigit(r):
				digits++
			case unicode.IsLetter(r):
				letters++
			}
		}
		if digits >= 2 && digits > 2*letters {
			fields[i] = strings.NewReplacer("O", "0", "o", "0", "l", "1", "I", "1").Replace(f)
		}
	}
	return strings.Join(fields, " ")
}

// levenshtein returns the edit distance between a and b (by rune).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// similar reports whether two words are the same up to OCR noise. Short
// words must match exactly; longer ones tolerate ~1 error per 5 letters.
func similar(a, b string) bool {
	if a == b {
		return true
	}
	n := max(len([]rune(a)), len([]rune(b)))
	if n <= 3 {
		return false
	}
	return float64(levenshtein(a, b))/float64(n) <= 0.2
}
