package receipt

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"receiptreviews/internal/config"
)

// Fields is what the parser could read from a receipt. Anything not found is
// left empty; the validator decides what is required.
type Fields struct {
	// Dates holds every plausible date on the receipt, best guess first. A
	// receipt can show several (sale date, expiry of a voucher...) and some
	// are ambiguous (03/04 is 3 April or March 4).
	Dates         []time.Time `json:"dates"`
	ReceiptNumber string      `json:"receipt_number,omitempty"`
	Total         string      `json:"total,omitempty"` // decimal string, e.g. "45.90"
	Currency      string      `json:"currency,omitempty"`
}

// Parser extracts Fields. Label lists are multilingual and extendable from
// config (receipt.receipt_number_labels etc.) without code changes.
type Parser struct {
	numberLabels []string
	totalLabels  []string
	totalExclude []string
}

// Built-in labels, already normalised (lowercase, no diacritics, single
// spaces). Most specific first: the first label that yields a number wins.
var (
	defaultNumberLabels = []string{
		"nr bon fiscal", "bon fiscal nr", "numar bon", "nr bon", "bon nr", "nr bf", "bf nr",
		"receipt number", "receipt no", "receipt nr", "receipt", "invoice no", "invoice number",
		"check no", "check", "order no", "order number", "order", "transaction no", "trans no",
		"transaction", "trans",
		"rechnungsnummer", "rechnung nr", "beleg nr", "bon nr", "belegnummer",
		"ticket no", "ticket n", "n ticket", "facture n", "scontrino n", "numero",
		"nr", "no",
	}
	defaultTotalLabels = []string{
		"total de plata", "total", "de plata", "suma", "amount due", "grand total", "sum",
		"summe", "gesamt", "zu zahlen", "importe", "totale", "montant",
	}
	defaultTotalExclude = []string{
		"subtotal", "sub total", "tva", "vat", "tax", "mwst", "ust", "iva", "rest", "change",
		"reducere", "discount", "rabatt", "articole", "items", "net",
	}
)

// NewParser builds a parser from config, adding configured labels to the
// built-in ones.
func NewParser(cfg config.Receipt) *Parser {
	norm := func(extra, base []string) []string {
		out := make([]string, 0, len(extra)+len(base))
		for _, s := range extra { // configured labels are tried first
			if n := Normalize(s); n != "" {
				out = append(out, n)
			}
		}
		return append(out, base...)
	}
	return &Parser{
		numberLabels: norm(cfg.ReceiptNumberLabels, defaultNumberLabels),
		totalLabels:  norm(cfg.TotalLabels, defaultTotalLabels),
		totalExclude: norm(cfg.TotalExcludeWords, defaultTotalExclude),
	}
}

