package orderlist

import "testing"

func parseCatalog() []Item {
	return []Item{
		{SKU: "PG70", Name: "Parle-G Biscuit 70g", CaseQty: 48, Active: true},
		{SKU: "PG250", Name: "Parle-G Biscuit 250g", CaseQty: 24, Active: true},
		{SKU: "MG70", Name: "Maggi Noodles 70g", CaseQty: 96, Active: true},
		{SKU: "TS1", Name: "Tata Salt 1kg", Active: true, Aliases: []string{"namak"}},
		{SKU: "GD", Name: "Britannia Good Day Cashew 100g", CaseQty: 60, Active: true},
		{SKU: "SURF1", Name: "Surf Excel Easy Wash 1kg", CaseQty: 12, Active: true},
		{SKU: "7UP", Name: "7up 600ml", CaseQty: 24, Active: true},
		{SKU: "GONE", Name: "Lifebuoy Soap 100g", Active: false},
	}
}

func TestParseOrderText(t *testing.T) {
	msg := `[08/12/26, 10:31:05 AM] Ravi Ganesh Stores: Namaste sir, order:
1. Parle G 70g - 10 box
2) maggi x 24
• Tata salt 20
2 ctn good day
surf excel 1kg *5
7up 2 dz
Lifebuoy 100g 10
xyz widget 5
Thank you`
	got := ParseOrderText(msg, parseCatalog())
	type want struct {
		status, sku string
		qty         int
	}
	wants := []want{
		{"skipped", "", 0},
		{"matched", "PG70", 480},
		{"matched", "MG70", 24},
		{"matched", "TS1", 20},
		{"matched", "GD", 120},
		{"matched", "SURF1", 5},
		{"matched", "7UP", 24},
		{"unmatched", "", 0}, // only the inactive soap fits
		{"unmatched", "", 0},
		{"skipped", "", 0},
	}
	if len(got) != len(wants) {
		t.Fatalf("got %d lines: %+v", len(got), got)
	}
	for i, w := range wants {
		g := got[i]
		if g.Status != w.status || g.SKU != w.sku || g.Qty != w.qty {
			t.Errorf("line %d %q: got %s %s %d (%s) %+v; want %s %s %d",
				i, g.Raw, g.Status, g.SKU, g.Qty, g.Note, g.Candidates, w.status, w.sku, w.qty)
		}
	}
}

func TestParseSizeTellsVariantsApart(t *testing.T) {
	got := ParseOrderText("parle g 250g 6 box\nparle g 12", parseCatalog())
	if got[0].SKU != "PG250" || got[0].Qty != 144 || got[0].Status != "matched" {
		t.Errorf("sized line: %+v", got[0])
	}
	// No size given: two variants fit equally well, so a human must choose.
	if got[1].Status != "check" || len(got[1].Candidates) < 2 || got[1].Qty != 12 {
		t.Errorf("unsized line should ask: %+v", got[1])
	}
}

func TestParseNeedsAQuantityAndACaseSize(t *testing.T) {
	got := ParseOrderText("tata salt\nnamak 3 box", parseCatalog())
	if got[0].Status != "check" || got[0].Note != "no quantity found" {
		t.Errorf("no qty: %+v", got[0])
	}
	if got[1].SKU != "TS1" || got[1].Status != "check" || got[1].Qty != 3 {
		t.Errorf("alias with cases but no case size: %+v", got[1])
	}
}

func TestParseByAliasAndSKU(t *testing.T) {
	got := ParseOrderText("PG70 - 96 pcs\nnamak x10\n- 12 pkts maggi", parseCatalog())
	if got[0].SKU != "PG70" || got[0].Qty != 96 {
		t.Errorf("by SKU: %+v", got[0])
	}
	if got[1].SKU != "TS1" || got[1].Qty != 10 {
		t.Errorf("by alias: %+v", got[1])
	}
	if got[2].SKU != "MG70" || got[2].Qty != 12 {
		t.Errorf("pkts before name: %+v", got[2])
	}
}

func TestParseIgnoresQuotedPriceAndCRLF(t *testing.T) {
	got := ParseOrderText("Tata salt 1kg 30 @ 25\r\n", parseCatalog())
	if len(got) != 1 || got[0].Qty != 30 || got[0].SKU != "TS1" {
		t.Errorf("price after @ is not a quantity: %+v", got)
	}
}

func TestParseOtherWhatsAppPrefix(t *testing.T) {
	got := ParseOrderText("08/12/2026, 10:31 am - Ravi: maggi 2 box", parseCatalog())
	if got[0].SKU != "MG70" || got[0].Qty != 192 {
		t.Errorf("Android export prefix: %+v", got[0])
	}
}
