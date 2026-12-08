package orderlist

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func sampleBook(t *testing.T) (*Book, Retailer) {
	t.Helper()
	b := New()
	b.Settings.State = "29"
	b.Settings.Name = "Sri Lakshmi Agencies"
	for _, it := range []Item{
		biscuit(),
		{SKU: "MG70", Name: "Maggi Noodles 70g", HSN: "1902", Unit: "pcs", Price: 1300, Tax: 1200, CaseQty: 96, CaseOnly: true, Stock: 192, Active: true},
		{SKU: "TS1", Name: "Tata Salt 1kg", HSN: "2501", Unit: "pcs", Price: 2500, Tax: 0, MOQ: 10, Stock: 50, Active: true, Aliases: []string{"namak"}},
		{SKU: "OLD", Name: "Discontinued Soap", Unit: "pcs", Price: 1000, Tax: 1800, Stock: 5, Active: false},
	} {
		if _, err := b.PutItem(it); err != nil {
			t.Fatal(err)
		}
	}
	r, err := b.PutRetailer(Retailer{Name: "Ganesh Stores", Phone: "98450 12345", TaxID: "29AAGCB7383J1Z4", Discount: 200, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	return b, r
}

func TestPutRetailerAssignsIDTokenAndState(t *testing.T) {
	b, r := sampleBook(t)
	if r.ID != "R001" || len(r.Token) != 32 || r.State != "29" {
		t.Fatalf("new retailer: %+v", r)
	}
	r.Name = "Ganesh General Stores"
	r.Token = "attacker-chosen"
	up, err := b.PutRetailer(r)
	if err != nil || up.Token == "attacker-chosen" || up.Name != "Ganesh General Stores" {
		t.Errorf("an update must keep the server's token: %+v %v", up, err)
	}
	if _, err := b.PutRetailer(Retailer{Name: "Typo", TaxID: "29AAGCB7383J1Z5"}); err == nil {
		t.Error("a GSTIN with a wrong check character should be refused")
	}
	if _, err := b.PutRetailer(Retailer{ID: "R999", Name: "Ghost"}); err == nil {
		t.Error("updating a missing retailer should fail")
	}
}

func TestRetailerByToken(t *testing.T) {
	b, r := sampleBook(t)
	if got, ok := b.RetailerByToken(r.Token); !ok || got.ID != r.ID {
		t.Fatal("the retailer's own token should find them")
	}
	if _, ok := b.RetailerByToken(strings.Repeat("0", 32)); ok {
		t.Error("a wrong token must not find anyone")
	}
	if _, ok := b.RetailerByToken(""); ok {
		t.Error("an empty token must not find anyone")
	}
	rot, _ := b.RotateToken(r.ID)
	if _, ok := b.RetailerByToken(r.Token); ok || rot.Token == r.Token {
		t.Error("a rotated token must stop the old link")
	}
	rot.Active = false
	b.PutRetailer(rot)
	if _, ok := b.RetailerByToken(rot.Token); ok {
		t.Error("an inactive account's link must not work")
	}
}

func TestCatalogForHidesInactiveAndBandsStock(t *testing.T) {
	b, r := sampleBook(t)
	offers := b.CatalogFor(r)
	if len(offers) != 3 {
		t.Fatalf("want 3 active offers, got %d", len(offers))
	}
	by := map[string]Offer{}
	for _, o := range offers {
		by[o.SKU] = o
	}
	if by["PG70"].NetPrice != 441 || by["PG70"].Band != "in" || by["PG70"].Stock != nil {
		t.Errorf("PG70 offer: %+v", by["PG70"])
	}
	if by["MG70"].Step != 96 {
		t.Errorf("a case-only item should step by the case: %+v", by["MG70"])
	}
	b.Settings.StockView = "exact"
	b.Settings.LowStockAt = 60
	for _, o := range b.CatalogFor(r) {
		if o.SKU == "TS1" && (o.Stock == nil || *o.Stock != 50 || o.Band != "low") {
			t.Errorf("exact stock: %+v", o)
		}
	}
}

func TestQuoteNamesEveryProblem(t *testing.T) {
	b, r := sampleBook(t)
	d, err := b.Quote(r.ID, []Want{
		{SKU: "pg70", Qty: 100}, {SKU: "PG70", Qty: 20}, // merged to 120
		{SKU: "MG70", Qty: 50}, // not a whole case
		{SKU: "TS1", Qty: 5},   // under MOQ
		{SKU: "OLD", Qty: 1},   // inactive
		{SKU: "NOPE", Qty: 1},  // unknown
		{SKU: "TS1", Qty: 0},   // ignored
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Lines) != 3 || d.Lines[0].Qty != 120 {
		t.Errorf("lines: %+v", d.Lines)
	}
	joined := strings.Join(d.Problems, "|")
	for _, want := range []string{"whole cases of 96", "minimum order is 10", "not available", "NOPE is not in the catalog"} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems %q should mention %q", joined, want)
		}
	}
	d, _ = b.Quote(r.ID, []Want{{SKU: "TS1", Qty: 60}})
	if len(d.Problems) != 1 || !strings.Contains(d.Problems[0], "only 50") {
		t.Errorf("stock shortfall: %v", d.Problems)
	}
	d, _ = b.Quote(r.ID, nil)
	if len(d.Problems) != 1 {
		t.Errorf("an empty order is a problem: %v", d.Problems)
	}
}

func TestPlaceHoldsStockAndNumbers(t *testing.T) {
	b, r := sampleBook(t)
	o, err := b.Place(r.ID, []Want{{SKU: "PG70", Qty: 240}, {SKU: "MG70", Qty: 96}}, "deliver Tuesday", "link", now)
	if err != nil {
		t.Fatal(err)
	}
	if o.Number != "PO-000001" || o.Status != Placed || o.Supply != IntraState || o.Discount != 200 || o.Source != "link" {
		t.Errorf("order: %+v", o)
	}
	if it, _ := b.Item("PG70"); it.Stock != 760 {
		t.Errorf("stock should be held: %d", it.Stock)
	}
	o2, err := b.Place(r.ID, []Want{{SKU: "TS1", Qty: 10}}, "", "bogus", now)
	if err != nil || o2.Number != "PO-000002" || o2.Source != "manual" {
		t.Errorf("second order: %+v %v", o2, err)
	}
	// A failing order changes nothing at all.
	before := b.Settings.NextPO
	if _, err := b.Place(r.ID, []Want{{SKU: "PG70", Qty: 10}, {SKU: "TS1", Qty: 999}}, "", "link", now); err == nil {
		t.Fatal("an order beyond stock should be refused")
	}
	if it, _ := b.Item("PG70"); it.Stock != 760 || b.Settings.NextPO != before || len(b.Orders) != 2 {
		t.Error("a refused order must not move stock or numbers")
	}
	if got := b.OrdersFor(r.ID); len(got) != 2 || got[0].Number != "PO-000002" {
		t.Errorf("OrdersFor newest first: %d", len(got))
	}
}

func TestPlaceInterStateRetailer(t *testing.T) {
	b, _ := sampleBook(t)
	r, err := b.PutRetailer(Retailer{Name: "Chennai Mart", TaxID: "27AAPFU0939F1ZV", State: "33", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	o, err := b.Place(r.ID, []Want{{SKU: "PG70", Qty: 10}}, "", "manual", now)
	if err != nil || o.Supply != InterState || o.Lines[0].IGST == 0 {
		t.Errorf("inter-state: %+v %v", o, err)
	}
}

func TestStatusMovesAndCancelReturnsStock(t *testing.T) {
	b, r := sampleBook(t)
	o, _ := b.Place(r.ID, []Want{{SKU: "TS1", Qty: 20}}, "", "link", now)
	if _, err := b.SetStatus(o.Number, Dispatched, now); err == nil {
		t.Error("placed → dispatched should need a confirmation first")
	}
	if _, err := b.SetStatus(o.Number, Confirmed, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetStatus(o.Number, Cancelled, now); err != nil {
		t.Fatal(err)
	}
	if it, _ := b.Item("TS1"); it.Stock != 50 {
		t.Errorf("cancel should return stock: %d", it.Stock)
	}
	if _, err := b.SetStatus(o.Number, Confirmed, now); err == nil {
		t.Error("a cancelled order cannot come back")
	}
	if _, err := b.SetStatus("PO-999", Confirmed, now); err == nil {
		t.Error("unknown order")
	}
	got, _ := b.Order(o.Number)
	if len(got.History) != 3 {
		t.Errorf("history: %+v", got.History)
	}
}

func TestAmendKeepsFrozenPricesAndAdjustsStock(t *testing.T) {
	b, r := sampleBook(t)
	o, _ := b.Place(r.ID, []Want{{SKU: "TS1", Qty: 40}}, "", "link", now)
	// The price goes up after the order was placed.
	it, _ := b.Item("TS1")
	it.Price = 3000
	b.PutItem(it)

	// Short supply: cut to 30, and add biscuits at today's price.
	am, err := b.Amend(o.Number, []Want{{SKU: "TS1", Qty: 30}, {SKU: "PG70", Qty: 48}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if am.Lines[0].UnitPrice != 2500 {
		t.Errorf("the amended line must keep its original price: %d", am.Lines[0].UnitPrice)
	}
	if am.Lines[1].Discount == 0 {
		t.Error("a new line takes the order's trade discount")
	}
	if it, _ := b.Item("TS1"); it.Stock != 20 {
		t.Errorf("TS1 stock after amend: %d", it.Stock)
	}
	// It may use all the stock it already held plus what is left.
	if _, err := b.Amend(o.Number, []Want{{SKU: "TS1", Qty: 50}}, now); err != nil {
		t.Errorf("held stock should count as available: %v", err)
	}
	if _, err := b.Amend(o.Number, []Want{{SKU: "TS1", Qty: 51}}, now); err == nil {
		t.Error("beyond held + shelf should fail")
	}
	if it, _ := b.Item("TS1"); it.Stock != 0 {
		t.Errorf("a failed amend must leave stock alone: %d", it.Stock)
	}
	b.SetStatus(o.Number, Confirmed, now)
	if _, err := b.Amend(o.Number, []Want{{SKU: "TS1", Qty: 10}}, now); err == nil {
		t.Error("a confirmed order cannot be amended")
	}
}

func TestItemValidation(t *testing.T) {
	b := New()
	bad := []Item{
		{SKU: "", Name: "x", Price: 1},
		{SKU: "A B", Name: "x", Price: 1},
		{SKU: "A", Name: "", Price: 1},
		{SKU: "A", Name: "x", Price: 0},
		{SKU: "A", Name: "x", Price: 1, HSN: "12"},
		{SKU: "A", Name: "x", Price: 1, CaseOnly: true, CaseQty: 1},
		{SKU: "A", Name: "x", Price: 1, Stock: -1},
		{SKU: "A", Name: "x", Price: 1, Tax: 10001},
	}
	for _, it := range bad {
		if _, err := b.PutItem(it); err == nil {
			t.Errorf("item %+v should be refused", it)
		}
	}
	got, err := b.PutItem(Item{SKU: "A", Name: " x ", Price: 1, Aliases: []string{" a ", ""}})
	if err != nil || got.Unit != "pcs" || got.Name != "x" || len(got.Aliases) != 1 {
		t.Errorf("cleaned item: %+v %v", got, err)
	}
	b.PutItem(Item{SKU: "a", Name: "renamed", Price: 2})
	if len(b.Items) != 1 || b.Items[0].Name != "renamed" || b.Items[0].SKU != "A" {
		t.Errorf("SKU match should ignore case: %+v", b.Items)
	}
	if !b.RemoveItem("A") || b.RemoveItem("A") {
		t.Error("remove once")
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mut := range []func(*Settings){
		func(s *Settings) { s.Market = "US" },
		func(s *Settings) { s.State = "99" },
		func(s *Settings) { s.StockView = "fuzzy" },
		func(s *Settings) { s.NextPO = 0 },
		func(s *Settings) { s.POPrefix = "THIS-IS-TOO-LONG" },
	} {
		c := DefaultSettings()
		mut(&c)
		if c.Validate() == nil {
			t.Errorf("settings %+v should be refused", c)
		}
	}
}

func TestCheckGSTIN(t *testing.T) {
	for _, ok := range []string{"27AAPFU0939F1ZV", "29AAGCB7383J1Z4"} {
		if err := CheckGSTIN(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"27AAPFU0939F1ZW", "99AAPFU0939F1ZV", "27AAPFU0939F1Z", "27aapfu0939f1zv", "27AAPFU0939F1XV"} {
		if CheckGSTIN(bad) == nil {
			t.Errorf("%s should fail", bad)
		}
	}
	if n, ok := StateName("29"); !ok || n != "Karnataka" {
		t.Error("29 is Karnataka")
	}
	if s := States(); len(s) < 36 || s[0].Code != "01" {
		t.Errorf("States: %d", len(s))
	}
}

func TestSetSettingsGuardsThePOCounter(t *testing.T) {
	b, r := sampleBook(t)
	b.Place(r.ID, []Want{{SKU: "TS1", Qty: 10}}, "", "link", now)
	b.Place(r.ID, []Want{{SKU: "TS1", Qty: 10}}, "", "link", now)
	s := b.Settings
	s.NextPO = 2
	if err := b.SetSettings(s); err == nil || !strings.Contains(err.Error(), "start at 3") {
		t.Errorf("moving the counter back onto PO-000002 should fail: %v", err)
	}
	s.NextPO = 100
	if err := b.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	s.POPrefix, s.NextPO = "SLA/27-", 1 // a new prefix starts its own series
	if err := b.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	if o, _ := b.Place(r.ID, []Want{{SKU: "TS1", Qty: 10}}, "", "link", now); o.Number != "SLA/27-000001" {
		t.Errorf("number: %s", o.Number)
	}
}
