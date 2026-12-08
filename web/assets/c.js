/* OrderList — the retailer's catalog page. Quantities are tapped here; every
 * price, tax and total comes back from the stockist's server. */
(function () {
  "use strict";
  var el = OL.el, clear = OL.clear, api = OL.api;
  var token = window.location.pathname.split("/").pop();
  var base = "/api/c/" + encodeURIComponent(token);
  var cat = null, qty = {}, timer = null;

  function byId(id) { return document.getElementById(id); }
  function m(v) { return OL.money(v, cat ? cat.currency : ""); }
  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  var bandClass = { "in": "ok", low: "warn", out: "bad" };

  function drawCatalog() {
    var ul = byId("cat"), q = byId("q").value.trim().toLowerCase(), shown = 0, lastCat = null;
    clear(ul);
    cat.items.forEach(function (it) {
      if (q && (it.name + " " + it.sku + " " + it.category).toLowerCase().indexOf(q) < 0) return;
      shown++;
      if (it.category && it.category !== lastCat) { ul.appendChild(el("li", "meta", it.category)); lastCat = it.category; }
      var li = el("li"), info = el("div");
      info.appendChild(el("div", "nm", it.name));
      var price = el("div", "pr", m(it.netPrice) + " / " + it.unit);
      info.appendChild(price);
      var meta = [];
      if (it.netPrice !== it.price) meta.push("list " + m(it.price));
      if (it.mrp) meta.push("MRP " + m(it.mrp));
      if (it.caseQty > 1) meta.push(it.caseOnly ? "whole cases of " + it.caseQty : "case of " + it.caseQty);
      if (it.moq) meta.push("min " + it.moq);
      meta.push(OL.rateText(it.tax) + "% tax");
      info.appendChild(el("div", "meta", meta.join(" · ")));
      var badge = el("span", "chip " + bandClass[it.band], it.stock !== null && it.stock !== undefined ? it.stock + " in stock" : cat.bands[it.band]);
      info.appendChild(badge);
      li.appendChild(info);

      var st = el("div", "stepper"), minus = el("button", "", "−"), plus = el("button", "", "+"), inp = el("input");
      minus.type = plus.type = "button";
      minus.setAttribute("aria-label", "Less " + it.name);
      plus.setAttribute("aria-label", "More " + it.name);
      inp.type = "number"; inp.min = "0"; inp.step = String(it.step); inp.value = qty[it.sku] || "";
      inp.setAttribute("aria-label", "Quantity of " + it.name + " in " + it.unit);
      inp.placeholder = "0";
      var out = it.band === "out";
      plus.disabled = out; if (out && !qty[it.sku]) inp.disabled = true;
      function set(n) {
        n = Math.max(0, n | 0);
        if (n) qty[it.sku] = n; else delete qty[it.sku];
        inp.value = n || "";
        changed();
      }
      minus.addEventListener("click", function () { set((qty[it.sku] || 0) - it.step); });
      plus.addEventListener("click", function () {
        var cur = qty[it.sku] || 0;
        set(cur === 0 && it.moq > it.step ? Math.ceil(it.moq / it.step) * it.step : cur + it.step);
      });
      inp.addEventListener("change", function () { set(parseInt(inp.value, 10) || 0); });
      st.appendChild(minus); st.appendChild(inp); st.appendChild(plus);
      li.appendChild(st);
      ul.appendChild(li);
    });
    byId("cat-empty").hidden = shown > 0;
  }

  function wants() { return Object.keys(qty).map(function (sku) { return { sku: sku, qty: qty[sku] }; }); }

  function changed() {
    clearTimeout(timer);
    byId("done").hidden = true;
    if (!wants().length) { drawQuote(null); return; }
    timer = setTimeout(function () {
      api("POST", base + "/quote", { lines: wants() }).then(drawQuote).catch(function (e) { flash(e.message, "bad"); });
    }, 250);
  }

  function drawQuote(q) {
    var lines = byId("lines"), probs = byId("problems");
    clear(lines); clear(probs);
    byId("review").hidden = !q;
    if (!q) { byId("sum").textContent = "No items yet"; byId("send").disabled = true; return; }
    q.problems.forEach(function (p) { probs.appendChild(el("li", "", p)); });
    q.lines.forEach(function (l) {
      var tr = el("tr");
      tr.appendChild(el("td", "", l.name));
      tr.appendChild(el("td", "num", l.qty + " " + l.unit));
      tr.appendChild(el("td", "num", m(l.total)));
      lines.appendChild(tr);
    });
    var t = q.totals;
    function row(k, v, cls) { var tr = el("tr", cls); tr.appendChild(el("td", "", k)); tr.appendChild(el("td")); tr.appendChild(el("td", "num", m(v))); lines.appendChild(tr); }
    if (t.discount) row("Your trade discount", -t.discount, "sub");
    if (t.tax) row(q.inclTax ? "of which tax" : "Tax", t.tax, "sub");
    row("Total", t.total, "total");
    byId("sum").textContent = t.lines + " items · " + t.units + " units · " + m(t.total);
    byId("send").disabled = q.problems.length > 0 || !q.lines.length;
  }

  byId("send").addEventListener("click", function () {
    var btn = byId("send");
    btn.disabled = true;
    api("POST", base + "/order", { lines: wants(), note: byId("note").value }).then(function (o) {
      qty = {}; byId("note").value = "";
      drawQuote(null);
      var done = byId("done"); clear(done);
      done.appendChild(el("h2", "", "Order " + o.number + " sent"));
      done.appendChild(el("p", "", o.totals.lines + " items, " + o.totals.units + " units, total " + m(o.totals.total) + ". " +
        (cat.stockist || "Your stockist") + " will confirm it."));
      done.hidden = false;
      flash("Order " + o.number + " sent.", "ok");
      return refresh();
    }).catch(function (e) { flash(e.message, "bad"); btn.disabled = false; });
  });

  byId("q").addEventListener("input", drawCatalog);

  function drawMine(orders) {
    var body = byId("mine"); clear(body);
    orders.forEach(function (o) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", o.number));
      tr.appendChild(el("td", "mono", o.created.slice(0, 10)));
      tr.appendChild(el("td", "num", o.totals.lines + " items"));
      tr.appendChild(el("td", "num", m(o.totals.total)));
      var st = el("td"); st.appendChild(el("span", "chip " + ({ placed: "warn", confirmed: "tool", dispatched: "ok", cancelled: "bad" }[o.status] || ""), o.status));
      tr.appendChild(st);
      body.appendChild(tr);
    });
    byId("mine-empty").hidden = orders.length > 0;
  }

  function refresh() {
    return api("GET", base + "/catalog").then(function (c) {
      cat = c;
      byId("stockist").textContent = c.stockist || "Your stockist";
      byId("for-whom").textContent = "Price and stock list for " + c.retailer;
      var terms = "Prices are per unit" + (c.discount ? " after your " + OL.rateText(c.discount) + "% trade discount" : "") +
        (c.inclTax ? ", tax included." : ", before tax.") + " Stock is live; your order holds it until the stockist confirms or cancels.";
      byId("terms").textContent = terms;
      drawCatalog();
      if (wants().length) changed();
      return api("GET", base + "/orders");
    }).then(drawMine).catch(function (e) { flash(e.message, "bad"); });
  }

  refresh();
})();
