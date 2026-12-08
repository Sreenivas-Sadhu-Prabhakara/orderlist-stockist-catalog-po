# OrderList — Stockist Catalog-to-PO

A free, single-binary tool for super-stockists and wholesalers. Each retailer gets a private link to the stockist's **live price and stock catalog**; they tap quantities, and the stockist receives a **structured, priced purchase order** with GST (CGST + SGST or IGST) or VAT columns. Retailers who still send WhatsApp text are handled too: paste the message and each line is read against the catalog.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/orderlist-stockist-catalog-po/>

## What it does

- **Catalog link per retailer** — a 128-bit secret link showing the catalog at that retailer's price (after their trade discount), with stock as *in stock / low / out* or exact units. Rotate a link to retire it.
- **Tap to order** — +/− steppers that respect case-only items and minimum order quantities; every change is priced by the server, and short stock, under-minimum and part-case lines are named before the order can be sent.
- **Priced purchase order** — numbered PO with each line frozen at the price shown: qty, unit price, gross, trade discount, taxable value, rate, CGST/SGST or IGST or VAT, line total; summary by rate; totals. Stock is held when the order is placed and returned on cancel.
- **WhatsApp order reader** — strips the WhatsApp timestamp prefix and list markers, finds quantities (`10 box`, `x 24`, `*5`, `2 dz`, `12 pkts`, bare numbers), multiplies cases by the item's case size, uses pack sizes (`70g`, `1kg`) to tell variants apart, and matches names, SKUs and stockist-taught aliases. Each line is `matched`, `check` or `unmatched`.
- **Order life** — placed → confirmed → dispatched, or cancelled; a placed order can be amended (existing lines keep their price).
- **Confirmation for WhatsApp** — message text, a `wa.me` click-to-chat link, and a suggested BSP template with its variables filled.
- **CSV** — catalog export/import (merge or replace; bad rows reported by line, formula-looking cells neutralised) and per-PO CSV with every tax column.

Worked example (Karnataka stockist and retailer, 2% discount, prices exclusive of tax, illustrative rates):

```
item                 qty   rate    gross   disc  taxable tax%   CGST   SGST    total
Parle-G Biscuit 70g   48   4.50   216.00   4.32   211.68  18   19.05  19.05   249.78
Maggi Noodles 70g     96  13.00  1248.00  24.96  1223.04  12   73.38  73.38  1369.80
Tata Salt 1kg         10  25.00   250.00   5.00   245.00   0    0.00   0.00   245.00
total ₹1,864.58  (taxable 1,679.72 + CGST 92.43 + SGST 92.43)
```

## Who it's for

Super-stockists, C&F agents, wholesalers and distributors serving dozens of retailer accounts in India or the Philippines, and the kiranas, sari-sari stores and counters that order from them.

## The named rules it implements

| Rule | Instrument | How the tool applies it |
| --- | --- | --- |
| Intra-State supply → CGST + SGST/UTGST; inter-State supply → IGST | Integrated Goods and Services Tax Act, 2017, ss. 7–8 | Stockist's state vs retailer's delivery state picks the columns; unknown retailer state is assumed intra-State and flagged on the PO |
| Place of supply of goods = where movement terminates | IGST Act, 2017, s. 10 | Retailer's delivery state (from GSTIN's first two digits unless set) |
| GSTIN structure and check character | GST registration format (15 characters: state code, PAN, entity, `Z`, check) | Shape, state code and mod-36 check character validated; a failing GSTIN is refused |
| GST rate per item | Rates notified under the CGST/IGST Acts — **check current rules** | User-set per item; no rate table shipped |
| VAT on sale of goods by a VAT-registered seller | National Internal Revenue Code (Tax Code), s. 106 | VAT column at the item's rate (12% default suggestion — check current rules); off for non-VAT sellers |
| Business-initiated WhatsApp messages need an approved template | WhatsApp Business Platform policy (Meta) | Suggested template + per-order variables; the tool sends nothing |

Rounding: amounts in paise/centavos (`int64`), never floats. Each tax amount is rounded half up; CGST and SGST are each computed at half the rate on their own. With tax-inclusive prices the taxable value is `net × 100 / (100 + rate)` rounded half up and the tax is the remainder, so the line total equals the price shown.

## Install and run

Go 1.25+, standard library only.

```sh
go build -o orderlist .
./orderlist                                          # console: http://127.0.0.1:8080
./orderlist -addr 127.0.0.1:8137 -data ~/orderlist.json
./orderlist -share-addr 0.0.0.0:8081                 # also serve retailer links on the network

gofmt -l . && go vet ./... && go test ./...
```

The console listens on loopback and only answers to an IP or `localhost` Host header (stops DNS rebinding); JSON writes require `application/json` and CSV import `text/csv` (stops cross-site form posts). `-share-addr` starts a **separate listener with only the retailer catalog routes** — no console route exists on it — so that port can be exposed to retailers on your network or through a tunnel you run.

Data: one JSON file (`-data`, default `./orderlist-stockist-catalog-po-data.json`), owner-only permissions, written atomically. Layout: `main.go`, `server.go`, `store.go`, `internal/orderlist/` (pure logic + tests), `web/` (embedded UI), `docs/` (this explainer on GitHub Pages).

## Scope and accuracy

- **A purchase order, not a tax invoice.** No e-invoice (IRN), e-way bill, GST return or BIR receipt is produced, and nothing talks to any government or WhatsApp system.
- **Tax rates are yours.** No GST or VAT rate table ships; each item carries the rate you set. Rates and exemptions change — check current rules. HSN codes are format-checked (4/6/8 digits), not looked up.
- **Retailer reach is your network setup.** The tool serves links; making them reachable over the internet (port forward, tunnel, small VPS) is up to you. Anyone holding a retailer's link can order on that account — rotate it if it leaks. There is no per-retailer login or rate limiting.
- **Stock is a single number per SKU.** No batches, expiry, godowns or reorder planning. Stock is held at placement, not at confirmation.
- **The WhatsApp reader is heuristic.** It handles common Indian and Filipino order phrasing, but every `check`/`unmatched` line needs a human, and quantities are whole units only. Voice notes and images are not read.
- **Discounts are a single standing trade discount per retailer**; no schemes, slabs, free goods or credit limits. Philippine percentage tax for non-VAT sellers, withholding, TCS/TDS and SC/PWD discounts are out of scope.
- **One stockist per data file**; amendments keep the original order's tax terms even if settings change later.

MIT licensed.
