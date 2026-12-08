package orderlist

import (
	"bytes"
	"strings"
	"testing"
)

func TestCatalogCSVRoundTrip(t *testing.T) {
	b, _ := sampleBook(t)
	b.Items[0].Name = "=HYPERLINK(\"x\")"
	var buf bytes.Buffer
	if err := WriteCatalogCSV(&buf, b.Items); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'=HYPERLINK") {
		t.Error("a formula-looking cell must be neutralised on export")
	}
	items, warnings, err := ReadCatalogCSV(&buf, India)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v %v", err, warnings)
	}
	if len(items) != len(b.Items) {
		t.Fatalf("got %d items, want %d", len(items), len(b.Items))
	}
	for i := range items {
		a, w := items[i], b.Items[i]
		if a.SKU != w.SKU || a.Name != w.Name || a.Price != w.Price || a.Tax != w.Tax || a.CaseOnly != w.CaseOnly ||
			a.Stock != w.Stock || a.Active != w.Active || strings.Join(a.Aliases, ";") != strings.Join(w.Aliases, ";") {
			t.Errorf("row %d: %+v != %+v", i, a, w)
		}
	}
}

func TestReadCatalogCSVWarnsPerLine(t *testing.T) {
	in := "\ufeffSKU,Name,Price,Tax Rate,Stock\n" +
		"A1,Good item,12.50,18,100\n" +
		"A2,Bad price,12.505,18,1\n" +
		",,,,\n" +
		"A3,Bad stock,5,5,lots\n" +
		"A4,No tax column value,7,,3\n"
	items, warnings, err := ReadCatalogCSV(strings.NewReader(in), India)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Price != 1250 || items[0].Tax != 1800 || items[1].Tax != 0 || !items[0].Active {
		t.Errorf("items: %+v", items)
	}
	if len(warnings) != 2 || !strings.HasPrefix(warnings[0], "line 3") || !strings.HasPrefix(warnings[1], "line 5") {
		t.Errorf("warnings: %v", warnings)
	}
	if _, _, err := ReadCatalogCSV(strings.NewReader("sku,name\nA,b\n"), India); err == nil {
		t.Error("a file without a price column should be refused")
	}
	if _, _, err := ReadCatalogCSV(strings.NewReader(""), India); err == nil {
		t.Error("an empty file should be refused")
	}
}

func TestWriteOrderCSV(t *testing.T) {
	b, r := sampleBook(t)
	o, _ := b.Place(r.ID, []Want{{SKU: "PG70", Qty: 48}, {SKU: "TS1", Qty: 10}}, "", "link", now)
	var buf bytes.Buffer
	if err := WriteOrderCSV(&buf, o); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(rows) != 4 || !strings.Contains(rows[3], "TOTAL") || !strings.HasSuffix(rows[3], o.Totals.Total.String()) {
		t.Errorf("csv: %q", buf.String())
	}
}

func TestConfirmAndWhatsAppNumber(t *testing.T) {
	b, r := sampleBook(t)
	o, _ := b.Place(r.ID, []Want{{SKU: "PG70", Qty: 48}}, "", "link", now)
	o, _ = b.SetStatus(o.Number, Confirmed, now)
	c := Confirm(o, b.Settings)
	for _, want := range []string{"PO-000001 — CONFIRMED", "Ganesh Stores", "Parle-G Biscuit 70g — 48 pcs × ₹4.50 = ₹216.00", "CGST:", "*Total: ", "Sri Lakshmi Agencies"} {
		if !strings.Contains(c.Text, want) {
			t.Errorf("confirmation should contain %q:\n%s", want, c.Text)
		}
	}
	if !strings.HasPrefix(c.Link, "https://wa.me/919845012345?text=") {
		t.Errorf("link: %s", c.Link)
	}
	if len(c.TemplateParams) != 5 || c.TemplateParams[1] != "PO-000001" {
		t.Errorf("params: %v", c.TemplateParams)
	}
	cases := []struct {
		in   string
		m    Market
		want string
	}{
		{"98450 12345", India, "919845012345"},
		{"098450 12345", India, "919845012345"},
		{"+91 98450 12345", India, "919845012345"},
		{"0917 123 4567", Philippines, "639171234567"},
		{"917 123 4567", Philippines, "639171234567"},
		{"+63 917 123 4567", Philippines, "639171234567"},
		{"12345", India, ""},
		{"", Philippines, ""},
	}
	for _, c := range cases {
		if got := WhatsAppNumber(c.in, c.m); got != c.want {
			t.Errorf("WhatsAppNumber(%q, %s) = %q, want %q", c.in, c.m, got, c.want)
		}
	}
}
