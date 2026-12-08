package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/orderlist-stockist-catalog-po/internal/orderlist"
)

// maxBodyBytes caps every request body. A catalog CSV of a few thousand rows
// is well inside it.
const maxBodyBytes = 4 << 20

// Server is the stockist's console and the retailer catalog pages over one
// Store. The console is everything; ShareHandler is the retailer-only subset.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	share *http.ServeMux
	now   func() time.Time
}

// NewServer builds both routers.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), share: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func secure(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
}

// ServeHTTP is the console. It answers only to a Host that is an IP address
// or localhost, which stops a hostile web page from rebinding its own domain
// name onto this port and reading the book through the stockist's browser.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	secure(w)
	if !localHost(r.Host) {
		writeError(w, http.StatusForbidden, errors.New("open the console by IP address or localhost"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

// ShareHandler serves only what a retailer's link needs: the catalog page,
// its assets, and the four calls behind it. No console route exists on it.
func (s *Server) ShareHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secure(w)
		s.share.ServeHTTP(w, r)
	})
}

func localHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || net.ParseIP(host) != nil
}

func (s *Server) routes() {
	files := http.FileServerFS(s.ui)
	for _, m := range []*http.ServeMux{s.mux, s.share} {
		m.Handle("GET /assets/", files)
		m.HandleFunc("GET /c/{token}", s.handleRetailerPage)
		m.HandleFunc("GET /api/c/{token}/catalog", s.handleRetailerCatalog)
		m.HandleFunc("POST /api/c/{token}/quote", s.handleRetailerQuote)
		m.HandleFunc("POST /api/c/{token}/order", s.handleRetailerOrder)
		m.HandleFunc("GET /api/c/{token}/orders", s.handleRetailerOrders)
	}

	s.mux.Handle("GET /{$}", files)
	s.mux.Handle("GET /index.html", files)
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/item", s.handlePutItem)
	s.mux.HandleFunc("DELETE /api/item", s.handleDeleteItem)
	s.mux.HandleFunc("PUT /api/retailer", s.handlePutRetailer)
	s.mux.HandleFunc("DELETE /api/retailer", s.handleDeleteRetailer)
	s.mux.HandleFunc("POST /api/retailer/rotate", s.handleRotate)
	s.mux.HandleFunc("POST /api/parse", s.handleParse)
	s.mux.HandleFunc("POST /api/quote", s.handleQuote)
	s.mux.HandleFunc("POST /api/order", s.handlePlace)
	s.mux.HandleFunc("GET /api/order", s.handleOrder)
	s.mux.HandleFunc("POST /api/order/status", s.handleStatus)
	s.mux.HandleFunc("PUT /api/order/lines", s.handleAmend)
	s.mux.HandleFunc("GET /api/order.csv", s.handleOrderCSV)
	s.mux.HandleFunc("GET /api/catalog.csv", s.handleCatalogCSV)
	s.mux.HandleFunc("POST /api/catalog.csv", s.handleImportCatalog)
}

// ---------- the retailer's side ----------

func (s *Server) retailer(w http.ResponseWriter, r *http.Request) (orderlist.Retailer, bool) {
	var found orderlist.Retailer
	var ok bool
	s.store.Read(func(b *orderlist.Book) { found, ok = b.RetailerByToken(r.PathValue("token")) })
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("this catalog link is not active — ask your stockist for a new one"))
	}
	return found, ok
}

func (s *Server) handleRetailerPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.retailer(w, r); !ok {
		return
	}
	http.ServeFileFS(w, r, s.ui, "c.html")
}

type catalogResponse struct {
	Stockist string            `json:"stockist"`
	Phone    string            `json:"phone"`
	Market   orderlist.Market  `json:"market"`
	Currency string            `json:"currency"`
	Retailer string            `json:"retailer"`
	Discount orderlist.Rate    `json:"discount"`
	InclTax  bool              `json:"inclTax"`
	Supply   orderlist.Supply  `json:"supply"`
	Items    []orderlist.Offer `json:"items"`
	Updated  time.Time         `json:"updated"`
	Bands    map[string]string `json:"bands"`
}

