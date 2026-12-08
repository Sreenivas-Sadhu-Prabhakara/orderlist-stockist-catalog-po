package orderlist

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Market decides which tax columns a purchase order carries.
type Market string

const (
	// India prices GST: CGST + SGST inside one state, IGST across states.
	India Market = "IN"
	// Philippines prices VAT, when the stockist is VAT-registered.
	Philippines Market = "PH"
)

// ParseMarket accepts IN / PH in any case.
func ParseMarket(raw string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(raw))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("%q is not a market: use IN or PH", raw)
}

// Currency is the symbol printed on a purchase order.
func (m Market) Currency() string {
	if m == Philippines {
		return "₱"
	}
	return "₹"
}

// Settings is the stockist's own details and the switches that change how an
// order is priced and shown.
type Settings struct {
	Market   Market `json:"market"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Phone    string `json:"phone"`
	TaxID    string `json:"taxId"`    // GSTIN in India, TIN in the Philippines
	State    string `json:"state"`    // India: two-digit GST state code of the stockist
	VAT      bool   `json:"vat"`      // Philippines: stockist is VAT-registered
	InclTax  bool   `json:"inclTax"`  // catalog prices already include GST/VAT
	POPrefix string `json:"poPrefix"` // e.g. "PO-"
	NextPO   int    `json:"nextPo"`
	// StockView is what a retailer sees: "band" (in stock / low / out) or "exact".
	StockView  string `json:"stockView"`
	LowStockAt int    `json:"lowStockAt"`
	// DefaultTax is the rate a new item starts with — editable, check current rules.
	DefaultTax Rate `json:"defaultTax"`
}

// DefaultSettings is a working start: India, prices exclusive of tax, stock
// shown in bands.
func DefaultSettings() Settings {
	return Settings{Market: India, POPrefix: "PO-", NextPO: 1, StockView: "band", LowStockAt: 10, DefaultTax: 1800}
}

// Validate refuses settings that would make an order unpriceable.
func (s *Settings) Validate() error {
	if _, err := ParseMarket(string(s.Market)); err != nil {
		return err
	}
	if s.Market == India && s.State != "" {
		if _, ok := StateName(s.State); !ok {
			return fmt.Errorf("%q is not a GST state code", s.State)
		}
	}
	if s.StockView != "band" && s.StockView != "exact" {
		return fmt.Errorf("stock view must be band or exact")
	}
	if s.LowStockAt < 0 {
		return fmt.Errorf("the low-stock mark cannot be negative")
	}
	if s.DefaultTax < 0 || s.DefaultTax > MaxRate {
		return fmt.Errorf("default tax rate must be between 0 and 100%%")
	}
	if len(s.POPrefix) > 12 {
		return fmt.Errorf("keep the PO prefix to 12 characters")
	}
	if s.NextPO < 1 {
		return fmt.Errorf("the next PO number must be at least 1")
	}
	return nil
}

// Item is one line of the stockist's catalog.
type Item struct {
	SKU      string   `json:"sku"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	HSN      string   `json:"hsn"`  // HSN code (India) or the stockist's item code
	Unit     string   `json:"unit"` // the unit a price is for: pcs, kg, pkt
	Price    Money    `json:"price"`
	MRP      Money    `json:"mrp"`
	Tax      Rate     `json:"tax"`
	CaseQty  int      `json:"caseQty"`  // units in one case/box/carton; 0 or 1 = sold loose
	CaseOnly bool     `json:"caseOnly"` // orders must be whole cases
	MOQ      int      `json:"moq"`      // minimum units per order line
	Stock    int      `json:"stock"`
	Active   bool     `json:"active"`
	Aliases  []string `json:"aliases"` // the names retailers actually type: "parle", "pg"
}

var skuPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,39}$`)
var hsnPattern = regexp.MustCompile(`^[0-9]{4}([0-9]{2}){0,2}$`)

// MaxQty caps one order line and one stock figure.
const MaxQty = 1_000_000

// Validate checks an item before it reaches the catalog.
func (it *Item) Validate(market Market) error {
	it.SKU = strings.TrimSpace(it.SKU)
	it.Name = strings.TrimSpace(it.Name)
	it.Unit = strings.TrimSpace(it.Unit)
	it.HSN = strings.TrimSpace(it.HSN)
	it.Category = strings.TrimSpace(it.Category)
	if !skuPattern.MatchString(it.SKU) {
		return fmt.Errorf("SKU %q: use letters, digits, . _ / - (up to 40)", it.SKU)
	}
	if it.Name == "" {
		return fmt.Errorf("%s: an item needs a name", it.SKU)
	}
	if it.Unit == "" {
		it.Unit = "pcs"
	}
	if market == India && it.HSN != "" && !hsnPattern.MatchString(it.HSN) {
		return fmt.Errorf("%s: HSN %q should be 4, 6 or 8 digits", it.SKU, it.HSN)
	}
	if it.Price <= 0 || it.Price > MaxMoney {
		return fmt.Errorf("%s: price must be above zero", it.SKU)
	}
	if it.MRP < 0 || it.MRP > MaxMoney {
		return fmt.Errorf("%s: MRP is out of range", it.SKU)
	}
	if it.Tax < 0 || it.Tax > MaxRate {
		return fmt.Errorf("%s: tax rate must be between 0 and 100%%", it.SKU)
	}
	if it.CaseQty < 0 || it.CaseQty > MaxQty || it.MOQ < 0 || it.MOQ > MaxQty {
		return fmt.Errorf("%s: case size and minimum order must be between 0 and %d", it.SKU, MaxQty)
	}
	if it.CaseOnly && it.CaseQty < 2 {
		return fmt.Errorf("%s: case-only needs a case size of 2 or more", it.SKU)
	}
	if it.Stock < 0 || it.Stock > MaxQty {
		return fmt.Errorf("%s: stock must be between 0 and %d", it.SKU, MaxQty)
	}
	clean := it.Aliases[:0]
	for _, a := range it.Aliases {
		if a = strings.TrimSpace(a); a != "" {
			clean = append(clean, a)
		}
	}
	it.Aliases = clean
	return nil
}

// CheckQty applies the item's ordering rules to a quantity in units.
func (it *Item) CheckQty(qty int) error {
	if qty <= 0 || qty > MaxQty {
		return fmt.Errorf("%s: quantity must be between 1 and %d", it.Name, MaxQty)
	}
	if it.MOQ > 0 && qty < it.MOQ {
		return fmt.Errorf("%s: minimum order is %d %s", it.Name, it.MOQ, it.Unit)
	}
	if it.CaseOnly && qty%it.CaseQty != 0 {
		return fmt.Errorf("%s: sold in whole cases of %d", it.Name, it.CaseQty)
	}
	return nil
}

// Retailer is one account the stockist supplies.
type Retailer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Phone    string `json:"phone"`
	TaxID    string `json:"taxId"`
	State    string `json:"state"` // India: GST state code of the delivery address
	Address  string `json:"address"`
	Discount Rate   `json:"discount"` // a standing trade discount on list price
	Token    string `json:"token"`    // the secret in the retailer's catalog link
	Active   bool   `json:"active"`
}

// Validate checks a retailer before it is saved. A GSTIN that fails its check
// character is refused, because a PO carrying a mistyped GSTIN is the start of
// exactly the dispute this tool exists to prevent.
func (r *Retailer) Validate(market Market) error {
	r.Name = strings.TrimSpace(r.Name)
	r.TaxID = strings.ToUpper(strings.TrimSpace(r.TaxID))
	r.State = strings.TrimSpace(r.State)
	if r.Name == "" {
		return fmt.Errorf("a retailer needs a name")
	}
	if r.Discount < 0 || r.Discount > MaxRate {
		return fmt.Errorf("%s: discount must be between 0 and 100%%", r.Name)
	}
	if market == India {
		if r.TaxID != "" {
			if err := CheckGSTIN(r.TaxID); err != nil {
				return fmt.Errorf("%s: %w", r.Name, err)
			}
			if r.State == "" {
				r.State = r.TaxID[:2]
			}
		}
		if r.State != "" {
			if _, ok := StateName(r.State); !ok {
				return fmt.Errorf("%s: %q is not a GST state code", r.Name, r.State)
			}
		}
	}
	return nil
}

const gstinChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

var gstinShape = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)

// CheckGSTIN verifies the shape of a 15-character GSTIN and its final check
// character (a mod-36 checksum over the first fourteen).
func CheckGSTIN(g string) error {
	if !gstinShape.MatchString(g) {
		return fmt.Errorf("GSTIN %q does not have the 15-character GSTIN shape", g)
	}
	if _, ok := StateName(g[:2]); !ok {
		return fmt.Errorf("GSTIN %q starts with an unknown state code", g)
	}
	if want := gstinCheckChar(g[:14]); g[14] != want {
		return fmt.Errorf("GSTIN %q fails its check character (expected %c) — probably mistyped", g, want)
	}
	return nil
}

func gstinCheckChar(first14 string) byte {
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinChars, first14[i])
		f := 1
		if i%2 == 1 {
			f = 2
		}
		p := v * f
		sum += p/36 + p%36
	}
	return gstinChars[(36-sum%36)%36]
}

// gstStates are the two-digit state and union-territory codes that open a GSTIN.
var gstStates = map[string]string{
	"01": "Jammu and Kashmir", "02": "Himachal Pradesh", "03": "Punjab", "04": "Chandigarh",
	"05": "Uttarakhand", "06": "Haryana", "07": "Delhi", "08": "Rajasthan", "09": "Uttar Pradesh",
	"10": "Bihar", "11": "Sikkim", "12": "Arunachal Pradesh", "13": "Nagaland", "14": "Manipur",
	"15": "Mizoram", "16": "Tripura", "17": "Meghalaya", "18": "Assam", "19": "West Bengal",
	"20": "Jharkhand", "21": "Odisha", "22": "Chhattisgarh", "23": "Madhya Pradesh", "24": "Gujarat",
	"26": "Dadra and Nagar Haveli and Daman and Diu", "27": "Maharashtra", "29": "Karnataka",
	"30": "Goa", "31": "Lakshadweep", "32": "Kerala", "33": "Tamil Nadu", "34": "Puducherry",
	"35": "Andaman and Nicobar Islands", "36": "Telangana", "37": "Andhra Pradesh", "38": "Ladakh",
	"97": "Other Territory",
}

// StateName returns the state for a GST state code.
func StateName(code string) (string, bool) {
	n, ok := gstStates[code]
	return n, ok
}

// State is a code and its name, for the interface's picker.
type State struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// States lists the GST state codes in order.
func States() []State {
	out := make([]State, 0, len(gstStates))
	for c, n := range gstStates {
		out = append(out, State{c, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
