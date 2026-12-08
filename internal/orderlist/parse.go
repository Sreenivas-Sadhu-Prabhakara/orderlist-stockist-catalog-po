package orderlist

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Parsed is one line of a pasted WhatsApp order, read against the catalog.
type Parsed struct {
	Raw        string      `json:"raw"`
	Status     string      `json:"status"` // matched, check, unmatched, skipped
	SKU        string      `json:"sku"`
	Name       string      `json:"name"`
	Qty        int         `json:"qty"` // in units, after cases/dozens are multiplied out
	Note       string      `json:"note"`
	Candidates []Candidate `json:"candidates"`
}

// Candidate is a catalog item a line might mean.
type Candidate struct {
	SKU   string  `json:"sku"`
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

// The prefix WhatsApp puts on an exported or copied message:
// "[08/12/26, 10:31:05 AM] Ravi: " or "08/12/2026, 10:31 am - Ravi: ".
var waPrefix = regexp.MustCompile(`(?i)^\s*\[?\d{1,2}[/.-]\d{1,2}[/.-]\d{2,4},?\s+\d{1,2}:\d{2}(?::\d{2})?\s*(?:[ap]\.?\s?m\.?)?\]?\s*(?:-\s*)?[^:]{1,40}:\s*`)
var listMarker = regexp.MustCompile(`^\s*(?:\d{1,3}[.)]\s+|[-–•*·>]+\s*)`)
var tokenRe = regexp.MustCompile(`[a-z]+\d[a-z0-9]*|\d+(?:\.\d+)?[a-z]*|[a-z]+|[×*@]`)

var sizeUnits = map[string]string{
	"g": "g", "gm": "g", "gms": "g", "gram": "g", "grams": "g", "gr": "g",
	"kg": "kg", "kgs": "kg", "kilo": "kg",
	"ml": "ml", "l": "l", "lt": "l", "ltr": "l", "ltrs": "l", "litre": "l", "liter": "l", "litres": "l",
}
var caseUnits = map[string]bool{"box": true, "boxes": true, "bx": true, "ctn": true, "ctns": true,
	"carton": true, "cartons": true, "case": true, "cases": true, "cs": true}
var unitUnits = map[string]bool{"pc": true, "pcs": true, "piece": true, "pieces": true, "pkt": true,
	"pkts": true, "packet": true, "packets": true, "nos": true, "units": true, "unit": true, "qty": true}
var dozenUnits = map[string]bool{"dz": true, "doz": true, "dozen": true}
var stopWords = map[string]bool{"pls": true, "plz": true, "please": true, "send": true, "need": true,
	"want": true, "of": true, "and": true, "the": true, "sir": true, "bhai": true, "po": true,
	"kuya": true, "ate": true, "order": true, "x": true}

type qtyKind int

const (
	qtyNone qtyKind = iota
	qtyBare
	qtyUnits
	qtyCases
	qtyDozens
)

// lineReading is what the tokenizer makes of one line before matching.
type lineReading struct {
	words []string // name tokens, including sizes like "70g"
	sizes []string
	qty   int
	kind  qtyKind
}

func readLine(s string) lineReading {
	toks := tokenRe.FindAllString(strings.ToLower(s), -1)
	var r lineReading
	bare := []int{}
	set := func(n int, k qtyKind) {
		if k >= r.kind { // an explicit unit beats a bare number
			r.qty, r.kind = n, k
		}
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "×" || t == "*" || t == "x" {
			if i+1 < len(toks) {
				if n, unit, ok := splitNum(toks[i+1]); ok && unit == "" {
					set(n, qtyUnits)
					i++
				}
			}
			continue
		}
		if t == "@" { // "@ 45" is a price the retailer quoted, not a quantity
			i++
			continue
		}
		n, unit, ok := splitNum(t)
		if !ok {
			if strings.HasPrefix(t, "x") { // "x24"
				if n, u, ok := splitNum(t[1:]); ok && u == "" {
					set(n, qtyUnits)
					continue
				}
			}
			if !stopWords[t] {
				r.words = append(r.words, stem(t))
			}
			continue
		}
		if unit == "" && i+1 < len(toks) { // "70 g", "2 ctn"
			if _, _, isNum := splitNum(toks[i+1]); !isNum {
				unit = toks[i+1]
				if sizeUnits[unit] != "" || caseUnits[unit] || unitUnits[unit] || dozenUnits[unit] {
					i++
				} else {
					unit = ""
				}
			}
		}
		switch {
		case sizeUnits[unit] != "":
			sz := strconv.Itoa(n) + sizeUnits[unit]
			r.words = append(r.words, sz)
			r.sizes = append(r.sizes, sz)
		case caseUnits[unit]:
			set(n, qtyCases)
		case dozenUnits[unit]:
			set(n, qtyDozens)
		case unitUnits[unit]:
			set(n, qtyUnits)
		case unit == "":
			bare = append(bare, n)
		default:
			r.words = append(r.words, t) // "7up", "5star"
		}
	}
	if r.kind == qtyNone && len(bare) > 0 {
		r.qty, r.kind = bare[len(bare)-1], qtyBare
	}
	return r
}

// splitNum reads "70g" as 70 and "g". Decimals ("1.5kg") keep their text as
// a size; a decimal quantity is not a thing a retailer orders.
func splitNum(t string) (int, string, bool) {
	i := 0
	for i < len(t) && (t[i] >= '0' && t[i] <= '9' || t[i] == '.') {
		i++
	}
	if i == 0 {
		return 0, "", false
	}
	num, unit := t[:i], t[i:]
	if strings.Contains(num, ".") {
		return 0, "", false
	}
	n, err := strconv.Atoi(num)
	if err != nil || n > MaxQty {
		return 0, "", false
	}
	return n, unit, true
}

func stem(w string) string {
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		return w[:len(w)-1]
	}
	return w
}

