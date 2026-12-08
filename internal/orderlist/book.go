package orderlist

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Status is where an order is in its life.
type Status string

const (
	// Placed: the retailer (or the stockist on their behalf) has sent it.
	// Stock is already held for it.
	Placed Status = "placed"
	// Confirmed: the stockist has accepted it, possibly after amending it.
	Confirmed Status = "confirmed"
	// Dispatched: the goods have left. The order can no longer change.
	Dispatched Status = "dispatched"
	// Cancelled: the held stock has gone back on the shelf.
	Cancelled Status = "cancelled"
)

// next lists the moves allowed from each status.
var next = map[Status][]Status{
	Placed:    {Confirmed, Cancelled},
	Confirmed: {Dispatched, Cancelled},
}

// CanMove reports whether an order may go from one status to another.
func CanMove(from, to Status) bool {
	for _, s := range next[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Want is one line a retailer asked for: a SKU and a quantity in units.
type Want struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

// Party is the retailer as they stood when the order was placed.
type Party struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	TaxID   string `json:"taxId"`
	State   string `json:"state"`
	Address string `json:"address"`
}

// Event is one entry in an order's history.
type Event struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
}

// Order is a structured, priced purchase order.
type Order struct {
	Number   string    `json:"number"`
	Retailer Party     `json:"retailer"`
	Status   Status    `json:"status"`
	Source   string    `json:"source"` // link, whatsapp or manual
	Note     string    `json:"note"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	Supply   Supply    `json:"supply"`
	Assumed  bool      `json:"assumedPlaceOfSupply"`
	InclTax  bool      `json:"inclTax"`
	Discount Rate      `json:"discount"` // the trade discount the order was priced with
	Lines    []Line    `json:"lines"`
	Totals   Totals    `json:"totals"`
	History  []Event   `json:"history"`
}

// Draft is a priced order that has not been placed: what the retailer sees
// while they tap quantities, with every reason it could not be placed yet.
type Draft struct {
	Supply   Supply   `json:"supply"`
	Assumed  bool     `json:"assumedPlaceOfSupply"`
	InclTax  bool     `json:"inclTax"`
	Lines    []Line   `json:"lines"`
	Totals   Totals   `json:"totals"`
	Problems []string `json:"problems"`
}

// Book is everything the stockist keeps: settings, catalog, retailers, orders.
type Book struct {
	Settings     Settings   `json:"settings"`
	Items        []Item     `json:"items"`
	Retailers    []Retailer `json:"retailers"`
	Orders       []Order    `json:"orders"`
	NextRetailer int        `json:"nextRetailer"`
}

// New starts an empty book.
func New() *Book {
	b := &Book{Settings: DefaultSettings()}
	b.Normalise()
	return b
}

// Normalise fills anything a hand-edited or older data file left out.
func (b *Book) Normalise() {
	d := DefaultSettings()
	if b.Settings.Market == "" {
		b.Settings.Market = d.Market
	}
	if b.Settings.StockView == "" {
		b.Settings.StockView = d.StockView
	}
	if b.Settings.NextPO < 1 {
		b.Settings.NextPO = 1
	}
	if b.NextRetailer < 1 {
		b.NextRetailer = 1
	}
	if b.Items == nil {
		b.Items = []Item{}
	}
	if b.Retailers == nil {
		b.Retailers = []Retailer{}
	}
	if b.Orders == nil {
		b.Orders = []Order{}
	}
	for i := range b.Items {
		if b.Items[i].Aliases == nil {
			b.Items[i].Aliases = []string{}
		}
	}
	sort.SliceStable(b.Items, func(i, j int) bool {
		if b.Items[i].Category != b.Items[j].Category {
			return b.Items[i].Category < b.Items[j].Category
		}
		return strings.ToLower(b.Items[i].Name) < strings.ToLower(b.Items[j].Name)
	})
}

// SetSettings replaces the settings after checking them. The PO counter may
// be moved, but never back onto a number an order already carries.
func (b *Book) SetSettings(in Settings) error {
	if err := in.Validate(); err != nil {
		return err
	}
	for _, o := range b.Orders {
		var n int
		if rest, ok := strings.CutPrefix(o.Number, in.POPrefix); ok {
			if _, err := fmt.Sscanf(rest, "%d", &n); err == nil && n >= in.NextPO {
				return fmt.Errorf("PO number %s is already used; start at %d or above", o.Number, n+1)
			}
		}
	}
	b.Settings = in
	b.Normalise()
	return nil
}

// ---------- catalog ----------

func (b *Book) itemIndex(sku string) int {
	for i := range b.Items {
		if strings.EqualFold(b.Items[i].SKU, strings.TrimSpace(sku)) {
			return i
		}
	}
	return -1
}

// Item finds an item by SKU, ignoring case.
func (b *Book) Item(sku string) (Item, bool) {
	if i := b.itemIndex(sku); i >= 0 {
		return b.Items[i], true
	}
	return Item{}, false
}

// PutItem adds an item or replaces the one with the same SKU.
func (b *Book) PutItem(it Item) (Item, error) {
	if it.Aliases == nil {
		it.Aliases = []string{}
	}
	if err := it.Validate(b.Settings.Market); err != nil {
		return Item{}, err
	}
	if i := b.itemIndex(it.SKU); i >= 0 {
		it.SKU = b.Items[i].SKU
		b.Items[i] = it
	} else {
		b.Items = append(b.Items, it)
	}
	b.Normalise()
	return it, nil
}

// RemoveItem drops an item from the catalog. Orders keep their own copy.
func (b *Book) RemoveItem(sku string) bool {
	i := b.itemIndex(sku)
	if i < 0 {
		return false
	}
	b.Items = append(b.Items[:i], b.Items[i+1:]...)
	return true
}

// ---------- retailers ----------

func (b *Book) retailerIndex(id string) int {
	for i := range b.Retailers {
		if b.Retailers[i].ID == id {
			return i
		}
	}
	return -1
}

// Retailer finds a retailer by ID.
func (b *Book) Retailer(id string) (Retailer, bool) {
	if i := b.retailerIndex(id); i >= 0 {
		return b.Retailers[i], true
	}
	return Retailer{}, false
}

// RetailerByToken finds the active retailer whose catalog link carries token.
// The comparison takes the same time whether a token is nearly right or
// wildly wrong.
func (b *Book) RetailerByToken(token string) (Retailer, bool) {
	if len(token) != 32 {
		return Retailer{}, false
	}
	found := -1
	for i := range b.Retailers {
		if subtle.ConstantTimeCompare([]byte(b.Retailers[i].Token), []byte(token)) == 1 {
			found = i
		}
	}
	if found < 0 || !b.Retailers[found].Active {
		return Retailer{}, false
	}
	return b.Retailers[found], true
}

// NewToken is a fresh 128-bit secret for a catalog link.
func NewToken() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("could not make a link secret: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// PutRetailer adds a retailer (no ID) or updates one (ID given). A new
// retailer gets an ID and a link secret; an update keeps the existing secret.
func (b *Book) PutRetailer(r Retailer) (Retailer, error) {
	if err := r.Validate(b.Settings.Market); err != nil {
		return Retailer{}, err
	}
	if r.ID == "" {
		token, err := NewToken()
		if err != nil {
			return Retailer{}, err
		}
		r.ID = fmt.Sprintf("R%03d", b.NextRetailer)
		r.Token = token
		b.NextRetailer++
		b.Retailers = append(b.Retailers, r)
		return r, nil
	}
	i := b.retailerIndex(r.ID)
	if i < 0 {
		return Retailer{}, fmt.Errorf("no retailer %s", r.ID)
	}
	r.Token = b.Retailers[i].Token
	b.Retailers[i] = r
	return r, nil
}

// RotateToken replaces a retailer's link secret, so an old link that was
// forwarded too widely stops working.
func (b *Book) RotateToken(id string) (Retailer, error) {
	i := b.retailerIndex(id)
	if i < 0 {
		return Retailer{}, fmt.Errorf("no retailer %s", id)
	}
	token, err := NewToken()
	if err != nil {
		return Retailer{}, err
	}
	b.Retailers[i].Token = token
	return b.Retailers[i], nil
}

// RemoveRetailer drops a retailer. Their past orders keep their own copy.
func (b *Book) RemoveRetailer(id string) bool {
	i := b.retailerIndex(id)
	if i < 0 {
		return false
	}
	b.Retailers = append(b.Retailers[:i], b.Retailers[i+1:]...)
	return true
}

// ---------- what a retailer sees ----------

// Offer is one catalog line as a particular retailer sees it.
type Offer struct {
	SKU      string `json:"sku"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Unit     string `json:"unit"`
	Price    Money  `json:"price"`    // list price per unit
	NetPrice Money  `json:"netPrice"` // after the retailer's discount, per unit, rounded
	MRP      Money  `json:"mrp"`
	Tax      Rate   `json:"tax"`
	CaseQty  int    `json:"caseQty"`
	CaseOnly bool   `json:"caseOnly"`
	MOQ      int    `json:"moq"`
	Step     int    `json:"step"`  // what one tap adds
	Band     string `json:"band"`  // in, low, out
	Stock    *int   `json:"stock"` // only when the stockist shows exact stock
}

