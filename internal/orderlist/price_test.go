package orderlist

import "testing"

func biscuit() Item {
	return Item{SKU: "PG70", Name: "Parle-G Biscuit 70g", HSN: "1905", Unit: "pcs", Price: 450, MRP: 500,
		Tax: 1800, CaseQty: 48, Stock: 1000, Active: true}
}

func TestPriceLineIntraStateExclusive(t *testing.T) {
	// 240 × ₹4.50 = ₹1,080.00; 2% discount = ₹21.60; taxable ₹1,058.40;
	// CGST and SGST at 9% each = ₹95.256 → ₹95.26 each; total ₹1,248.92.
	l, err := PriceLine(biscuit(), 240, 200, IntraState, false)
	if err != nil {
		t.Fatal(err)
	}
	want := Line{Gross: 108000, Discount: 2160, Taxable: 105840, CGST: 9526, SGST: 9526, Total: 124892}
	if l.Gross != want.Gross || l.Discount != want.Discount || l.Taxable != want.Taxable ||
		l.CGST != want.CGST || l.SGST != want.SGST || l.IGST != 0 || l.Total != want.Total {
		t.Errorf("got %+v", l)
	}
}

func TestPriceLineInterState(t *testing.T) {
	l, err := PriceLine(biscuit(), 240, 200, InterState, false)
	if err != nil {
		t.Fatal(err)
	}
	// IGST 18% of ₹1,058.40 = ₹190.512 → ₹190.51.
	if l.IGST != 19051 || l.CGST != 0 || l.SGST != 0 || l.Total != 105840+19051 {
		t.Errorf("got %+v", l)
	}
}

func TestPriceLineInclusiveKeepsTheShownTotal(t *testing.T) {
	it := biscuit()
	it.Price = 1000 // ₹10 inclusive of 18%
	l, err := PriceLine(it, 7, 0, IntraState, true)
	if err != nil {
		t.Fatal(err)
	}
	// net ₹70.00; taxable = 7000 × 100/118 = 5932.2 → 5932; tax 1068 → 534 + 534.
	if l.Total != 7000 || l.Taxable != 5932 || l.CGST != 534 || l.SGST != 534 {
		t.Errorf("got %+v", l)
	}
	// An odd tax amount splits CGST up, SGST the rest, still summing exactly.
	l, _ = PriceLine(it, 3, 0, IntraState, true) // net 3000, taxable 2542.37 → 2542, tax 458
	it.Price = 1001
	l2, _ := PriceLine(it, 1, 0, IntraState, true) // net 1001, taxable 848.3 → 848, tax 153 → 77 + 76
	if l.Taxable+l.Tax() != 3000 || l2.CGST != 77 || l2.SGST != 76 || l2.Total != 1001 {
		t.Errorf("got %+v and %+v", l, l2)
	}
}

func TestPriceLineVATAndNonVAT(t *testing.T) {
	it := Item{SKU: "LM", Name: "Lucky Me Pancit Canton", Unit: "pcs", Price: 1450, Tax: 1200, Active: true, Stock: 99}
	l, _ := PriceLine(it, 10, 0, VATSupply, false)
	if l.VAT != 1740 || l.Total != 16240 {
		t.Errorf("VAT 12%% of ₱145.00 should be ₱17.40: %+v", l)
	}
	l, _ = PriceLine(it, 10, 0, VATSupply, true)
	// ₱145.00 VAT-inclusive: 14500/1.12 = 12946.43 → 12946; VAT 1554.
	if l.Taxable != 12946 || l.VAT != 1554 || l.Total != 14500 {
		t.Errorf("VAT-inclusive: %+v", l)
	}
	l, _ = PriceLine(it, 10, 0, NoTax, false)
	if l.Tax() != 0 || l.TaxRate != 0 || l.Total != 14500 {
		t.Errorf("non-VAT seller should carry no tax: %+v", l)
	}
}

func TestPriceLineZeroRatedAndTooLarge(t *testing.T) {
	it := Item{SKU: "RICE", Name: "Loose rice", Unit: "kg", Price: 4500, Tax: 0}
	l, _ := PriceLine(it, 10, 0, IntraState, true)
	if l.Taxable != 45000 || l.Tax() != 0 {
		t.Errorf("zero-rated inclusive line: %+v", l)
	}
	it.Price = MaxMoney
	if _, err := PriceLine(it, 2, 0, IntraState, false); err == nil {
		t.Error("a line above the maximum should be refused")
	}
}

func TestSumAndByRate(t *testing.T) {
	a, _ := PriceLine(biscuit(), 48, 0, IntraState, false)
	b, _ := PriceLine(Item{SKU: "S", Name: "Salt", Unit: "kg", Price: 2500, Tax: 0}, 20, 0, IntraState, false)
	c, _ := PriceLine(Item{SKU: "O", Name: "Oil", Unit: "l", Price: 15000, Tax: 500}, 5, 0, IntraState, false)
	tot := Sum([]Line{a, b, c})
	if tot.Lines != 3 || tot.Units != 73 || tot.Total != a.Total+b.Total+c.Total || tot.Tax != a.Tax()+c.Tax() {
		t.Errorf("totals: %+v", tot)
	}
	buckets := ByRate([]Line{a, b, c})
	if len(buckets) != 3 || buckets[0].Rate != 0 || buckets[1].Rate != 500 || buckets[2].Rate != 1800 {
		t.Fatalf("buckets: %+v", buckets)
	}
	if buckets[2].Taxable != a.Taxable || buckets[2].Tax != a.Tax() {
		t.Errorf("18%% bucket: %+v", buckets[2])
	}
}

func TestSupplyFor(t *testing.T) {
	s := DefaultSettings()
	s.State = "29"
	if sup, assumed := SupplyFor(s, Retailer{State: "29"}); sup != IntraState || assumed {
		t.Errorf("same state: %s %v", sup, assumed)
	}
	if sup, _ := SupplyFor(s, Retailer{State: "33"}); sup != InterState {
		t.Errorf("other state: %s", sup)
	}
	if sup, assumed := SupplyFor(s, Retailer{}); sup != IntraState || !assumed {
		t.Errorf("unknown state should be assumed intra-state: %s %v", sup, assumed)
	}
	s.Market = Philippines
	if sup, _ := SupplyFor(s, Retailer{}); sup != NoTax {
		t.Errorf("non-VAT PH: %s", sup)
	}
	s.VAT = true
	if sup, _ := SupplyFor(s, Retailer{}); sup != VATSupply {
		t.Errorf("VAT PH: %s", sup)
	}
}