// phrases are the token sets an item answers to: its name, its SKU, and each
// alias the stockist has taught it.
func phrases(it Item) [][]string {
	out := [][]string{readLine(it.Name).words}
	out = append(out, []string{strings.ToLower(it.SKU)})
	for _, a := range it.Aliases {
		out = append(out, readLine(a).words)
	}
	return out
}

func tokMatch(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) >= 3 && len(b) >= 3 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
		return true
	}
	return false
}

// score says how well a line's words fit one phrase, 0 to 1. Mostly it is
// how much of what the retailer typed the phrase explains; a little is how
// much of the phrase they typed. A size that contradicts the item's — 280g
// typed, 70g item — sinks it, because that is a different product.
func score(line lineReading, phrase []string) float64 {
	if len(line.words) == 0 || len(phrase) == 0 {
		return 0
	}
	used := make([]bool, len(phrase))
	m := 0
	for _, w := range line.words {
		for j, p := range phrase {
			if !used[j] && tokMatch(w, p) {
				used[j] = true
				m++
				break
			}
		}
	}
	for _, s := range line.sizes {
		hasSize, same := false, false
		for _, p := range phrase {
			if _, u, ok := splitNum(p); ok && u != "" {
				hasSize = true
				same = same || p == s
			}
		}
		if hasSize && !same {
			return 0
		}
	}
	return 0.7*float64(m)/float64(len(line.words)) + 0.3*float64(m)/float64(len(phrase))
}

// MatchThreshold is the lowest score accepted as a match.
const MatchThreshold = 0.5

// ParseOrderText reads a WhatsApp order message line by line against the
// catalog. Each line comes back matched (one clear item and a quantity),
// check (a likely item but something needs a human: two close candidates, no
// quantity, a case count with no case size), unmatched (looks like an order
// line but fits nothing), or skipped (a greeting, a header, a thank-you).
func ParseOrderText(text string, items []Item) []Parsed {
	out := []Parsed{}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 500 {
		lines = lines[:500]
	}
	for _, raw := range lines {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		body := listMarker.ReplaceAllString(waPrefix.ReplaceAllString(raw, ""), "")
		r := readLine(body)
		p := Parsed{Raw: clip(raw, 200), Candidates: []Candidate{}}

		var cands []Candidate
		for _, it := range items {
			if !it.Active {
				continue
			}
			best := 0.0
			for _, ph := range phrases(it) {
				if s := score(r, ph); s > best {
					best = s
				}
			}
			if best >= MatchThreshold {
				cands = append(cands, Candidate{SKU: it.SKU, Name: it.Name, Score: float64(int(best*100+0.5)) / 100})
			}
		}
		sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
		if len(cands) > 3 {
			cands = cands[:3]
		}
		p.Candidates = append(p.Candidates, cands...)

		if len(cands) == 0 {
			if r.kind == qtyNone {
				p.Status = "skipped"
			} else {
				p.Status, p.Note = "unmatched", "no catalog item fits this line"
			}
			out = append(out, p)
			continue
		}

		top := cands[0]
		it, _ := itemBySKU(items, top.SKU)
		p.SKU, p.Name, p.Status = it.SKU, it.Name, "matched"
		if len(cands) > 1 && top.Score-cands[1].Score < 0.05 {
			p.Status, p.Note = "check", fmt.Sprintf("could also be %s", cands[1].Name)
		}

		switch r.kind {
		case qtyNone:
			p.Status, p.Note = "check", "no quantity found"
		case qtyCases:
			if it.CaseQty > 1 {
				p.Qty = r.qty * it.CaseQty
				p.Note = joinNote(p.Note, fmt.Sprintf("%d case(s) × %d", r.qty, it.CaseQty))
			} else {
				p.Qty = r.qty
				p.Status, p.Note = "check", joinNote(p.Note, "case size not set — counted as units")
			}
		case qtyDozens:
			p.Qty = r.qty * 12
			p.Note = joinNote(p.Note, fmt.Sprintf("%d dozen", r.qty))
		default:
			p.Qty = r.qty
		}
		if p.Qty > MaxQty {
			p.Qty, p.Status, p.Note = 0, "check", joinNote(p.Note, "quantity too large")
		}
		out = append(out, p)
	}
	return out
}

func itemBySKU(items []Item, sku string) (Item, bool) {
	for _, it := range items {
		if it.SKU == sku {
			return it, true
		}
	}
	return Item{}, false
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