// CatalogFor lists the active items as retailer r sees them.
func (b *Book) CatalogFor(r Retailer) []Offer {
	out := []Offer{}
	for _, it := range b.Items {
		if !it.Active {
			continue
		}
		net, _ := percentOf(it.Price, r.Discount)
		o := Offer{SKU: it.SKU, Name: it.Name, Category: it.Category, Unit: it.Unit, Price: it.Price,
			NetPrice: it.Price - net, MRP: it.MRP, Tax: it.Tax, CaseQty: it.CaseQty,
			CaseOnly: it.CaseOnly, MOQ: it.MOQ, Step: 1, Band: b.band(it.Stock)}
		if it.CaseOnly {
			o.Step = it.CaseQty
		}
		if b.Settings.StockView == "exact" {
			s := it.Stock
			o.Stock = &s
		}
		out = append(out, o)
	}
	return out
}

func (b *Book) band(stock int) string {
	switch {
	case stock <= 0:
		return "out"
	case stock <= b.Settings.LowStockAt:
		return "low"
	}
	return "in"
}

// ---------- pricing and placing ----------

// Quote prices what a retailer has asked for without placing it. Duplicate
// SKUs are added together. Every line that can be priced is; every line that
// cannot be placed is named in Problems.
func (b *Book) Quote(retailerID string, wants []Want) (Draft, error) {
	r, ok := b.Retailer(retailerID)
	if !ok {
		return Draft{}, fmt.Errorf("no retailer %s", retailerID)
	}
	supply, assumed := SupplyFor(b.Settings, r)
	return b.quote(pricing{supply, assumed, b.Settings.InclTax, r.Discount}, wants, nil, nil), nil
}