func (s *Server) handleRetailerCatalog(w http.ResponseWriter, r *http.Request) {
	ret, ok := s.retailer(w, r)
	if !ok {
		return
	}
	var out catalogResponse
	s.store.Read(func(b *orderlist.Book) {
		supply, _ := orderlist.SupplyFor(b.Settings, ret)
		out = catalogResponse{Stockist: b.Settings.Name, Phone: b.Settings.Phone, Market: b.Settings.Market,
			Currency: b.Settings.Market.Currency(), Retailer: ret.Name, Discount: ret.Discount,
			InclTax: b.Settings.InclTax, Supply: supply, Items: b.CatalogFor(ret), Updated: s.now(),
			Bands: map[string]string{"in": "In stock", "low": "Low stock", "out": "Out of stock"}}
	})
	writeJSON(w, http.StatusOK, out)
}

type linesRequest struct {
	RetailerID string           `json:"retailerId"`
	Number     string           `json:"number"`
	Lines      []orderlist.Want `json:"lines"`
	Note       string           `json:"note"`
	Source     string           `json:"source"`
}

func (s *Server) handleRetailerQuote(w http.ResponseWriter, r *http.Request) {
	ret, ok := s.retailer(w, r)
	if !ok {
		return
	}
	var in linesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var d orderlist.Draft
	var err error
	s.store.Read(func(b *orderlist.Book) { d, err = b.Quote(ret.ID, in.Lines) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleRetailerOrder(w http.ResponseWriter, r *http.Request) {
	ret, ok := s.retailer(w, r)
	if !ok {
		return
	}
	var in linesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var placed orderlist.Order
	if err := s.store.Write(func(b *orderlist.Book) error {
		var err error
		placed, err = b.Place(ret.ID, in.Lines, in.Note, "link", s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, placed)
}

func (s *Server) handleRetailerOrders(w http.ResponseWriter, r *http.Request) {
	ret, ok := s.retailer(w, r)
	if !ok {
		return
	}
	var out []orderlist.Order
	s.store.Read(func(b *orderlist.Book) { out = b.OrdersFor(ret.ID) })
	if len(out) > 50 {
		out = out[:50]
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- the stockist's console ----------

type stateResponse struct {
	DataFile  string               `json:"dataFile"`
	Settings  orderlist.Settings   `json:"settings"`
	Items     []orderlist.Item     `json:"items"`
	Retailers []orderlist.Retailer `json:"retailers"`
	Orders    []orderSummary       `json:"orders"`
	States    []orderlist.State    `json:"states"`
	Template  string               `json:"template"`
}

type orderSummary struct {
	Number   string           `json:"number"`
	Retailer string           `json:"retailer"`
	Status   orderlist.Status `json:"status"`
	Source   string           `json:"source"`
	Created  time.Time        `json:"created"`
	Lines    int              `json:"lines"`
	Total    orderlist.Money  `json:"total"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), States: orderlist.States(), Template: orderlist.TemplateBody}
	s.store.Read(func(b *orderlist.Book) {
		out.Settings = b.Settings
		out.Items = append([]orderlist.Item{}, b.Items...)
		out.Retailers = append([]orderlist.Retailer{}, b.Retailers...)
		out.Orders = []orderSummary{}
		for i := len(b.Orders) - 1; i >= 0; i-- {
			o := b.Orders[i]
			out.Orders = append(out.Orders, orderSummary{o.Number, o.Retailer.Name, o.Status, o.Source,
				o.Created, o.Totals.Lines, o.Totals.Total})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in orderlist.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *orderlist.Book) error { return b.SetSettings(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutItem(w http.ResponseWriter, r *http.Request) {
	var in orderlist.Item
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved orderlist.Item
	if err := s.store.Write(func(b *orderlist.Book) error {
		var err error
		saved, err = b.PutItem(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	sku := r.URL.Query().Get("sku")
	if err := s.store.Write(func(b *orderlist.Book) error {
		if !b.RemoveItem(sku) {
			return fmt.Errorf("no item %q", sku)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": sku})
}

func (s *Server) handlePutRetailer(w http.ResponseWriter, r *http.Request) {
	var in orderlist.Retailer
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved orderlist.Retailer
	if err := s.store.Write(func(b *orderlist.Book) error {
		var err error
		saved, err = b.PutRetailer(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteRetailer(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(b *orderlist.Book) error {
		if !b.RemoveRetailer(id) {
			return fmt.Errorf("no retailer %q", id)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handleRotate(w http.ResponseWriter, r *http.Request) {
	var saved orderlist.Retailer
	if err := s.store.Write(func(b *orderlist.Book) error {
		var err error
		saved, err = b.RotateToken(r.URL.Query().Get("id"))
		return err
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []orderlist.Parsed
	s.store.Read(func(b *orderlist.Book) { out = orderlist.ParseOrderText(in.Text, b.Items) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleQuote(w http.ResponseWriter, r *http.Request) {
	var in linesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var d orderlist.Draft
	var err error
	s.store.Read(func(b *orderlist.Book) { d, err = b.Quote(in.RetailerID, in.Lines) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handlePlace(w http.ResponseWriter, r *http.Request) {
	var in linesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var placed orderlist.Order
	if err := s.store.Write(func(b *orderlist.Book) error {
		var err error
		placed, err = b.Place(in.RetailerID, in.Lines, in.Note, in.Source, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, placed)
}

type orderDetail struct {
	Order        orderlist.Order        `json:"order"`
	Confirmation orderlist.Confirmation `json:"confirmation"`
	ByRate       []orderlist.RateBucket `json:"byRate"`
	Settings     orderlist.Settings     `json:"settings"`
	PlaceName    string                 `json:"placeOfSupply"`
}

func (s *Server) detail(number string) (orderDetail, bool) {
	var out orderDetail
	var ok bool
	s.store.Read(func(b *orderlist.Book) {
		out.Order, ok = b.Order(number)
		if ok {
			out.Settings = b.Settings
			out.Confirmation = orderlist.Confirm(out.Order, b.Settings)
			out.ByRate = orderlist.ByRate(out.Order.Lines)
			state := out.Order.Retailer.State
			if state == "" {
				state = b.Settings.State
			}
			if n, found := orderlist.StateName(state); found {
				out.PlaceName = state + " " + n
			}
		}
	})
	return out, ok
}

func (s *Server) handleOrder(w http.ResponseWriter, r *http.Request) {
	out, ok := s.detail(r.URL.Query().Get("number"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such order"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number string           `json:"number"`
		Status orderlist.Status `json:"status"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *orderlist.Book) error {
		_, err := b.SetStatus(in.Number, in.Status, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out, _ := s.detail(in.Number)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAmend(w http.ResponseWriter, r *http.Request) {
	var in linesRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *orderlist.Book) error {
		_, err := b.Amend(in.Number, in.Lines, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	out, _ := s.detail(in.Number)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOrderCSV(w http.ResponseWriter, r *http.Request) {
	var o orderlist.Order
	var ok bool
	s.store.Read(func(b *orderlist.Book) { o, ok = b.Order(r.URL.Query().Get("number")) })
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such order"))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": o.Number + ".csv"}))
	_ = orderlist.WriteOrderCSV(w, o) // headers are gone; a failed write can only stop
}

func (s *Server) handleCatalogCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="catalog.csv"`)
	s.store.Read(func(b *orderlist.Book) { _ = orderlist.WriteCatalogCSV(w, b.Items) })
}

type importResponse struct {
	Mode     string   `json:"mode"`
	Read     int      `json:"read"`
	Items    int      `json:"items"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportCatalog(w http.ResponseWriter, r *http.Request) {
	// text/csv is not a type a cross-site form can send without asking first.
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "text/csv" {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("send the catalog as text/csv"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	var market orderlist.Market
	s.store.Read(func(b *orderlist.Book) { market = b.Settings.Market })
	items, warnings, err := orderlist.ReadCatalogCSV(strings.NewReader(string(body)), market)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := importResponse{Mode: r.URL.Query().Get("mode"), Read: len(items), Warnings: warnings}
	if out.Mode == "" {
		out.Mode = "merge"
	}
	switch out.Mode {
	case "replace":
		err = s.store.ReplaceItems(items)
	case "merge":
		err = s.store.Write(func(b *orderlist.Book) error {
			for _, it := range items {
				if _, err := b.PutItem(it); err != nil {
					out.Warnings = append(out.Warnings, err.Error())
				}
			}
			return nil
		})
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not merge or replace", out.Mode))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.store.Read(func(b *orderlist.Book) { out.Items = len(b.Items) })
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

// decodeBody reads one JSON object. It insists on an application/json
// Content-Type, which a page on another site cannot send to this port
// without a CORS preflight that this server never answers.
func decodeBody(r *http.Request, target any) error {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return errors.New("send the request as application/json")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
