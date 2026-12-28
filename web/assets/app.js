/* E-way bill generator and validity tracker: the interface. All rules live in
   the Go binary; this file only sends what was typed and shows what comes back. */
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };
  var S = null; // last /api/state
  var lastPrep = null;

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function isZero(t) { return !t || String(t).indexOf("0001-01-01") === 0; }
  var fmtIST = new Intl.DateTimeFormat("en-IN", { timeZone: "Asia/Kolkata", day: "2-digit", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
  function when(t) { return isZero(t) ? "" : fmtIST.format(new Date(t)) + " IST"; }
  function rupees(p) {
    var neg = p < 0; if (neg) p = -p;
    var r = Math.floor(p / 100), ps = p % 100, d = String(r), out = d;
    if (d.length > 3) {
      out = d.slice(-3); var rest = d.slice(0, -3);
      while (rest.length > 2) { out = rest.slice(-2) + "," + out; rest = rest.slice(0, -2); }
      out = rest + "," + out;
    }
    return (neg ? "-" : "") + "Rs " + out + "." + (ps < 10 ? "0" : "") + ps;
  }
  // "YYYY-MM-DDTHH:MM" for the moment of the click, in India time.
  function nowIST() {
    var p = {}; new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Kolkata", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false })
      .formatToParts(new Date()).forEach(function (x) { p[x.type] = x.value; });
    return p.year + "-" + p.month + "-" + p.day + "T" + (p.hour === "24" ? "00" : p.hour) + ":" + p.minute;
  }

  function flash(msg, level) {
    var f = $("flash"); f.textContent = msg; f.dataset.level = level || "ok"; f.hidden = false;
    f.scrollIntoView({ block: "nearest" });
  }
  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (r) {
      return r.json().catch(function () { return { error: "the tool answered " + r.status }; }).then(function (j) {
        if (!r.ok) throw new Error(j.error || ("the tool answered " + r.status));
        return j;
      });
    });
  }

  // ---------- tabs ----------
  var tabs = document.querySelectorAll("[data-tab]");
  function show(name) {
    tabs.forEach(function (b) { b.setAttribute("aria-pressed", String(b.dataset.tab === name)); });
    ["board", "prepare", "record", "settings"].forEach(function (n) { $("panel-" + n).hidden = n !== name; });
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.dataset.tab); }); });

  // ---------- state ----------
  // boardOnly is the minute refresh: it must not wipe a half-typed Settings row.
  function load(boardOnly) {
    return api("GET", "/api/state").then(function (s) {
      S = s;
      $("data-file").textContent = s.dataFile;
      $("draft-banner").hidden = !isZero(s.confirmedAt);
      renderBoard(); renderBillSelect();
      if (!boardOnly) renderSettings();
    }).catch(function (e) { flash("Could not load the bill book: " + e.message, "bad"); });
  }

  // ---------- board ----------
  var CHIP = { grace: "red", expired: "red", lapsed: "red", window: "amber", final: "amber", remind: "amber", parta: "amber",
    running: "green", delivered: "grey", cancelled: "grey", void: "grey" };
  var LABEL = { grace: "Expired, extendable", expired: "Expired", lapsed: "Part A lapsed", window: "Window open", final: "Last days",
    remind: "Window soon", parta: "Part A only", running: "Running", delivered: "Delivered", cancelled: "Cancelled", void: "Void" };
  function kv(k, v) { return v ? "<div><dt>" + esc(k) + "</dt><dd>" + v + "</dd></div>" : ""; }

  function renderBoard() {
    var b = S.board, now = new Date(S.now);
    $("asof").textContent = "As of " + when(S.now) + ". Worked out again every minute while this page is open.";
    var act = 0, run = 0, closed = 0;
    b.forEach(function (s) {
      if (s.rank <= 3) act++; else if (s.state === "running") run++; else closed++;
    });
    $("counts").innerHTML =
      '<div class="c ' + (act ? "red" : "grey") + '"><div class="n">' + act + '</div><div class="l">Need action</div></div>' +
      '<div class="c green"><div class="n">' + run + '</div><div class="l">Running</div></div>' +
      '<div class="c grey"><div class="n">' + closed + '</div><div class="l">Closed or void</div></div>';
    if (!b.length) {
      $("board").innerHTML = '<p class="note">No bills recorded yet. An empty board does not mean no bill is running: record each bill the portal generates under <strong>Record bill or event</strong>.</p>';
      return;
    }
    $("board").innerHTML = b.map(function (s) {
      var bill = s.bill, live = ["running", "remind", "window", "grace", "final", "parta"].indexOf(s.state) >= 0;
      var cancelOpen = live && new Date(s.cancelBy) > now;
      var dl = kv("Route", esc(bill.fromPlace || "?") + " to " + esc(bill.toPlace || "?") + ", " + bill.distanceKm + " km by " + esc(bill.mode) + (bill.odc ? " (20 km a day)" : ""))
        + kv("Document", esc(bill.docNo) + (bill.docDate ? " of " + esc(bill.docDate) : ""))
        + kv("Generated", when(bill.generatedAt))
        + kv("Vehicle", esc(s.vehicle || "none yet"));
      if (!isZero(s.started)) {
        dl += kv("Valid until", "<strong>" + when(s.upto) + "</strong> <span class=\"src\">" + esc(s.uptoSource) + "</span>")
          + kv("Days for the distance", s.days + " (counted to midnight)")
          + (s.canExtend ? kv("Extension window", when(s.opens) + " to " + when(s.closes)) : kv("Extension", "not possible: " + S.params.maxLifeDays + "-day limit"))
          + kv("Extensions so far", String(s.extensions))
          + (isZero(s.cap) ? "" : kv("Life limit", when(s.cap)));
      }
      if (cancelOpen) dl += kv("Can be cancelled until", when(s.cancelBy));
      var probs = s.problems.length ? '<ul class="problems">' + s.problems.map(function (p) { return "<li>" + esc(p) + "</li>"; }).join("") + "</ul>" : "";
      var hist = s.entries.length ? '<details class="hist"><summary>History (' + s.entries.length + ")</summary><ul>" + s.entries.map(function (e) {
        var t = e.kind === "void" ? "Voided " + esc(e.voids) + ": " + esc(e.reason) : esc(e.kind) + " at " + when(e.at) + (isZero(e.newUpto) ? "" : ", valid upto " + when(e.newUpto)) + (e.vehicleNo ? ", vehicle " + esc(e.vehicleNo) : "") + (e.reason ? ", " + esc(e.reason) : "");
        return '<li class="' + (e.voided ? "voided" : "") + '">' + esc(e.id) + ": " + t + " <span class=\"src\">typed " + when(e.recordedAt) + "</span>" + (e.voided ? " <strong>(voided)</strong>" : "") + "</li>";
      }).join("") + "</ul></details>" : "";
      var acts = "";
      if (live) {
        if (s.state !== "parta" && s.canExtend) acts += btn(bill.id, "extend", "Record extension");
        acts += btn(bill.id, "partb", s.state === "parta" ? "Record Part B" : "Vehicle change");
        acts += btn(bill.id, "delivered", "Delivered");
        if (cancelOpen) acts += btn(bill.id, "cancelled", "Cancelled");
      } else if (s.state === "grace" || s.state === "expired" || s.state === "lapsed") {
        if (s.state === "grace") acts += btn(bill.id, "extend", "Record extension");
        acts += btn(bill.id, "delivered", "Delivered");
      }
      if (s.state !== "void") acts += btn(bill.id, "void", "Void");
      return '<article class="bill st-' + esc(s.state) + '"><header><span class="ewb">' + esc(bill.ewbNo) + '</span> <span class="chip ' + CHIP[s.state] + '">' + LABEL[s.state] + "</span></header>"
        + '<p class="headline">' + esc(s.headline) + "</p>" + probs + "<dl>" + dl + "</dl>" + hist
        + '<div class="acts noprint">' + acts + "</div></article>";
    }).join("");
  }
  function btn(id, kind, label) { return '<button type="button" data-bill="' + esc(id) + '" data-kind="' + kind + '">' + esc(label) + "</button>"; }
  $("board").addEventListener("click", function (ev) {
    var t = ev.target.closest("button[data-kind]"); if (!t) return;
    show("record");
    $("e-bill").value = t.dataset.bill; $("e-kind").value = t.dataset.kind;
    onEventKind(); renderVoids();
    $("event-h").scrollIntoView({ block: "start" });
  });
  $("print").addEventListener("click", function () { window.print(); });

  // ---------- prepare ----------
  function stateOptions(sel, withBlank) {
    sel.innerHTML = (withBlank ? '<option value="0">(from the GSTIN)</option>' : "") + S.states.map(function (s) {
      return '<option value="' + s.code + '">' + String(s.code).padStart(2, "0") + " " + esc(s.name) + "</option>";
    }).join("");
  }
  function subOptions() {
    var st = $("p-supply").value, m = S.subTypes[st] || {}, cur = $("p-sub").value;
    $("p-sub").innerHTML = Object.keys(m).sort(function (a, b) { return a - b; }).map(function (k) {
      return '<option value="' + k + '">' + esc(S.subNames[k]) + "</option>";
    }).join("");
    if (m[cur]) $("p-sub").value = cur;
    docOptions();
  }
  var DOCN = { INV: "Tax invoice", BIL: "Bill of supply", BOE: "Bill of entry", CHL: "Delivery challan", OTH: "Others" };
  function docOptions() {
    var docs = (S.subTypes[$("p-supply").value] || {})[$("p-sub").value] || [], cur = $("p-doctype").value;
    $("p-doctype").innerHTML = docs.map(function (d) { return '<option value="' + d + '">' + DOCN[d] + "</option>"; }).join("");
    if (docs.indexOf(cur) >= 0) $("p-doctype").value = cur;
    $("p-subdesc-f").hidden = $("p-sub").value !== "8";
  }
  $("p-supply").addEventListener("change", subOptions);
  $("p-sub").addEventListener("change", docOptions);

  var itemN = 0;
  function addItem() {
    var n = ++itemN, d = document.createElement("div");
    d.className = "item"; d.dataset.item = n;
    d.innerHTML = '<div class="row2"><div class="field"><label for="i' + n + '-p">Goods</label><input type="text" id="i' + n + '-p" maxlength="100"></div>'
      + '<div class="field"><label for="i' + n + '-h">HSN <span class="hint">4, 6 or 8 digits</span></label><input type="text" id="i' + n + '-h" inputmode="numeric" maxlength="10"></div></div>'
      + '<div class="row3"><div class="field"><label for="i' + n + '-q">Quantity</label><input type="text" id="i' + n + '-q" inputmode="decimal" maxlength="16"></div>'
      + '<div class="field"><label for="i' + n + '-u">Unit <span class="hint">NOS, KGS...</span></label><input type="text" id="i' + n + '-u" maxlength="8"></div>'
      + '<div class="field"><label for="i' + n + '-t">Taxable value (Rs)</label><input type="text" id="i' + n + '-t" inputmode="decimal" maxlength="20" placeholder="1,00,000.00"></div></div>'
      + '<div class="row3"><div class="field"><label for="i' + n + '-r">GST rate %</label><input type="text" id="i' + n + '-r" inputmode="decimal" maxlength="6"></div>'
      + '<div class="field"><label for="i' + n + '-c">Cess rate % <span class="hint">ad valorem only</span></label><input type="text" id="i' + n + '-c" inputmode="decimal" maxlength="6"></div>'
      + '<div class="field rm"><button class="btn ghost" type="button" data-rm="' + n + '">Remove line</button></div></div>';
    $("items").appendChild(d);
  }
  $("add-item").addEventListener("click", addItem);
  $("items").addEventListener("click", function (e) {
    var b = e.target.closest("[data-rm]"); if (!b) return;
    if ($("items").children.length > 1) b.closest(".item").remove();
  });
  function v(id) { return $(id).value.trim(); }
  function consignment() {
    return {
      supplyType: v("p-supply"), subSupplyType: Number(v("p-sub")), subSupplyDesc: v("p-subdesc"), docType: v("p-doctype"),
      docNo: v("p-docno"), docDate: v("p-docdate"),
      from: { gstin: v("p-fgstin"), name: v("p-fname"), addr: v("p-faddr"), place: v("p-fplace"), pin: v("p-fpin"), state: Number(v("p-fstate")) },
      to: { gstin: v("p-tgstin"), name: v("p-tname"), addr: v("p-taddr"), place: v("p-tplace"), pin: v("p-tpin"), state: Number(v("p-tstate")) },
      shipToGstin: v("p-shipto"),
      items: Array.prototype.map.call($("items").children, function (d) {
        var n = d.dataset.item;
        return { product: v("i" + n + "-p"), hsn: v("i" + n + "-h"), qty: v("i" + n + "-q"), unit: v("i" + n + "-u"), taxable: v("i" + n + "-t"), rate: v("i" + n + "-r"), cessRate: v("i" + n + "-c") };
      }),
      other: v("p-other"), mode: v("p-mode"), distanceKm: Number(v("p-km")) || 0, odc: $("p-odc").checked, vehicleNo: v("p-vehicle"),
      transporterId: v("p-tid"), transporterName: v("p-tname2"), transDocNo: v("p-tdoc"), transDocDate: v("p-tdocdate"),
      jobWork: $("p-jobwork").checked, handicraft: $("p-handicraft").checked
    };
  }
  // A changed form makes the last answer stale: clear it rather than leave it showing.
  $("prep-form").addEventListener("input", function () { if (lastPrep) { lastPrep = null; $("prep-out").innerHTML = '<p class="hint">The form changed: check it again.</p>'; } });
  $("prep-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var c = consignment();
    api("POST", "/api/prepare", c).then(function (out) { lastPrep = { c: c, out: out }; renderPrep(out); })
      .catch(function (err) { flash(err.message, "bad"); });
  });
  $("prep-clear").addEventListener("click", function () {
    $("prep-form").reset(); $("items").innerHTML = ""; addItem(); subOptions(); lastPrep = null; $("prep-out").innerHTML = "";
  });

  function renderPrep(out) {
    var r = out.result, h = "";
    if (r.errors.length) h += '<div class="errs"><h3>Fix these first</h3><ul>' + r.errors.map(function (x) { return "<li>" + esc(x) + "</li>"; }).join("") + "</ul></div>";
    if (r.warnings.length) h += '<div class="warns"><h3>Check these</h3><ul>' + r.warnings.map(function (x) { return "<li>" + esc(x) + "</li>"; }).join("") + "</ul></div>";
    if (r.verdict) {
      h += '<div class="result-primary verdict v-' + esc(r.verdict.code) + '"><div class="k">Is an e-way bill needed?</div><div class="vtext">' + esc(r.verdict.text) + '</div><div class="sub">Rule: ' + esc(r.verdict.rule) + "</div>"
        + (r.verdict.also.length ? "<ul>" + r.verdict.also.map(function (x) { return "<li>" + esc(x) + "</li>"; }).join("") + "</ul>" : "") + "</div>";
      var t = r.totals;
      h += '<table class="breakdown"><caption>Consignment value, ' + (r.intra ? "inside one State (CGST + SGST)" : "inter-State (IGST)") + ". Tax per line, rounded to the paisa, half up: match it to the invoice.</caption><tbody>"
        + row("Taxable value", t.taxable) + (r.intra ? row("CGST", t.cgst) + row("SGST", t.sgst) : row("IGST", t.igst)) + row("Cess", t.cess) + row("Other charges", t.other)
        + row("Invoice value", t.invoice) + (t.excluded ? row("Less exempt lines", -t.excluded) : "")
        + '<tr class="total"><td>Consignment value</td><td class="num">' + rupees(t.value) + "</td></tr>"
        + '<tr class="sub"><td>Limit used (' + esc(r.limitFrom) + ')</td><td class="num">' + rupees(r.limit) + "</td></tr></tbody></table>";
    }
    if (r.ready) {
      if (r.partAOnly) h += '<p class="note">Part A only: validity does not start until the vehicle is entered. Record Part B on the board when it is.</p>';
      else if (r.days) h += '<p class="note">If generated now with Part B: ' + r.days + " day" + (r.days > 1 ? "s" : "") + ", valid until <strong>" + when(r.validUntil) + "</strong>. The clock starts when the portal generates the bill, not now.</p>";
      if (out.draft) h += '<p class="note draftnote">' + esc(out.draft) + "</p>";
      if (out.request) {
        h += '<h3>Request body for the NIC e-way bill system</h3><p class="hint">This is this tool\'s working layout of the "generate" request, using the field names GSPs document for the NIC API. It is not the published schema itself: check every field against the current NIC or GSP schema before submitting. The tool sends nothing.</p>'
          + '<pre tabindex="0" id="req-pre">' + esc(JSON.stringify(out.request, null, 2)) + "</pre>"
          + '<div class="btnrow"><button class="btn primary" type="button" id="req-dl">Download request (.json)</button><button class="btn ghost" type="button" id="req-rec">Record it once the portal generates it</button></div>';
      }
    }
    $("prep-out").innerHTML = h;
    if (out.request) {
      $("req-dl").addEventListener("click", function () {
        var a = document.createElement("a");
        a.href = URL.createObjectURL(new Blob([JSON.stringify(out.request, null, 2)], { type: "application/json" }));
        a.download = "ewb-generate-request.json"; document.body.appendChild(a); a.click(); a.remove();
      });
      $("req-rec").addEventListener("click", function () {
        var c = lastPrep.c;
        $("bill-form").reset();
        $("b-doc").value = c.docNo; $("b-docdate").value = c.docDate; $("b-km").value = c.distanceKm || "";
        $("b-from").value = c.from.place; $("b-to").value = c.to.place; $("b-vehicle").value = c.vehicleNo;
        $("b-mode").value = c.mode === "nonmotorised" ? "road" : c.mode; $("b-odc").checked = c.odc; $("b-parta").checked = !c.vehicleNo && c.mode === "road";
        show("record"); $("b-no").focus();
        flash("Copied from the prepared bill. Type the bill number and generation time the portal shows.", "ok");
      });
    }
    $("prep-out").scrollIntoView({ block: "start" });
  }
  function row(k, p) { return "<tr><td>" + esc(k) + '</td><td class="num">' + rupees(p) + "</td></tr>"; }

  // ---------- record ----------
  document.querySelectorAll("[data-now]").forEach(function (b) {
    b.addEventListener("click", function () { $(b.dataset.now).value = nowIST(); });
  });
  $("bill-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "/api/bills", {
      ewbNo: v("b-no"), docNo: v("b-doc"), docDate: v("b-docdate"), fromPlace: v("b-from"), toPlace: v("b-to"),
      distanceKm: Number(v("b-km")) || 0, mode: v("b-mode"), odc: $("b-odc").checked, vehicleNo: v("b-vehicle"),
      partAOnly: $("b-parta").checked, generatedAt: v("b-gen"), portalUpto: v("b-upto")
    }).then(function (bill) {
      $("bill-form").reset(); flash("Recorded e-way bill " + bill.ewbNo + ".", "ok"); return load().then(function () { show("board"); });
    }).catch(function (err) { flash(err.message, "bad"); });
  });
  function renderBillSelect() {
    var cur = $("e-bill").value;
    $("e-bill").innerHTML = '<option value="">Choose a bill</option>' + S.board.filter(function (s) { return s.state !== "void"; }).map(function (s) {
      return '<option value="' + esc(s.bill.id) + '">' + esc(s.bill.ewbNo) + " (" + esc(s.bill.docNo) + ", " + esc(LABEL[s.state]) + ")</option>";
    }).join("");
    $("e-bill").value = cur; if ($("e-bill").value !== cur) $("e-bill").value = "";
    renderVoids();
  }
  function selected() { var id = $("e-bill").value; return S.board.filter(function (s) { return s.bill.id === id; })[0]; }
  function renderVoids() {
    var s = selected(), was = $("e-voids").value;
    $("e-voids").innerHTML = '<option value="">Choose the entry</option>' + (s ? '<option value="' + esc(s.bill.id) + '">The whole bill ' + esc(s.bill.ewbNo) + "</option>" + s.entries.filter(function (e) { return e.kind !== "void" && !e.voided; }).map(function (e) {
      return '<option value="' + esc(e.id) + '">' + esc(e.id) + ": " + esc(e.kind) + " at " + when(e.at) + "</option>";
    }).join("") : "");
    $("e-voids").value = was; if ($("e-voids").value !== was) $("e-voids").value = "";
    estimate();
  }
  function onEventKind() {
    var k = $("e-kind").value;
    document.querySelectorAll("#event-form [data-for]").forEach(function (el) { el.hidden = el.dataset.for.split(" ").indexOf(k) < 0; });
    $("e-upto-hint").textContent = k === "extend" ? "required: the tool does not guess it" : "only when Part B starts the clock; optional";
    estimate();
  }
  // A rough figure for the user to compare with the portal, never recorded.
  function estimate() {
    var s = selected(), km = Number(v("e-km")), el = $("e-estimate");
    if (!s || $("e-kind").value !== "extend" || !(km > 0)) { el.textContent = ""; return; }
    var per = s.bill.odc ? s.bill.rules.odcKmPerDay : s.bill.rules.kmPerDay, days = Math.max(1, Math.ceil(km / per));
    el.textContent = "For comparison only: " + km + " km is " + days + " day" + (days > 1 ? "s" : "") + " by the rule, counted to midnight from the day of extension. Type what the portal shows, not this.";
  }
  $("e-kind").addEventListener("change", onEventKind);
  $("e-bill").addEventListener("change", renderVoids);
  $("e-km").addEventListener("input", estimate);
  $("event-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var k = v("e-kind"), body = { bill: v("e-bill"), kind: k };
    if (!body.bill) { flash("Choose the bill first.", "bad"); return; }
    if (k === "void") { body.voids = v("e-voids"); body.reason = v("e-vreason"); }
    else {
      body.at = v("e-at");
      if (k === "partb") { body.vehicleNo = v("e-vehicle"); body.newUpto = v("e-upto"); }
      if (k === "extend") { body.remainingKm = Number(v("e-km")) || 0; body.reason = v("e-reason"); body.newUpto = v("e-upto"); }
    }
    api("POST", "/api/events", body).then(function (ev) {
      $("event-form").reset(); onEventKind();
      flash("Recorded " + ev.id + " (" + ev.kind + ").", "ok"); return load().then(function () { show("board"); });
    }).catch(function (err) { flash(err.message, "bad"); });
  });

  // ---------- settings ----------
  function renderSettings() {
    var p = S.params;
    $("params").innerHTML = S.sources.map(function (src) {
      var val = src.key === "limitPaise" ? Math.round(p.limitPaise / 100) : p[src.key];
      var def = src.key === "limitPaise" ? Math.round(S.defaults.limitPaise / 100) : S.defaults[src.key];
      return '<div class="param"><div class="field"><label for="pp-' + src.key + '">' + esc(src.label) + "</label>"
        + '<input type="number" min="0" step="1" id="pp-' + src.key + '" value="' + esc(val) + '"></div>'
        + '<p class="srcline">' + (src.own ? '<span class="basis convention">tool default</span> ' : '<span class="basis statute">sourced</span> ') + esc(src.rule)
        + (src.from ? ", from " + esc(src.from) : "") + (src.url ? ' · <a href="' + esc(src.url) + '" rel="noreferrer">source</a>' : "")
        + ". Default " + esc(def) + (Number(val) !== Number(def) ? ' · <strong>changed from the default</strong>' : "") + "</p></div>";
    }).join("");
    $("confirm-state").innerHTML = isZero(S.confirmedAt)
      ? '<strong class="bad">Not confirmed.</strong> Request bodies are withheld until you confirm the figures.'
      : '<strong class="good">Confirmed ' + when(S.confirmedAt) + ".</strong> Changing any figure withdraws this.";
    $("limits").innerHTML = ""; S.stateLimits.forEach(addLimit);
    $("exempt").innerHTML = ""; S.exempt.forEach(addExempt);
    if (!S.exempt.length) $("exempt").innerHTML = '<p class="empty" id="exempt-empty">The list is empty, so no goods are treated as exempt.</p>';
    if (!S.stateLimits.length) $("limits").innerHTML = '<p class="empty" id="limits-empty">No State limits: the Rule 138(1) figure is used everywhere, and the tool says so on each intra-State check.</p>';
  }
  $("params-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var p = {};
    S.sources.forEach(function (src) {
      var n = Number($("pp-" + src.key).value);
      p[src.key] = src.key === "limitPaise" ? Math.round(n) * 100 : n;
    });
    api("PUT", "/api/params", p).then(function () { flash("Saved. Confirm the figures again before preparing a request.", "ok"); return load(); })
      .catch(function (err) { flash(err.message, "bad"); });
  });
  $("params-reset").addEventListener("click", function () {
    api("PUT", "/api/params", S.defaults).then(function () { flash("Back to the defaults. Confirm them before preparing a request.", "ok"); return load(); })
      .catch(function (err) { flash(err.message, "bad"); });
  });
  $("confirm-btn").addEventListener("click", function () {
    api("POST", "/api/confirm", { checked: $("confirm-check").checked }).then(function () { $("confirm-check").checked = false; flash("Figures confirmed.", "ok"); return load(); })
      .catch(function (err) { flash(err.message, "bad"); });
  });

  var rowN = 0;
  function addLimit(l) {
    var e = $("limits-empty"); if (e) e.remove();
    var n = ++rowN, d = document.createElement("div"); d.className = "lrow";
    d.innerHTML = '<div class="field"><label for="l' + n + '-s">State</label><select id="l' + n + '-s"></select></div>'
      + '<div class="field"><label for="l' + n + '-v">Limit (whole Rs)</label><input type="number" min="0" step="1" id="l' + n + '-v"></div>'
      + '<div class="field"><label for="l' + n + '-src">Source (notification, date)</label><input type="text" id="l' + n + '-src" maxlength="200"></div>'
      + '<div class="field rm"><button class="btn ghost" type="button" data-rmrow>Remove</button></div>';
    $("limits").appendChild(d);
    var sel = $("l" + n + "-s");
    sel.innerHTML = '<option value="">Choose</option>' + S.states.filter(function (s) { return s.code < 97; }).map(function (s) { return '<option value="' + s.code + '">' + esc(s.name) + "</option>"; }).join("");
    if (l && l.state) { sel.value = l.state; $("l" + n + "-v").value = Math.round(l.limitPaise / 100); $("l" + n + "-src").value = l.source; }
  }
  function addExempt(x) {
    var e = $("exempt-empty"); if (e) e.remove();
    var n = ++rowN, d = document.createElement("div"); d.className = "lrow";
    d.innerHTML = '<div class="field"><label for="x' + n + '-h">HSN (4 to 8 digits)</label><input type="text" id="x' + n + '-h" inputmode="numeric" maxlength="10"></div>'
      + '<div class="field"><label for="x' + n + '-d">Goods</label><input type="text" id="x' + n + '-d" maxlength="200"></div>'
      + '<div class="field"><label for="x' + n + '-s">Source (notification, serial no.)</label><input type="text" id="x' + n + '-s" maxlength="200"></div>'
      + '<div class="field rm"><button class="btn ghost" type="button" data-rmrow>Remove</button></div>';
    $("exempt").appendChild(d);
    if (x) { $("x" + n + "-h").value = x.hsnPrefix; $("x" + n + "-d").value = x.description; $("x" + n + "-s").value = x.source; }
  }
  $("add-limit").addEventListener("click", function () { addLimit(); });
  $("add-exempt").addEventListener("click", function () { addExempt(); });
  ["limits", "exempt"].forEach(function (id) {
    $(id).addEventListener("click", function (e) { var b = e.target.closest("[data-rmrow]"); if (b) b.closest(".lrow").remove(); });
  });
  function rows(id) {
    return Array.prototype.map.call($(id).querySelectorAll(".lrow"), function (r) {
      return Array.prototype.map.call(r.querySelectorAll("input,select"), function (i) { return i.value.trim(); });
    });
  }
  $("save-limits").addEventListener("click", function () {
    var bad = false;
    var body = rows("limits").map(function (r) { if (!r[0] || r[1] === "") bad = true; return { state: Number(r[0]), limitPaise: Math.round(Number(r[1])) * 100, source: r[2] }; });
    if (bad) { flash("Each row needs a State and a limit.", "bad"); return; }
    api("PUT", "/api/state-limits", body).then(function () { flash("State limits saved.", "ok"); return load(); }).catch(function (err) { flash(err.message, "bad"); });
  });
  $("save-exempt").addEventListener("click", function () {
    var body = rows("exempt").map(function (r) { return { hsnPrefix: r[0], description: r[1], source: r[2] }; });
    api("PUT", "/api/exempt", body).then(function () { flash("Exempt-goods list saved.", "ok"); return load(); }).catch(function (err) { flash(err.message, "bad"); });
  });

  // ---------- start ----------
  load().then(function () {
    if (!S) return;
    stateOptions($("p-fstate"), true); stateOptions($("p-tstate"), true);
    subOptions(); addItem(); onEventKind();
  });
  setInterval(function () { if (!document.hidden) load(true); }, 60000);
})();
