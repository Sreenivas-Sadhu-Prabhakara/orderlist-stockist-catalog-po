package orderlist

import (
	"fmt"
	"sort"
)

// Supply says which tax columns an order carries.
type Supply string

const (
	// IntraState is an Indian supply inside one state: CGST + SGST.
	IntraState Supply = "intra"
	// InterState is an Indian supply across states: IGST.
	InterState Supply = "inter"
	// VATSupply is a Philippine sale by a VAT-registered stockist.
	VATSupply Supply = "vat"
	// NoTax is a Philippine sale by a non-VAT stockist: no output tax column.
	NoTax Supply = "none"
)

// SupplyFor decides the tax treatment of an order from the stockist's
// settings and the retailer's state. In India a supply of goods to a place in
// the stockist's own state is intra-state; anywhere else is inter-state. When
// the retailer's state is not recorded the stockist's own state is assumed,
// and assumed is returned true so the purchase order can say so.
func SupplyFor(s Settings, r Retailer) (supply Supply, assumed bool) {
	if s.Market == Philippines {
		if s.VAT {
			return VATSupply, false
		}
		return NoTax, false
	}
	if r.State == "" || s.State == "" {
		return IntraState, true
	}
	if r.State == s.State {
		return IntraState, false
	}
	return InterState, false
}

// Line is one priced row of a purchase order. Every figure is frozen at the
// moment the order is placed, so a later price change never rewrites an order
// the retailer has already seen.
type Line struct {
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	HSN       string `json:"hsn"`
	Unit      string `json:"unit"`
	Qty       int    `json:"qty"`
	CaseQty   int    `json:"caseQty"`
	UnitPrice Money  `json:"unitPrice"`
	Gross     Money  `json:"gross"`    // qty × unit price
	Discount  Money  `json:"discount"` // the retailer's trade discount
	Taxable   Money  `json:"taxable"`  // value the tax is charged on
	TaxRate   Rate   `json:"taxRate"`
	CGST      Money  `json:"cgst"`
	SGST      Money  `json:"sgst"`
	IGST      Money  `json:"igst"`
	VAT       Money  `json:"vat"`
	Total     Money  `json:"total"`
}

// Tax is the sum of whichever tax columns the line carries.
func (l Line) Tax() Money { return l.CGST + l.SGST + l.IGST + l.VAT }

// Totals sum an order's lines.
type Totals struct {
	Lines    int   `json:"lines"`
	Units    int   `json:"units"`
	Gross    Money `json:"gross"`
	Discount Money `json:"discount"`
	Taxable  Money `json:"taxable"`
	CGST     Money `json:"cgst"`
	SGST     Money `json:"sgst"`
	IGST     Money `json:"igst"`
	VAT      Money `json:"vat"`
	Tax      Money `json:"tax"`
	Total    Money `json:"total"`
}

// RateBucket is one row of the tax summary a GST or VAT document carries:
// everything charged at one rate.
type RateBucket struct {
	Rate    Rate  `json:"rate"`
	Taxable Money `json:"taxable"`
	Tax     Money `json:"tax"`
}

// PriceLine prices qty units of item for a retailer with the given trade
// discount under the given supply.
//
// Prices exclusive of tax: taxable = gross − discount, and each tax column is
// taxable × its rate, rounded half up to the minor unit. Intra-state GST is
// charged as CGST and SGST at half the rate each, each rounded on its own, as
// they appear on a tax invoice.
//
// Prices inclusive of tax: the net amount already contains the tax. The
// taxable value is backed out as net × 100 / (100 + rate), rounded half up,
// and the tax is the remainder, so the line total is exactly the net price the
// retailer was shown. Intra-state, the remainder is split CGST first (half,
// rounded half up) and SGST the rest.
func PriceLine(item Item, qty int, discount Rate, supply Supply, inclTax bool) (Line, error) {
	l := Line{SKU: item.SKU, Name: item.Name, HSN: item.HSN, Unit: item.Unit, Qty: qty,
		CaseQty: item.CaseQty, UnitPrice: item.Price, TaxRate: item.Tax}
	if supply == NoTax {
		l.TaxRate = 0
	}
	g, err := mulDivRound(int64(item.Price), int64(qty), 1)
	if err != nil || Money(g) > MaxMoney {
		return Line{}, fmt.Errorf("%s: the line value is too large", item.Name)
	}
	l.Gross = Money(g)
	if l.Discount, err = percentOf(l.Gross, discount); err != nil {
		return Line{}, err
	}
	net := l.Gross - l.Discount

	if inclTax && l.TaxRate > 0 {
		t, err := mulDivRound(int64(net), int64(MaxRate), int64(MaxRate+l.TaxRate))
		if err != nil {
			return Line{}, err
		}
		l.Taxable = Money(t)
		tax := net - l.Taxable
		switch supply {
		case IntraState:
			half, _ := mulDivRound(int64(tax), 1, 2)
			l.CGST, l.SGST = Money(half), tax-Money(half)
		case InterState:
			l.IGST = tax
		case VATSupply:
			l.VAT = tax
		}
		l.Total = net
		return l, nil
	}

	l.Taxable = net
	switch supply {
	case IntraState:
		c, err := mulDivRound(int64(l.Taxable), int64(l.TaxRate), 2*int64(MaxRate))
		if err != nil {
			return Line{}, err
		}
		l.CGST, l.SGST = Money(c), Money(c)
	case InterState:
		if l.IGST, err = percentOf(l.Taxable, l.TaxRate); err != nil {
			return Line{}, err
		}
	case VATSupply:
		if l.VAT, err = percentOf(l.Taxable, l.TaxRate); err != nil {
			return Line{}, err
		}
	}
	l.Total = l.Taxable + l.Tax()
	return l, nil
}

// Sum adds up priced lines.
func Sum(lines []Line) Totals {
	var t Totals
	for _, l := range lines {
		t.Lines++
		t.Units += l.Qty
		t.Gross += l.Gross
		t.Discount += l.Discount
		t.Taxable += l.Taxable
		t.CGST += l.CGST
		t.SGST += l.SGST
		t.IGST += l.IGST
		t.VAT += l.VAT
		t.Total += l.Total
	}
	t.Tax = t.CGST + t.SGST + t.IGST + t.VAT
	return t
}

// ByRate groups lines into the per-rate tax summary, lowest rate first.
func ByRate(lines []Line) []RateBucket {
	idx := map[Rate]int{}
	out := []RateBucket{}
	for _, l := range lines {
		i, ok := idx[l.TaxRate]
		if !ok {
			i = len(out)
			idx[l.TaxRate] = i
			out = append(out, RateBucket{Rate: l.TaxRate})
		}
		out[i].Taxable += l.Taxable
		out[i].Tax += l.Tax()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rate < out[j].Rate })
	return out
}