// pricing is the terms an order is priced on.
type pricing struct {
	supply   Supply
	assumed  bool
	inclTax  bool
	discount Rate
}

// quote does the work. held is stock already held by the order being
// amended, which counts as available to it; frozen is the unit price each SKU
// already carried on that order.
func (b *Book) quote(p pricing, wants []Want, held map[string]int, frozen map[string]Money) Draft {
	d := Draft{Supply: p.supply, Assumed: p.assumed, InclTax: p.inclTax, Lines: []Line{}, Problems: []string{}}
	if len(wants) > 500 {
		d.Problems = append(d.Problems, "an order is limited to 500 lines")
		wants = wants[:500]
	}

	merged := []Want{}
	at := map[string]int{}
	for _, w := range wants {
		key := strings.ToUpper(strings.TrimSpace(w.SKU))
		if w.Qty == 0 {
			continue
		}
		if i, ok := at[key]; ok {
			merged[i].Qty += w.Qty
			continue
		}
		at[key] = len(merged)
		merged = append(merged, Want{SKU: strings.TrimSpace(w.SKU), Qty: w.Qty})
	}

	for _, w := range merged {
		it, ok := b.Item(w.SKU)
		if !ok {
			d.Problems = append(d.Problems, fmt.Sprintf("%s is not in the catalog", w.SKU))
			continue
		}
		if !it.Active {
			d.Problems = append(d.Problems, fmt.Sprintf("%s is not available to order", it.Name))
			continue
		}
		if err := it.CheckQty(w.Qty); err != nil {
			d.Problems = append(d.Problems, err.Error())
			if w.Qty <= 0 || w.Qty > MaxQty {
				continue
			}
		}
		if avail := it.Stock + held[strings.ToUpper(it.SKU)]; w.Qty > avail {
			d.Problems = append(d.Problems, fmt.Sprintf("%s: only %d %s in stock", it.Name, max(avail, 0), it.Unit))
		}
		if p, ok := frozen[strings.ToUpper(it.SKU)]; ok {
			it.Price = p
		}
		line, err := PriceLine(it, w.Qty, p.discount, p.supply, p.inclTax)
		if err != nil {
			d.Problems = append(d.Problems, err.Error())
			continue
		}
		d.Lines = append(d.Lines, line)
	}
	if len(d.Lines) == 0 && len(d.Problems) == 0 {
		d.Problems = append(d.Problems, "the order has no lines")
	}
	d.Totals = Sum(d.Lines)
	return d
}

