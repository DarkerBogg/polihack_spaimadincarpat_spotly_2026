package receipt

import "strings"

// legalForms are company-type words that carry no identity ("SRL", "GmbH").
// They are ignored when matching names, because receipts print them in
// unpredictable ways ("S.R.L.", "SRL", or not at all).
var legalForms = map[string]bool{
	"srl": true, "sa": true, "pfa": true, "ii": true, "if": true, "snc": true, "scs": true,
	"gmbh": true, "ag": true, "kg": true, "ug": true, "ohg": true, "ltd": true, "llc": true,
	"inc": true, "co": true, "corp": true, "plc": true, "sas": true, "sarl": true, "spa": true,
	"bv": true, "nv": true, "oy": true, "ab": true, "as": true, "sp": true, "zoo": true, "sro": true,
}

// nameTokens returns the identifying words of a business name.
func nameTokens(name string) []string {
	var out []string
	for _, w := range strings.Fields(Normalize(name)) {
		if len(w) > 1 && !legalForms[w] { // single letters come from "S.R.L." etc.
			out = append(out, w)
		}
	}
	return out
}

// NameScore returns how well name appears on the receipt, from 0 to 1: the
// largest share of the name's words found (allowing OCR typos) within any one
// line or two adjacent lines (names often wrap). A name glued together by OCR
// ("LAMAMA" for "La Mama") also counts as a full match.
func NameScore(name string, lines []string) float64 {
	want := nameTokens(name)
	if len(want) == 0 {
		return 0
	}
	glued := strings.Join(want, "")
	normed := make([]string, len(lines))
	for i, l := range lines {
		normed[i] = Normalize(l)
	}
	best := 0.0
	for i := range normed {
		window := normed[i]
		if i+1 < len(normed) {
			window += " " + normed[i+1]
		}
		if len(glued) >= 5 && strings.Contains(strings.ReplaceAll(window, " ", ""), glued) {
			return 1
		}
		have := strings.Fields(window)
		found := 0
		for _, w := range want {
			for _, h := range have {
				if similar(w, h) {
					found++
					break
				}
			}
		}
		if s := float64(found) / float64(len(want)); s > best {
			best = s
		}
	}
	return best
}

// HasRegistrationID reports whether a company id (CUI, VAT number, EIN...)
// is printed on the receipt. Spacing and punctuation are ignored, and the
// id matches with or without its country prefix ("RO12345678" or
// "12345678"). Ids shorter than 6 characters are never matched: too likely
// to appear by chance.
func HasRegistrationID(id string, text string) bool {
	id = compact(id)
	if len(id) < 6 {
		return false
	}
	body := compact(text)
	if strings.Contains(body, id) {
		return true
	}
	// Strip a leading two-letter country prefix and retry with the digits.
	if len(id) > 8 && isLetter(id[0]) && isLetter(id[1]) {
		return strings.Contains(body, id[2:])
	}
	return false
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' }
