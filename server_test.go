package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/orderlist-stockist-catalog-po/internal/orderlist"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{
		"index.html":       {Data: []byte("<!DOCTYPE html><title>console</title>")},
		"c.html":           {Data: []byte("<!DOCTYPE html><title>catalog</title>")},
		"assets/style.css": {Data: []byte("body{}")},
	}
	s := NewServer(store, ui)
	s.now = func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC) }
	return s, path
}

func call(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, rd)
	req.Host = "127.0.0.1:8080"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body.String(), err)
	}
	return v
}

func setup(t *testing.T, s *Server) orderlist.Retailer {
	t.Helper()
	settings := orderlist.DefaultSettings()
	settings.Name, settings.State = "Sri Lakshmi Agencies", "29"
	if rec := call(t, s, "PUT", "/api/settings", settings); rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	for _, it := range []orderlist.Item{
		{SKU: "PG70", Name: "Parle-G Biscuit 70g", HSN: "1905", Unit: "pcs", Price: 450, Tax: 1800, CaseQty: 48, Stock: 500, Active: true},
		{SKU: "TS1", Name: "Tata Salt 1kg", HSN: "2501", Unit: "pcs", Price: 2500, Tax: 0, Stock: 40, Active: true},
	} {
		if rec := call(t, s, "PUT", "/api/item", it); rec.Code != 200 {
			t.Fatalf("item: %d %s", rec.Code, rec.Body)
		}
	}
	rec := call(t, s, "PUT", "/api/retailer", orderlist.Retailer{Name: "Ganesh Stores", Phone: "9845012345", State: "29", Active: true})
	if rec.Code != 200 {
		t.Fatalf("retailer: %d %s", rec.Code, rec.Body)
	}
	return decode[orderlist.Retailer](t, rec)
}

func TestRetailerLinkFlow(t *testing.T) {
	s, path := newTestServer(t)
	r := setup(t, s)
	share := s.ShareHandler()
	base := "/api/c/" + r.Token

	if rec := call(t, share, "GET", "/c/"+r.Token, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "catalog") {
		t.Fatalf("catalog page: %d %s", rec.Code, rec.Body)
	}
	cat := decode[catalogResponse](t, call(t, share, "GET", base+"/catalog", nil))
	if cat.Retailer != "Ganesh Stores" || len(cat.Items) != 2 || cat.Supply != orderlist.IntraState {
		t.Fatalf("catalog: %+v", cat)
	}
	q := decode[orderlist.Draft](t, call(t, share, "POST", base+"/quote", map[string]any{"lines": []orderlist.Want{{SKU: "PG70", Qty: 96}}}))
	if len(q.Problems) != 0 || q.Totals.Total != 43200+7776 {
		t.Fatalf("quote: %+v", q)
	}
	rec := call(t, share, "POST", base+"/order", map[string]any{"lines": []orderlist.Want{{SKU: "PG70", Qty: 96}, {SKU: "TS1", Qty: 5}}, "note": "Tuesday"})
	if rec.Code != 200 {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}
	o := decode[orderlist.Order](t, rec)
	if o.Number != "PO-000001" || o.Source != "link" || o.Totals.Lines != 2 {
		t.Fatalf("order: %+v", o)
	}
	if rec := call(t, share, "POST", base+"/order", map[string]any{"lines": []orderlist.Want{{SKU: "TS1", Qty: 999}}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an order beyond stock: %d", rec.Code)
	}
	mine := decode[[]orderlist.Order](t, call(t, share, "GET", base+"/orders", nil))
	if len(mine) != 1 {
		t.Errorf("orders: %d", len(mine))
	}
	// The order was saved to disk, with the stock held.
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "PO-000001") || !strings.Contains(string(raw), `"stock": 404`) {
		t.Errorf("data file: %v", err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("data file permissions: %v", st.Mode().Perm())
	}
}

func TestShareHandlerExposesNoConsole(t *testing.T) {
	s, _ := newTestServer(t)
	r := setup(t, s)
	share := s.ShareHandler()
	for _, target := range []string{"/", "/index.html", "/api/state", "/api/catalog.csv", "/api/order?number=PO-000001"} {
		if rec := call(t, share, "GET", target, nil); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("share %s answered %d", target, rec.Code)
		}
	}
	if rec := call(t, share, "PUT", "/api/item", orderlist.Item{SKU: "X", Name: "x", Price: 1}); rec.Code == 200 {
		t.Error("share must not accept catalog writes")
	}
	for _, bad := range []string{"0123456789abcdef0123456789abcdef", "short"} {
		if rec := call(t, share, "GET", "/api/c/"+bad+"/catalog", nil); rec.Code != http.StatusNotFound {
			t.Errorf("bad token %s: %d", bad, rec.Code)
		}
	}
	if rec := call(t, share, "GET", "/assets/style.css", nil); rec.Code != 200 {
		t.Errorf("assets on share: %d", rec.Code)
	}
	if rec := call(t, share, "GET", "/c/"+r.Token, nil); rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("security headers missing")
	}
}

