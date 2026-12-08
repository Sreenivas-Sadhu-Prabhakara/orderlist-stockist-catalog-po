package orderlist

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// CatalogHeader is the column order of a catalog CSV. Prices are written in
// rupees/pesos with two decimals, the way a stockist's spreadsheet holds them.
var CatalogHeader = []string{"sku", "name", "category", "hsn", "unit", "price", "mrp", "tax_rate",
	"case_qty", "case_only", "moq", "stock", "active", "aliases"}

// WriteCatalogCSV writes the catalog as a spreadsheet the stockist can edit.
func WriteCatalogCSV(w io.Writer, items []Item) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(CatalogHeader); err != nil {
		return err
	}
	for _, it := range items {
		if err := cw.Write([]string{
			safeCell(it.SKU), safeCell(it.Name), safeCell(it.Category), safeCell(it.HSN), safeCell(it.Unit),
			it.Price.String(), it.MRP.String(), it.Tax.String(),
			strconv.Itoa(it.CaseQty), yesNo(it.CaseOnly), strconv.Itoa(it.MOQ), strconv.Itoa(it.Stock),
			yesNo(it.Active), safeCell(strings.Join(it.Aliases, "; ")),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ReadCatalogCSV reads a catalog spreadsheet. Columns are found by header
// name, so a stockist can reorder or drop optional ones; sku, name and price
// are required. A bad row becomes a warning naming its line and is skipped —
// one typo does not refuse a five-hundred-row file.
func ReadCatalogCSV(r io.Reader, market Market) ([]Item, []string, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err == io.EOF {
		return nil, nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the header: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		col[strings.ReplaceAll(h, " ", "_")] = i
	}
	for _, need := range []string{"sku", "name", "price"} {
		if _, ok := col[need]; !ok {
			return nil, nil, fmt.Errorf("the header has no %q column", need)
		}
	}

	items := []Item{}
	warnings := []string{}
	for line := 2; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(unsafeCell(rec[i]))
			}
			return ""
		}
		if get("sku") == "" && get("name") == "" {
			continue
		}
		it, err := catalogRow(get)
		if err == nil {
			err = it.Validate(market)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		items = append(items, it)
		if len(items) > 20000 {
			return nil, nil, errors.New("more than 20,000 items; split the file")
		}
	}
	return items, warnings, nil
}

func catalogRow(get func(string) string) (Item, error) {
	it := Item{SKU: get("sku"), Name: get("name"), Category: get("category"), HSN: get("hsn"),
		Unit: get("unit"), Active: true, Aliases: []string{}}
	var err error
	if it.Price, err = ParseMoney(get("price")); err != nil {
		return it, err
	}
	if it.MRP, err = ParseMoney(get("mrp")); err != nil {
		return it, err
	}
	if it.Tax, err = ParseRate(get("tax_rate")); err != nil {
		return it, err
	}
	ints := []struct {
		name string
		dst  *int
	}{{"case_qty", &it.CaseQty}, {"moq", &it.MOQ}, {"stock", &it.Stock}}
	for _, f := range ints {
		if v := get(f.name); v != "" {
			n, err := strconv.Atoi(strings.ReplaceAll(v, ",", ""))
			if err != nil {
				return it, fmt.Errorf("%s %q is not a whole number", f.name, v)
			}
			*f.dst = n
		}
	}
	it.CaseOnly = isYes(get("case_only"))
	if v := get("active"); v != "" {
		it.Active = isYes(v)
	}
	for _, a := range strings.Split(get("aliases"), ";") {
		if a = strings.TrimSpace(a); a != "" {
			it.Aliases = append(it.Aliases, a)
		}
	}
	return it, nil
}

// WriteOrderCSV writes one purchase order's lines with every tax column, for
// the stockist's billing software or accountant.
func WriteOrderCSV(w io.Writer, o Order) error {
	cw := csv.NewWriter(w)
	rows := [][]string{{"po_number", "date", "retailer", "retailer_tax_id", "sku", "item", "hsn", "unit",
		"qty", "unit_price", "gross", "discount", "taxable", "tax_rate", "cgst", "sgst", "igst", "vat", "line_total"}}
	for _, l := range o.Lines {
		rows = append(rows, []string{o.Number, o.Created.Format("2006-01-02"), safeCell(o.Retailer.Name),
			safeCell(o.Retailer.TaxID), safeCell(l.SKU), safeCell(l.Name), safeCell(l.HSN), safeCell(l.Unit),
			strconv.Itoa(l.Qty), l.UnitPrice.String(), l.Gross.String(), l.Discount.String(),
			l.Taxable.String(), l.TaxRate.String(), l.CGST.String(), l.SGST.String(), l.IGST.String(),
			l.VAT.String(), l.Total.String()})
	}
	t := o.Totals
	rows = append(rows, []string{o.Number, o.Created.Format("2006-01-02"), "TOTAL", "", "", "", "", "",
		strconv.Itoa(t.Units), "", t.Gross.String(), t.Discount.String(), t.Taxable.String(), "",
		t.CGST.String(), t.SGST.String(), t.IGST.String(), t.VAT.String(), t.Total.String()})
	if err := cw.WriteAll(rows); err != nil {
		return err
	}
	return cw.Error()
}

// safeCell stops a cell a spreadsheet would run as a formula. A retailer
// name is typed by someone else and ends up opened in Excel.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// unsafeCell undoes safeCell on the way back in.
func unsafeCell(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func isYes(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "y", "true", "1":
		return true
	}
	return false
}
