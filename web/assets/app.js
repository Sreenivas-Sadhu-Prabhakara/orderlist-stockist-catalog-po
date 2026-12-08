/* OrderList — the stockist's console. Draws what /api returns; prices nothing. */
(function () {
  "use strict";
  var el = OL.el, clear = OL.clear, api = OL.api;
  var state = null;      // last /api/state
  var current = null;    // order detail on screen
  var draft = [];        // lines of the order being entered: {raw, status, note, sku, qty}
  var draftSource = "manual";

  function byId(id) { return document.getElementById(id); }
  function cur() { return state && state.settings.market === "PH" ? "₱" : "₹"; }
  function m(v) { return OL.money(v, cur()); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err.message || String(err), "bad"); }

  /* ---------- tabs ---------- */
  var tabs = document.querySelectorAll("[data-tab]");
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { flash(""); show(b.getAttribute("data-tab")); }); });

  /* ---------- load ---------- */
  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("cur-word").textContent = s.settings.market === "PH" ? "pesos" : "rupees";
      drawOrders(); drawItems(); drawRetailers(); drawSettings(); drawRetailerPicker(); drawDraft();
    }).catch(fail);
  }

  function chip(status) {
    var cls = { placed: "warn", confirmed: "tool", dispatched: "ok", cancelled: "bad" }[status] || "";
    return el("span", "chip " + cls, status);
  }

  function button(label, cls, fn) {
    var b = el("button", cls || "mini", label);
    b.type = "button";
    b.addEventListener("click", fn);
    return b;
  }

  function cell(text, cls) { return el("td", cls, text); }

  /* ---------- orders ---------- */
  function drawOrders() {
    var body = byId("orders-body"), counts = { placed: 0, confirmed: 0, dispatched: 0, cancelled: 0 };
    clear(body);
    state.orders.forEach(function (o) {
      counts[o.status]++;
      var tr = el("tr");
      tr.appendChild(cell(o.number, "mono"));
      tr.appendChild(cell(o.created.slice(0, 10), "mono"));
      tr.appendChild(cell(o.retailer));
      tr.appendChild(cell(o.source));
      tr.appendChild(cell(o.lines, "num"));
      tr.appendChild(cell(m(o.total), "num"));
      var st = el("td"); st.appendChild(chip(o.status)); tr.appendChild(st);
      var a = el("td", "acts"); a.appendChild(button("Open", "mini", function () { openOrder(o.number); })); tr.appendChild(a);
      body.appendChild(tr);
    });
    byId("orders-empty").hidden = state.orders.length > 0;
    var box = byId("order-counts"); clear(box);
    Object.keys(counts).forEach(function (k) {
      var c = el("div", "c"); c.appendChild(el("div", "n", counts[k])); c.appendChild(el("div", "l", k)); box.appendChild(c);
    });
  }

  function openOrder(number) {
    return api("GET", "/api/order?number=" + encodeURIComponent(number)).then(drawOrder).catch(fail);
  }

  var supplyText = {
    intra: "Intra-state supply — CGST + SGST",
    inter: "Inter-state supply — IGST",
    vat: "VAT-registered seller — VAT",
    none: "Non-VAT seller — no output tax"
  };

  function drawOrder(d) {
    current = d;
    var o = d.order, s = d.settings, po = byId("po");
    clear(po);
    byId("po-wrap").hidden = false;
    byId("panel-orders").classList.add("printing");

    var head = el("div", "head");
    var left = el("div");
    left.appendChild(el("h2", "", "Purchase order " + o.number));
    left.appendChild(el("p", "mono", o.created.slice(0, 10) + " · via " + o.source));
    head.appendChild(left);
    var right = el("div"); right.appendChild(chip(o.status)); head.appendChild(right);
    po.appendChild(head);

    var parties = el("div", "parties");
    function party(title, lines) {
      var p = el("div"); p.appendChild(el("div", "k", title));
      lines.forEach(function (l) { if (l) p.appendChild(el("p", "", l)); });
      parties.appendChild(p);
    }
    party("Supplier", [s.name || "(set your business name in Settings)", s.address, s.taxId ? (s.market === "IN" ? "GSTIN " : "TIN ") + s.taxId : "", s.phone]);
    party("Retailer (buyer)", [o.retailer.name, o.retailer.address, o.retailer.taxId ? (s.market === "IN" ? "GSTIN " : "TIN ") + o.retailer.taxId : "", o.retailer.phone,
      s.market === "IN" && d.placeOfSupply ? "Place of supply: " + d.placeOfSupply + (o.assumedPlaceOfSupply ? " (assumed — retailer's state not recorded)" : "") : ""]);
    po.appendChild(parties);
    po.appendChild(el("p", "mono", supplyText[o.supply] + (o.inclTax ? " · prices include tax" : " · prices exclude tax") +
      (o.discount ? " · trade discount " + OL.rateText(o.discount) + "%" : "")));

    var cols = [["#", ""], ["Item", ""], [s.market === "IN" ? "HSN" : "Code", ""], ["Qty", "num"], ["Rate", "num"], ["Gross", "num"], ["Disc", "num"], ["Taxable", "num"], ["Tax %", "num"]];
    if (o.supply === "intra") cols.push(["CGST", "num"], ["SGST", "num"]);
    if (o.supply === "inter") cols.push(["IGST", "num"]);
    if (o.supply === "vat") cols.push(["VAT", "num"]);
    cols.push(["Total", "num"]);
    var wrap = el("div", "tablewrap"), t = el("table", "breakdown grid"), thead = el("thead"), hr = el("tr");
    cols.forEach(function (c) { hr.appendChild(el("th", c[1], c[0])); });
    thead.appendChild(hr); t.appendChild(thead);
    var tb = el("tbody");
    o.lines.forEach(function (l, i) {
      var tr = el("tr");
      tr.appendChild(cell(i + 1));
      var nm = el("td", "", l.name); nm.appendChild(el("span", "sub2", l.sku)); tr.appendChild(nm);
      tr.appendChild(cell(l.hsn, "mono"));
      tr.appendChild(cell(l.qty + " " + l.unit, "num"));
      [l.unitPrice, l.gross, l.discount, l.taxable].forEach(function (v) { tr.appendChild(cell(m(v), "num")); });
      tr.appendChild(cell(OL.rateText(l.taxRate), "num"));
      if (o.supply === "intra") { tr.appendChild(cell(m(l.cgst), "num")); tr.appendChild(cell(m(l.sgst), "num")); }
      if (o.supply === "inter") tr.appendChild(cell(m(l.igst), "num"));
      if (o.supply === "vat") tr.appendChild(cell(m(l.vat), "num"));
      tr.appendChild(cell(m(l.total), "num"));
      tb.appendChild(tr);
    });
    t.appendChild(tb); wrap.appendChild(t); po.appendChild(wrap);

    if (o.supply !== "none") {
      po.appendChild(el("h3", "sub", "Tax by rate"));
      var rt = el("table", "breakdown"), rb = el("tbody"), rh = el("tr");
      ["Rate", "Taxable value", "Tax"].forEach(function (h, i) { rh.appendChild(el("th", i ? "num" : "", h)); });
      rb.appendChild(rh);
      d.byRate.forEach(function (b) {
        var tr = el("tr");
        tr.appendChild(cell(OL.rateText(b.rate) + "%")); tr.appendChild(cell(m(b.taxable), "num")); tr.appendChild(cell(m(b.tax), "num"));
        rb.appendChild(tr);
      });
      rt.appendChild(rb); po.appendChild(rt);
    }

    var tot = o.totals, tt = el("table", "breakdown totals"), tbb = el("tbody");
    function row(k, v, cls) { var tr = el("tr", cls); tr.appendChild(cell(k)); tr.appendChild(cell(m(v), "num")); tbb.appendChild(tr); }
    row(tot.lines + " lines, " + tot.units + " units — gross", tot.gross, "sub");
    if (tot.discount) row("Trade discount", -tot.discount, "sub");
    if (o.supply !== "none") row("Taxable value", tot.taxable, "sub");
    if (o.supply === "intra") { row("CGST", tot.cgst, "sub"); row("SGST", tot.sgst, "sub"); }
    if (o.supply === "inter") row("IGST", tot.igst, "sub");
    if (o.supply === "vat") row("VAT", tot.vat, "sub");
    row("Total", tot.total, "total");
    tt.appendChild(tbb); po.appendChild(tt);
    if (o.note) po.appendChild(el("p", "", "Note: " + o.note));
    var hist = el("p", "mono");
    hist.textContent = o.history.map(function (h) { return h.at.slice(0, 16).replace("T", " ") + " " + h.what; }).join(" · ");
    po.appendChild(hist);
    po.appendChild(el("p", "empty", "Purchase order — not a tax invoice."));

    var acts = byId("po-actions"); clear(acts);
    function move(to, label, cls) {
      acts.appendChild(button(label, cls, function () {
        api("POST", "/api/order/status", { number: o.number, status: to }).then(function (nd) {
          flash(o.number + " is " + to + ".", "ok"); drawOrder(nd); return load();
        }).catch(fail);
      }));
    }
    if (o.status === "placed") { move("confirmed", "Confirm order", "btn primary"); acts.appendChild(button("Amend quantities", "btn ghost", startAmend)); }
    if (o.status === "confirmed") move("dispatched", "Mark dispatched", "btn primary");
    if (o.status === "placed" || o.status === "confirmed") move("cancelled", "Cancel order", "btn ghost");
    acts.appendChild(button("Print / PDF", "btn ghost", function () { window.print(); }));
    var csv = el("a", "btn ghost", "Download CSV"); csv.href = "/api/order.csv?number=" + encodeURIComponent(o.number); csv.setAttribute("download", ""); acts.appendChild(csv);
    acts.appendChild(button("Close", "btn ghost", function () { byId("po-wrap").hidden = true; current = null; }));

    byId("po-amend").hidden = true;
    byId("wa-text").value = d.confirmation.text;
    var link = byId("wa-link");
    link.hidden = !d.confirmation.link;
    if (d.confirmation.link) link.href = d.confirmation.link;
    byId("wa-template").textContent = d.confirmation.template;
    var ol = byId("wa-params"); clear(ol);
    d.confirmation.templateParams.forEach(function (p) { ol.appendChild(el("li", "mono", p)); });
    byId("po-wrap").scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function startAmend() {
    var body = byId("amend-body"); clear(body);
    current.order.lines.forEach(function (l) {
      var tr = el("tr");
      tr.appendChild(cell(l.name));
      var td = el("td", "num"), inp = el("input", "qty");
      inp.type = "number"; inp.min = "0"; inp.step = "1"; inp.value = l.qty; inp.setAttribute("data-sku", l.sku);
      inp.setAttribute("aria-label", "Quantity of " + l.name);
      td.appendChild(inp); tr.appendChild(td); tr.appendChild(cell(l.unit));
      body.appendChild(tr);
    });
    byId("po-amend").hidden = false;
  }
  byId("amend-cancel").addEventListener("click", function () { byId("po-amend").hidden = true; });
  byId("amend-save").addEventListener("click", function () {
    var lines = [];
    byId("amend-body").querySelectorAll("input").forEach(function (i) {
      var q = parseInt(i.value, 10);
      if (q > 0) lines.push({ sku: i.getAttribute("data-sku"), qty: q });
    });
    api("PUT", "/api/order/lines", { number: current.order.number, lines: lines }).then(function (nd) {
      flash(nd.order.number + " amended.", "ok"); drawOrder(nd); return load();
    }).catch(fail);
  });
  byId("wa-copy").addEventListener("click", function () {
    var t = byId("wa-text");
    (navigator.clipboard ? navigator.clipboard.writeText(t.value) : Promise.reject(new Error("no clipboard")))
      .then(function () { flash("Message copied.", "ok"); })
      .catch(function () { t.select(); flash("Select-all done — press Ctrl+C / Cmd+C to copy."); });
  });

  /* ---------- new order ---------- */
  function drawRetailerPicker() {
    var sel = byId("new-retailer"), keep = sel.value; clear(sel);
    state.retailers.filter(function (r) { return r.active; }).forEach(function (r) {
      var o = el("option", "", r.name + " (" + r.id + ")"); o.value = r.id; sel.appendChild(o);
    });
    if (keep) sel.value = keep;
  }

  function itemSelect(selected) {
    var sel = el("select"), none = el("option", "", "— choose —"); none.value = ""; sel.appendChild(none);
    state.items.filter(function (it) { return it.active; }).forEach(function (it) {
      var o = el("option", "", it.name + " · " + it.sku); o.value = it.sku; sel.appendChild(o);
    });
    sel.value = selected || "";
    return sel;
  }

  function drawDraft() {
    if (!state) return;
    var body = byId("draft-body"); clear(body);
    draft.forEach(function (d, i) {
      if (d.status === "skipped") return;
      var tr = el("tr");
      var raw = el("td", "", d.raw || "(by hand)"); tr.appendChild(raw);
      var st = el("td"); var c = el("span", "chip " + ({ matched: "ok", check: "warn", unmatched: "bad" }[d.status] || ""), d.status || "manual");
      st.appendChild(c); if (d.note) st.appendChild(el("span", "sub2", d.note)); tr.appendChild(st);
      var td = el("td"), sel = itemSelect(d.sku); sel.setAttribute("aria-label", "Item for line " + (i + 1));
      sel.addEventListener("change", function () { d.sku = sel.value; if (d.status !== "matched") d.status = "check"; });
      td.appendChild(sel); tr.appendChild(td);
      var tq = el("td", "num"), q = el("input", "qty"); q.type = "number"; q.min = "0"; q.step = "1"; q.value = d.qty || "";
      q.setAttribute("aria-label", "Quantity for line " + (i + 1));
      q.addEventListener("input", function () { d.qty = parseInt(q.value, 10) || 0; });
      tq.appendChild(q); tr.appendChild(tq);
      var ta = el("td", "acts"); ta.appendChild(button("Remove", "mini danger", function () { draft.splice(i, 1); drawDraft(); })); tr.appendChild(ta);
      body.appendChild(tr);
    });
    byId("draft-empty").hidden = draft.some(function (d) { return d.status !== "skipped"; });
  }

  byId("parse-btn").addEventListener("click", function () {
    var text = byId("wa-in").value;
    if (!text.trim()) { flash("Paste the message first.", "bad"); return; }
    api("POST", "/api/parse", { text: text }).then(function (lines) {
      draft = lines.map(function (p) { return { raw: p.raw, status: p.status, note: p.note, sku: p.sku, qty: p.qty }; });
      draftSource = "whatsapp";
      drawDraft();
      var n = lines.filter(function (p) { return p.status === "matched"; }).length;
      var c = lines.filter(function (p) { return p.status === "check" || p.status === "unmatched"; }).length;
      flash(n + " line(s) matched" + (c ? ", " + c + " to check" : "") + ".", c ? "" : "ok");
    }).catch(fail);
  });
  byId("add-line").addEventListener("click", function () { draft.push({ raw: "", status: "", sku: "", qty: 0 }); drawDraft(); });

  function wants() {
    return draft.filter(function (d) { return d.status !== "skipped" && d.sku && d.qty > 0; })
      .map(function (d) { return { sku: d.sku, qty: d.qty }; });
  }

  function drawQuote(q) {
    var ul = byId("quote-problems"); clear(ul);
    q.problems.forEach(function (p) { ul.appendChild(el("li", "", p)); });
    var out = byId("quote-out"); clear(out);
    if (!q.lines.length) return;
    var t = el("table", "breakdown"), b = el("tbody");
    q.lines.forEach(function (l) {
      var tr = el("tr"); tr.appendChild(cell(l.name)); tr.appendChild(cell(l.qty + " " + l.unit, "num")); tr.appendChild(cell(m(l.total), "num")); b.appendChild(tr);
    });
    var tr = el("tr", "total"); tr.appendChild(cell("Total incl. tax")); tr.appendChild(cell(q.totals.units, "num")); tr.appendChild(cell(m(q.totals.total), "num")); b.appendChild(tr);
    t.appendChild(b); out.appendChild(t);
  }

  byId("quote-btn").addEventListener("click", function () {
    api("POST", "/api/quote", { retailerId: byId("new-retailer").value, lines: wants() }).then(drawQuote).catch(fail);
  });
  byId("place-btn").addEventListener("click", function () {
    var unresolved = draft.filter(function (d) { return d.status !== "skipped" && (!d.sku || !(d.qty > 0)); }).length;
    if (unresolved && !window.confirm(unresolved + " line(s) have no item or quantity and will be left out. Place the order anyway?")) return;
    api("POST", "/api/order", { retailerId: byId("new-retailer").value, lines: wants(), note: byId("new-note").value, source: draftSource })
      .then(function (o) {
        draft = []; draftSource = "manual"; byId("wa-in").value = ""; byId("new-note").value = "";
        clear(byId("quote-problems")); clear(byId("quote-out"));
        flash(o.number + " placed for " + o.retailer.name + ".", "ok");
        return load().then(function () { show("orders"); return openOrder(o.number); });
      }).catch(fail);
  });

  /* ---------- catalog ---------- */
  function drawItems() {
    var body = byId("items-body"); clear(body);
    state.items.forEach(function (it) {
      var tr = el("tr");
      tr.appendChild(cell(it.sku, "mono"));
      var nm = el("td", "", it.name); if (it.category) nm.appendChild(el("span", "sub2", it.category)); tr.appendChild(nm);
      tr.appendChild(cell(it.unit));
      tr.appendChild(cell(m(it.price), "num"));
      tr.appendChild(cell(OL.rateText(it.tax), "num"));
      tr.appendChild(cell(it.caseQty ? it.caseQty + (it.caseOnly ? " only" : "") : "—", "num"));
      tr.appendChild(cell(it.moq || "—", "num"));
      tr.appendChild(cell(it.stock, "num"));
      var lv = el("td"); lv.appendChild(el("span", "chip " + (it.active ? "ok" : ""), it.active ? "live" : "hidden")); tr.appendChild(lv);
      var a = el("td", "acts");
      a.appendChild(button("Edit", "mini", function () { fillItem(it); }));
      a.appendChild(button("Delete", "mini danger", function () {
        if (!window.confirm("Delete " + it.name + " from the catalog? Orders keep their own copy.")) return;
        api("DELETE", "/api/item?sku=" + encodeURIComponent(it.sku)).then(function () { flash(it.name + " deleted.", "ok"); return load(); }).catch(fail);
      }));
      tr.appendChild(a);
      body.appendChild(tr);
    });
    byId("items-empty").hidden = state.items.length > 0;
  }

  function fillItem(it) {
    byId("item-form-title").textContent = it ? "Edit " + it.sku : "Add an item";
    byId("i-sku").value = it ? it.sku : "";
    byId("i-sku").readOnly = !!it;
    byId("i-name").value = it ? it.name : "";
    byId("i-cat").value = it ? it.category : "";
    byId("i-hsn").value = it ? it.hsn : "";
    byId("i-unit").value = it ? it.unit : "";
    byId("i-price").value = it ? OL.money(it.price, "").replace(/,/g, "") : "";
    byId("i-mrp").value = it && it.mrp ? OL.money(it.mrp, "").replace(/,/g, "") : "";
    byId("i-tax").value = OL.rateText(it ? it.tax : state.settings.defaultTax);
    byId("i-case").value = it ? it.caseQty : "";
    byId("i-moq").value = it ? it.moq : "";
    byId("i-stock").value = it ? it.stock : "";
    byId("i-alias").value = it ? it.aliases.join("; ") : "";
    byId("i-caseonly").checked = it ? it.caseOnly : false;
    byId("i-active").checked = it ? it.active : true;
    if (it) byId("item-form").scrollIntoView({ behavior: "smooth" });
  }
  byId("item-reset").addEventListener("click", function () { fillItem(null); });

  function int(id) { return parseInt(byId(id).value, 10) || 0; }

  byId("item-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var price = OL.toMinor(byId("i-price").value), mrp = OL.toMinor(byId("i-mrp").value), tax = OL.toMinor(byId("i-tax").value);
    if (isNaN(price) || isNaN(mrp) || isNaN(tax)) { flash("Prices and the tax rate must be plain numbers with at most two decimals.", "bad"); return; }
    var item = {
      sku: byId("i-sku").value, name: byId("i-name").value, category: byId("i-cat").value, hsn: byId("i-hsn").value,
      unit: byId("i-unit").value, price: price, mrp: mrp, tax: tax, caseQty: int("i-case"), caseOnly: byId("i-caseonly").checked,
      moq: int("i-moq"), stock: int("i-stock"), active: byId("i-active").checked,
      aliases: byId("i-alias").value.split(";").map(function (s) { return s.trim(); }).filter(Boolean)
    };
    api("PUT", "/api/item", item).then(function (saved) { flash(saved.name + " saved.", "ok"); fillItem(null); return load(); }).catch(fail);
  });

  byId("csv-file").addEventListener("change", function () {
    var f = this.files[0]; if (!f) return;
    var input = this;
    f.text().then(function (text) {
      return api("POST", "/api/catalog.csv?mode=" + byId("csv-mode").value, text, "text/csv");
    }).then(function (r) {
      flash("Imported " + r.read + " item(s) (" + r.mode + "); catalog now has " + r.items + "." +
        (r.warnings.length ? " Skipped: " + r.warnings.join(" · ") : ""), r.warnings.length ? "" : "ok");
      input.value = ""; return load();
    }).catch(function (e) { input.value = ""; fail(e); });
  });

  /* ---------- retailers ---------- */
  function linkFor(r) { return window.location.origin + "/c/" + r.token; }

  function drawRetailers() {
    var body = byId("ret-body"); clear(body);
    state.retailers.forEach(function (r) {
      var tr = el("tr");
      tr.appendChild(cell(r.id, "mono"));
      var nm = el("td", "", r.name); if (!r.active) nm.appendChild(el("span", "sub2", "inactive")); if (r.contact) nm.appendChild(el("span", "sub2", r.contact)); tr.appendChild(nm);
      tr.appendChild(cell(r.phone, "mono"));
      tr.appendChild(cell(r.taxId, "mono"));
      tr.appendChild(cell(r.state, "mono"));
      tr.appendChild(cell(OL.rateText(r.discount), "num"));
      var lk = el("td"), a = el("a", "mini", "Open"); a.href = linkFor(r); a.target = "_blank"; a.rel = "noopener noreferrer"; lk.appendChild(a);
      lk.appendChild(button("Copy", "mini", function () {
        (navigator.clipboard ? navigator.clipboard.writeText(linkFor(r)) : Promise.reject()).then(function () { flash("Link copied for " + r.name + ".", "ok"); })
          .catch(function () { flash(linkFor(r)); });
      }));
      tr.appendChild(lk);
      var ac = el("td", "acts");
      ac.appendChild(button("Edit", "mini", function () { fillRetailer(r); }));
      ac.appendChild(button("New link", "mini", function () {
        if (!window.confirm("Give " + r.name + " a new link? The old one stops working at once.")) return;
        api("POST", "/api/retailer/rotate?id=" + encodeURIComponent(r.id)).then(function () { flash("New link made for " + r.name + ".", "ok"); return load(); }).catch(fail);
      }));
      ac.appendChild(button("Delete", "mini danger", function () {
        if (!window.confirm("Delete " + r.name + "? Their past orders stay.")) return;
        api("DELETE", "/api/retailer?id=" + encodeURIComponent(r.id)).then(function () { flash(r.name + " deleted.", "ok"); return load(); }).catch(fail);
      }));
      tr.appendChild(ac);
      body.appendChild(tr);
    });
    byId("ret-empty").hidden = state.retailers.length > 0;
  }

  function stateOptions(sel, blank) {
    clear(sel);
    var o = el("option", "", blank); o.value = ""; sel.appendChild(o);
    state.states.forEach(function (s) { var op = el("option", "", s.code + " " + s.name); op.value = s.code; sel.appendChild(op); });
  }

  function fillRetailer(r) {
    byId("ret-form-title").textContent = r ? "Edit " + r.name : "Add a retailer";
    byId("r-id").value = r ? r.id : "";
    byId("r-name").value = r ? r.name : "";
    byId("r-contact").value = r ? r.contact : "";
    byId("r-phone").value = r ? r.phone : "";
    byId("r-tax").value = r ? r.taxId : "";
    byId("r-state").value = r ? r.state : "";
    byId("r-disc").value = r ? OL.rateText(r.discount) : "";
    byId("r-addr").value = r ? r.address : "";
    byId("r-active").checked = r ? r.active : true;
    if (r) byId("ret-form").scrollIntoView({ behavior: "smooth" });
  }
  byId("ret-reset").addEventListener("click", function () { fillRetailer(null); });

  byId("ret-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var disc = OL.toMinor(byId("r-disc").value);
    if (isNaN(disc)) { flash("The discount must be a plain number.", "bad"); return; }
    var r = { id: byId("r-id").value, name: byId("r-name").value, contact: byId("r-contact").value, phone: byId("r-phone").value,
      taxId: byId("r-tax").value, state: byId("r-state").value, address: byId("r-addr").value, discount: disc,
      token: "", active: byId("r-active").checked };
    api("PUT", "/api/retailer", r).then(function (saved) { flash(saved.name + " saved.", "ok"); fillRetailer(null); return load(); }).catch(fail);
  });

  /* ---------- settings ---------- */
  function drawSettings() {
    var s = state.settings;
    stateOptions(byId("s-state"), "— not set —");
    stateOptions(byId("r-state"), "— from GSTIN / not set —");
    byId("s-market").value = s.market; byId("s-name").value = s.name; byId("s-phone").value = s.phone;
    byId("s-tax").value = s.taxId; byId("s-state").value = s.state; byId("s-deftax").value = OL.rateText(s.defaultTax);
    byId("s-addr").value = s.address; byId("s-prefix").value = s.poPrefix; byId("s-next").value = s.nextPo;
    byId("s-view").value = s.stockView; byId("s-low").value = s.lowStockAt;
    byId("s-incl").checked = s.inclTax; byId("s-vat").checked = s.vat;
  }

  byId("set-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var def = OL.toMinor(byId("s-deftax").value);
    if (isNaN(def)) { flash("The default tax rate must be a plain number.", "bad"); return; }
    var s = { market: byId("s-market").value, name: byId("s-name").value, address: byId("s-addr").value, phone: byId("s-phone").value,
      taxId: byId("s-tax").value, state: byId("s-state").value, vat: byId("s-vat").checked, inclTax: byId("s-incl").checked,
      poPrefix: byId("s-prefix").value, nextPo: int("s-next"), stockView: byId("s-view").value, lowStockAt: int("s-low"), defaultTax: def };
    api("PUT", "/api/settings", s).then(function () { flash("Settings saved.", "ok"); return load(); }).catch(fail);
  });

  load().then(function () { if (state) fillItem(null); });
})();
