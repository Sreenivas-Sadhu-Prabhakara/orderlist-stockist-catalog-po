/* OrderList — helpers shared by the console and the retailer catalog page.
 * Every price, tax and total is worked out by the Go package behind /api;
 * these only draw integers it returns. Text goes in with textContent, never
 * innerHTML: item names and retailer names are typed by people. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function api(method, path, body, contentType) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = contentType || "application/json";
      options.body = contentType ? body : JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () { return {}; }).then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* Group an integer amount in minor units for display. Indian grouping for
   * rupees, thousands for pesos. No floating point touches the amount. */
  function money(minor, currency) {
    var neg = minor < 0;
    var v = Math.abs(minor);
    var whole = String(Math.floor(v / 100));
    var frac = String(v % 100);
    if (frac.length < 2) frac = "0" + frac;
    var out;
    if (currency === "₹" && whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) parts.unshift(head);
      out = parts.join(",") + "," + tail;
    } else {
      out = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return (neg ? "-" : "") + (currency || "") + out + "." + frac;
  }

  /* "12.5" → 1250. Returns NaN for anything that is not a plain amount with at
   * most two decimals, so the form can refuse it before the server does. */
  function toMinor(text) {
    var s = String(text || "").replace(/[,\s₹₱]/g, "");
    if (s === "") return 0;
    var m = /^(\d*)(?:\.(\d{0,2}))?$/.exec(s);
    if (!m) return NaN;
    var frac = (m[2] || "") + "00";
    return parseInt(m[1] || "0", 10) * 100 + parseInt(frac.slice(0, 2), 10);
  }

  function rateText(bp) {
    var s = money(bp, "");
    return s.replace(/\.?0+$/, "") || "0";
  }

  window.OL = { el: el, clear: clear, api: api, money: money, toMinor: toMinor, rateText: rateText };
})();