var (
	// d.m.y / m.d.y with . / or - separators, 2- or 4-digit year.
	reDMY = regexp.MustCompile(`\b(\d{1,2})[./-](\d{1,2})[./-](\d{4}|\d{2})\b`)
	// y-m-d (ISO and similar).
	reYMD = regexp.MustCompile(`\b(\d{4})[./-](\d{1,2})[./-](\d{1,2})\b`)
	// Money: 45.90, 45,90, 1.234,56, 1,234.56, 1 234,56.
	reMoney = regexp.MustCompile(`\b(\d{1,3}(?:[., ]\d{3})+|\d+)[.,](\d{2})\b`)
	// A receipt number: letters/digits/-/ with at least one digit.
	reNumber = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/-]{0,63}$`)
)

// monthFirst lists countries that write month before day.
var monthFirst = map[string]bool{"US": true, "PH": true, "BZ": true, "FM": true, "MH": true, "PW": true}

// Parse extracts fields from OCR lines. country (ISO 3166-1 alpha-2) decides
// how ambiguous dates are read and the fallback currency.
func (p *Parser) Parse(lines []string, country string) Fields {
	var f Fields
	fixed := make([]string, len(lines))
	normed := make([]string, len(lines))
	for i, l := range lines {
		fixed[i] = fixDigits(l)
		normed[i] = Normalize(fixed[i])
	}
	f.Dates = parseDates(fixed, monthFirst[strings.ToUpper(country)])
	f.ReceiptNumber = p.receiptNumber(fixed)
	f.Total, f.Currency = p.total(fixed, normed, country)
	return f
}

// parseDates returns valid dates found anywhere, de-duplicated, in reading
// order. For ambiguous d/m vs m/d dates both readings are kept, the
// country's convention first.
func parseDates(lines []string, mdy bool) []time.Time {
	var out []time.Time
	seen := map[string]bool{}
	add := func(y, m, d int) {
		if y < 100 {
			y += 2000
		}
		if y < 2000 || y > 2100 || m < 1 || m > 12 || d < 1 || d > 31 {
			return
		}
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if t.Day() != d { // e.g. 31 April
			return
		}
		if k := t.Format(time.DateOnly); !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	for _, l := range lines {
		for _, m := range reYMD.FindAllStringSubmatch(l, -1) {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			add(y, mo, d)
		}
		for _, m := range reDMY.FindAllStringSubmatch(l, -1) {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			y, _ := strconv.Atoi(m[3])
			if mdy {
				add(y, a, b)
				add(y, b, a)
			} else {
				add(y, b, a)
				add(y, a, b)
			}
		}
	}
	return out
}

// receiptNumber finds the first label (in priority order) whose words
// appear in a line, followed directly by an id-like token ("Bon fiscal nr.:
// 0042", "Receipt #A-17"). Punctuation-only tokens between them are skipped.
func (p *Parser) receiptNumber(lines []string) string {
	type token struct{ raw, norm string }
	tokens := make([][]token, len(lines))
	for i, l := range lines {
		for _, f := range strings.Fields(l) {
			n := strings.ReplaceAll(Normalize(f), " ", "")
			if n != "" { // drop pure punctuation such as ":" or "#"
				tokens[i] = append(tokens[i], token{f, n})
			}
		}
	}
	for _, label := range p.numberLabels {
		words := strings.Fields(label)
		for _, t := range tokens {
			for s := 0; s+len(words) < len(t); s++ {
				match := true
				for k, w := range words {
					if t[s+k].norm != w {
						match = false
						break
					}
				}
				// "Tel. nr 0721..." or "CUI nr 123..." are not receipt numbers.
				if !match || (s > 0 && notReceiptContext[t[s-1].norm]) {
					continue
				}
				cand := strings.ToUpper(strings.Trim(t[s+len(words)].raw, ":#.,;()"))
				if reNumber.MatchString(cand) && strings.ContainsAny(cand, "0123456789") {
					return cand
				}
			}
		}
	}
	return ""
}

// notReceiptContext are words that, right before a generic "nr"/"no" label,
// show the number is something else (phone, tax or company id).
var notReceiptContext = map[string]bool{
	"tel": true, "telefon": true, "phone": true, "fax": true, "mobil": true, "cui": true,
	"cif": true, "vat": true, "cod": true, "reg": true, "nrc": true, "ust": true, "steuer": true,
}

// wordIndex finds label in s at word boundaries, or -1.
func wordIndex(s, label string) int {
	for from := 0; from < len(s); {
		i := strings.Index(s[from:], label)
		if i < 0 {
			return -1
		}
		i += from
		end := i + len(label)
		if (i == 0 || s[i-1] == ' ') && (end == len(s) || s[end] == ' ') {
			return i
		}
		from = i + 1
	}
	return -1
}

// total returns the largest amount on a "total" line that is not a tax,
// subtotal or change line, plus its currency. Taking the largest copes with
// receipts listing "TOTAL" and "TOTAL TVA" separately.
func (p *Parser) total(lines, normed []string, country string) (string, string) {
	var best int64 = -1
	bestLine := -1
	for i, n := range normed {
		if !p.isTotalLine(n) {
			continue
		}
		amt := maxAmount(lines[i])
		if amt < 0 && i+1 < len(lines) { // amount printed on the next line
			amt = maxAmount(lines[i+1])
		}
		if amt > best {
			best, bestLine = amt, i
		}
	}
	if best < 0 || best > 99_999_999_999 { // DECIMAL(12,2) upper bound
		return "", ""
	}
	cur := detectCurrency(lines[bestLine])
	if cur == "" {
		cur = detectCurrency(strings.Join(lines, " "))
	}
	if cur == "" {
		cur = countryCurrency[strings.ToUpper(country)]
	}
	if cur == "" {
		return "", "" // schema requires total and currency together
	}
	return strconv.FormatInt(best/100, 10) + "." + pad2(best%100), cur
}

func (p *Parser) isTotalLine(n string) bool {
	for _, x := range p.totalExclude {
		if wordIndex(n, x) >= 0 {
			return false
		}
	}
	for _, l := range p.totalLabels {
		if wordIndex(n, l) >= 0 {
			return true
		}
	}
	return false
}

// maxAmount returns the largest money amount in line in cents, or -1.
func maxAmount(line string) int64 {
	var best int64 = -1
	for _, m := range reMoney.FindAllStringSubmatch(line, -1) {
		whole := strings.NewReplacer(".", "", ",", "", " ", "").Replace(m[1])
		w, err1 := strconv.ParseInt(whole, 10, 64)
		c, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil || w > 999_999_999 {
			continue
		}
		if v := w*100 + c; v > best {
			best = v
		}
	}
	return best
}

func pad2(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// currencyTokens maps printed currency markers to ISO 4217 codes.
var currencyTokens = map[string]string{
	"RON": "RON", "LEI": "RON", "EUR": "EUR", "EURO": "EUR", "€": "EUR", "USD": "USD", "$": "USD",
	"GBP": "GBP", "£": "GBP", "CHF": "CHF", "PLN": "PLN", "ZL": "PLN", "HUF": "HUF", "CZK": "CZK",
	"KC": "CZK", "MDL": "MDL", "SEK": "SEK", "DKK": "DKK", "NOK": "NOK", "TRY": "TRY", "TL": "TRY",
	"CAD": "CAD", "AUD": "AUD",
}

// detectCurrency finds a currency symbol or code in s.
func detectCurrency(s string) string {
	for _, sym := range []string{"€", "£", "$"} {
		if strings.Contains(s, sym) {
			return currencyTokens[sym]
		}
	}
	for _, tok := range strings.Fields(strings.ToUpper(fold.Replace(strings.ToLower(s)))) {
		tok = strings.Trim(tok, ".,:;()")
		if c, ok := currencyTokens[tok]; ok {
			return c
		}
	}
	return ""
}

// countryCurrency is the fallback when no currency is printed.
var countryCurrency = map[string]string{
	"RO": "RON", "MD": "MDL", "US": "USD", "GB": "GBP", "CH": "CHF", "PL": "PLN", "HU": "HUF",
	"CZ": "CZK", "SE": "SEK", "DK": "DKK", "NO": "NOK", "TR": "TRY", "CA": "CAD", "AU": "AUD",
	// Euro area (Bulgaria joined on 1 January 2026).
	"AT": "EUR", "BE": "EUR", "BG": "EUR", "HR": "EUR", "CY": "EUR", "EE": "EUR", "FI": "EUR",
	"FR": "EUR", "DE": "EUR", "GR": "EUR", "IE": "EUR", "IT": "EUR", "LV": "EUR", "LT": "EUR",
	"LU": "EUR", "MT": "EUR", "NL": "EUR", "PT": "EUR", "SK": "EUR", "SI": "EUR", "ES": "EUR",
}