// Place turns what a retailer asked for into a purchase order, holding the
// stock for it. Nothing changes unless every line can be placed.
func (b *Book) Place(retailerID string, wants []Want, note, source string, now time.Time) (Order, error) {
	r, ok := b.Retailer(retailerID)
	if !ok {
		return Order{}, fmt.Errorf("no retailer %s", retailerID)
	}
	if !r.Active {
		return Order{}, fmt.Errorf("%s is not an active account", r.Name)
	}
	supply, assumed := SupplyFor(b.Settings, r)
	d := b.quote(pricing{supply, assumed, b.Settings.InclTax, r.Discount}, wants, nil, nil)
	if len(d.Problems) > 0 {
		return Order{}, errors.New(strings.Join(d.Problems, "; "))
	}
	switch source {
	case "link", "whatsapp", "manual":
	default:
		source = "manual"
	}
	b.take(d.Lines, 1)
	o := Order{
		Number:   fmt.Sprintf("%s%06d", b.Settings.POPrefix, b.Settings.NextPO),
		Retailer: Party{ID: r.ID, Name: r.Name, Phone: r.Phone, TaxID: r.TaxID, State: r.State, Address: r.Address},
		Status:   Placed, Source: source, Note: clip(note, 500), Created: now, Updated: now,
		Supply: d.Supply, Assumed: d.Assumed, InclTax: d.InclTax, Discount: r.Discount, Lines: d.Lines, Totals: d.Totals,
		History: []Event{{At: now, What: "placed via " + source}},
	}
	b.Settings.NextPO++
	b.Orders = append(b.Orders, o)
	return o, nil
}

// take moves stock for priced lines: sign 1 holds it, −1 puts it back.
func (b *Book) take(lines []Line, sign int) {
	for _, l := range lines {
		if i := b.itemIndex(l.SKU); i >= 0 {
			b.Items[i].Stock -= sign * l.Qty
			if b.Items[i].Stock < 0 {
				b.Items[i].Stock = 0
			}
		}
	}
}

func (b *Book) orderIndex(number string) int {
	for i := range b.Orders {
		if b.Orders[i].Number == number {
			return i
		}
	}
	return -1
}

// Order finds an order by number.
func (b *Book) Order(number string) (Order, bool) {
	if i := b.orderIndex(number); i >= 0 {
		return b.Orders[i], true
	}
	return Order{}, false
}

// SetStatus moves an order on. Cancelling puts its stock back.
func (b *Book) SetStatus(number string, to Status, now time.Time) (Order, error) {
	i := b.orderIndex(number)
	if i < 0 {
		return Order{}, fmt.Errorf("no order %s", number)
	}
	o := &b.Orders[i]
	if !CanMove(o.Status, to) {
		return Order{}, fmt.Errorf("%s is %s and cannot become %s", o.Number, o.Status, to)
	}
	if to == Cancelled {
		b.take(o.Lines, -1)
	}
	o.Status = to
	o.Updated = now
	o.History = append(o.History, Event{At: now, What: string(to)})
	return *o, nil
}

// Amend replaces the lines of an order that is still only placed — the
// stockist cutting a line to what is on the shelf, say. Lines already on the
// order keep the unit price the retailer was shown; new lines take today's.
func (b *Book) Amend(number string, wants []Want, now time.Time) (Order, error) {
	i := b.orderIndex(number)
	if i < 0 {
		return Order{}, fmt.Errorf("no order %s", number)
	}
	o := &b.Orders[i]
	if o.Status != Placed {
		return Order{}, fmt.Errorf("%s is %s; only a placed order can be amended", o.Number, o.Status)
	}
	held := map[string]int{}
	frozen := map[string]Money{}
	for _, l := range o.Lines {
		held[strings.ToUpper(l.SKU)] += l.Qty
		frozen[strings.ToUpper(l.SKU)] = l.UnitPrice
	}
	// An amendment keeps the terms the order was placed on, so a new line
	// matches its neighbours even if settings have changed since.
	d := b.quote(pricing{o.Supply, o.Assumed, o.InclTax, o.Discount}, wants, held, frozen)
	if len(d.Problems) > 0 {
		return Order{}, errors.New(strings.Join(d.Problems, "; "))
	}
	before := o.Totals.Total
	b.take(o.Lines, -1)
	b.take(d.Lines, 1)
	o.Lines, o.Totals, o.Updated = d.Lines, d.Totals, now
	o.History = append(o.History, Event{At: now, What: fmt.Sprintf("amended: total %s → %s", before, d.Totals.Total)})
	return *o, nil
}

// OrdersFor lists one retailer's orders, newest first.
func (b *Book) OrdersFor(retailerID string) []Order {
	out := []Order{}
	for i := len(b.Orders) - 1; i >= 0; i-- {
		if b.Orders[i].Retailer.ID == retailerID {
			out = append(out, b.Orders[i])
		}
	}
	return out
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