func TestConsoleRefusesForeignHostAndNonJSON(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.Host = "evil.example:8080"
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("rebinding host: %d", rec.Code)
	}
	for _, host := range []string{"localhost:8080", "127.0.0.1:8080", "[::1]:8080", "192.168.1.5:8080"} {
		if !localHost(host) {
			t.Errorf("%s should be allowed", host)
		}
	}

	req = httptest.NewRequest("PUT", "/api/item", strings.NewReader(`{"sku":"A","name":"a","price":1}`))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a text/plain write must be refused: %d", rec.Code)
	}
}

func TestOrderLifecycleOverAPI(t *testing.T) {
	s, _ := newTestServer(t)
	r := setup(t, s)

	parsed := decode[[]orderlist.Parsed](t, call(t, s, "POST", "/api/parse", map[string]string{"text": "Parle G 70g 2 box\ntata salt 10"}))
	if len(parsed) != 2 || parsed[0].Qty != 96 || parsed[1].SKU != "TS1" {
		t.Fatalf("parse: %+v", parsed)
	}
	rec := call(t, s, "POST", "/api/order", map[string]any{"retailerId": r.ID, "source": "whatsapp",
		"lines": []orderlist.Want{{SKU: parsed[0].SKU, Qty: parsed[0].Qty}, {SKU: parsed[1].SKU, Qty: parsed[1].Qty}}})
	if rec.Code != 200 {
		t.Fatalf("place: %d %s", rec.Code, rec.Body)
	}
	o := decode[orderlist.Order](t, rec)

	d := decode[orderDetail](t, call(t, s, "PUT", "/api/order/lines", map[string]any{"number": o.Number, "lines": []orderlist.Want{{SKU: "PG70", Qty: 48}}}))
	if d.Order.Totals.Lines != 1 || d.Order.Lines[0].Qty != 48 {
		t.Fatalf("amend: %+v", d.Order)
	}
	d = decode[orderDetail](t, call(t, s, "POST", "/api/order/status", map[string]string{"number": o.Number, "status": "confirmed"}))
	if d.Order.Status != orderlist.Confirmed || !strings.Contains(d.Confirmation.Text, "CONFIRMED") || d.PlaceName != "29 Karnataka" {
		t.Fatalf("confirm: %+v", d)
	}
	if !strings.HasPrefix(d.Confirmation.Link, "https://wa.me/919845012345") {
		t.Errorf("link: %s", d.Confirmation.Link)
	}
	if rec := call(t, s, "POST", "/api/order/status", map[string]string{"number": o.Number, "status": "placed"}); rec.Code != 400 {
		t.Errorf("confirmed → placed must fail: %d", rec.Code)
	}
	rec = call(t, s, "GET", "/api/order.csv?number="+o.Number, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TOTAL") || !strings.Contains(rec.Header().Get("Content-Disposition"), "PO-000001.csv") {
		t.Errorf("order csv: %d %s", rec.Code, rec.Body)
	}
	st := decode[stateResponse](t, call(t, s, "GET", "/api/state", nil))
	if len(st.Orders) != 1 || st.Orders[0].Status != orderlist.Confirmed || st.Settings.NextPO != 2 {
		t.Errorf("state: %+v", st.Orders)
	}
}

func TestCatalogCSVImportOverAPI(t *testing.T) {
	s, _ := newTestServer(t)
	setup(t, s)
	csv := "sku,name,price,tax_rate,stock\nNEW1,New Item 1kg,10.50,5,20\nBAD,,1,1,1\n"
	req := httptest.NewRequest("POST", "/api/catalog.csv?mode=merge", strings.NewReader(csv))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "text/csv")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := decode[importResponse](t, rec)
	if rec.Code != 200 || out.Read != 1 || out.Items != 3 || len(out.Warnings) != 1 {
		t.Fatalf("merge: %d %+v", rec.Code, out)
	}
	req = httptest.NewRequest("POST", "/api/catalog.csv?mode=replace", strings.NewReader(csv))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "text/csv")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if out = decode[importResponse](t, rec); out.Items != 1 {
		t.Errorf("replace: %+v", out)
	}
	req = httptest.NewRequest("POST", "/api/catalog.csv", strings.NewReader(csv))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain import: %d", rec.Code)
	}
	if rec := call(t, s, "GET", "/api/catalog.csv", nil); !strings.HasPrefix(rec.Body.String(), "sku,name") {
		t.Errorf("export: %s", rec.Body)
	}
}

func TestStoreReloadsWhatItSaved(t *testing.T) {
	s, path := newTestServer(t)
	r := setup(t, s)
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(b *orderlist.Book) {
		if got, ok := b.RetailerByToken(r.Token); !ok || got.Name != "Ganesh Stores" || len(b.Items) != 2 {
			t.Errorf("reloaded book: %+v", b)
		}
	})
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt data file must be reported, not replaced")
	}
	if _, err := OpenStore(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Errorf("a missing file starts empty: %v", err)
	}
}
