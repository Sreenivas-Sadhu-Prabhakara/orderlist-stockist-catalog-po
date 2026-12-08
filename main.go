// Command orderlist-stockist-catalog-po turns a super-stockist's price and
// stock list into a catalog link each retailer can order from, and turns
// what they tap — or the WhatsApp message they still send — into a
// structured, priced purchase order with GST or VAT columns.
//
// It is one binary with no dependencies outside the Go standard library. The
// stockist's console listens on the loopback address only. Retailer catalog
// links are served from a second, optional listener (-share-addr) that
// carries nothing but the catalog pages, so exposing it on the shop's network
// or through a tunnel never exposes the console. Everything is kept in one
// local JSON file; the tool itself makes no outbound network connection.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address of the stockist console; keep it on loopback")
	share := flag.String("share-addr", "", "optional address that serves only retailer catalog links, e.g. 0.0.0.0:8081")
	data := flag.String("data", "./orderlist-stockist-catalog-po-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *share, *data); err != nil {
		log.Fatalf("orderlist-stockist-catalog-po: %v", err)
	}
}

func run(addr, share, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	srv := NewServer(store, ui)

	console, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("OrderList — stockist catalog to purchase order")
	out.Printf("  console   http://%s", console.Addr().String())
	out.Printf("  data file %s", store.Path())

	errs := make(chan error, 2)
	go func() { errs <- serve(console, srv) }()
	if share != "" {
		shared, err := net.Listen("tcp", share)
		if err != nil {
			return fmt.Errorf("could not listen on %s: %w", share, err)
		}
		out.Printf("  retailer links on http://%s/c/<link> (catalog pages only)", shared.Addr().String())
		go func() { errs <- serve(shared, srv.ShareHandler()) }()
	} else {
		out.Printf("  retailer links work on this machine only; add -share-addr to serve them to retailers")
	}
	out.Printf("  offline   the tool calls nothing outside; stop with Ctrl-C")
	return <-errs
}

func serve(l net.Listener, h http.Handler) error {
	server := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	if err := server.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
