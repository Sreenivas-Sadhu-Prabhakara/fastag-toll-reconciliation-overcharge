/* FASTag toll reconciliation: the interface. All the working-out happens in
   the Go binary; this file only shows it and sends what the owner types.
   Every element is built with createElement and textContent (statement text
   is never parsed as HTML), and no inline style is ever set. Server times are
   Indian wall-clock strings and are only ever sliced, never passed through
   Date(), which would shift them by the browser's zone. */
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };
  var state = null, current = "attention", importMap = null, importFile = null;

  function h(tag, attrs) {
    var el = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      var v = attrs[k];
      if (v === undefined || v === null || v === false) return;
      if (k === "text") el.textContent = v;
      else if (k === "class") el.className = v;
      else if (k === "on") Object.keys(v).forEach(function (e) { el.addEventListener(e, v[e]); });
      else el.setAttribute(k, v === true ? "" : v);
    });
    for (var i = 2; i < arguments.length; i++) add(el, arguments[i]);
    return el;
  }
  function add(el, kid) {
    if (kid === null || kid === undefined || kid === false) return;
    if (Array.isArray(kid)) { kid.forEach(function (k) { add(el, k); }); return; }
    el.appendChild(typeof kid === "string" ? document.createTextNode(kid) : kid);
  }
  function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }

  // Paise (an integer) to "₹1,23,456.78". Integer arithmetic only.
  function rupees(p) {
    var neg = p < 0; p = Math.abs(p);
    var whole = String(Math.floor(p / 100)), paise = String(p % 100).padStart(2, "0");
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
      parts.unshift(head); whole = parts.join(",") + "," + tail;
    }
    return (neg ? "-" : "") + "₹" + whole + "." + paise;
  }
  function plainRupees(p) { return (p / 100).toFixed(2); } // display in a form only; the server re-parses the text
  function stamp(s) { return s ? s.slice(0, 16).replace("T", " ") : ""; }
  function localNow() { // taken at the moment of entry, from this device's clock
    var d = new Date(), z = function (n) { return String(n).padStart(2, "0"); };
    return d.getFullYear() + "-" + z(d.getMonth() + 1) + "-" + z(d.getDate()) + "T" + z(d.getHours()) + ":" + z(d.getMinutes());
  }

  function api(method, url, body, raw) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) {
      opts.body = raw ? body : JSON.stringify(body);
      opts.headers["Content-Type"] = raw ? "text/csv" : "application/json";
    }
    return fetch(url, opts).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        if (!res.ok) { var e = new Error(data.error || ("The tool answered " + res.status)); e.data = data; throw e; }
        return data;
      });
    });
  }

  function flash(msg, level) {
    var f = $("flash"); f.textContent = msg; f.hidden = !msg;
    if (level) f.setAttribute("data-level", level); else f.removeAttribute("data-level");
    if (msg) f.scrollIntoView({ block: "nearest" });
  }
  function fail(e) { flash(e.message, "bad"); }

  // Writes go through a dry run first: if the change re-reads any statement
  // line, the owner sees which ones (already raised ones too) before saving.
  function guarded(method, url, body, what) {
    var sep = url.indexOf("?") < 0 ? "?" : "&";
    return api(method, url + sep + "dryRun=1", body).then(function (dry) {
      var ch = dry.changes || [];
      if (ch.length) {
        var lines = ch.slice(0, 12).map(function (c) {
          return "• " + c.when + " " + c.line + "\n    " + c.before + "  →  " + c.after + (c.raised ? "\n    ALREADY RAISED: " + c.raised : "");
        }).join("\n");
        var more = ch.length > 12 ? "\n… and " + (ch.length - 12) + " more" : "";
        if (!window.confirm(what + " re-reads " + ch.length + " statement line(s):\n\n" + lines + more + "\n\nSave anyway?")) return null;
      }
      return api(method, url, body);
    });
  }

  // ───────── tabs ─────────
  var loaders = {};
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { show(b.getAttribute("data-tab")); });
  });
  function show(tab) {
    current = tab;
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === tab)); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + tab; });
    flash("");
    if (loaders[tab]) loaders[tab]();
  }

  function refresh() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      $("data-file").textContent = s.dataFile;
      $("data-file-full").textContent = s.dataFile;
      $("dup-min").textContent = String(s.settings.duplicateMinutes);
      fillLists();
      renderCounts(s.counts, s.lines);
      if (loaders[current]) loaders[current]();
    }).catch(fail);
  }

  function fillLists() {
    var cl = clear($("class-list")), pl = clear($("plaza-list")), vl = clear($("vehicle-list")), seen = {};
    state.vehicles.forEach(function (v) {
      if (!seen[v.class]) { seen[v.class] = 1; cl.appendChild(h("option", { value: v.class })); }
      vl.appendChild(h("option", { value: v.reg }));
    });
    state.plazas.forEach(function (p) {
      pl.appendChild(h("option", { value: p.name }));
      p.fees.forEach(function (f) { if (!seen[f.class]) { seen[f.class] = 1; cl.appendChild(h("option", { value: f.class })); } });
    });
    var iv = clear($("imp-vehicle")), tv = clear($("trip-vehicle"));
    iv.appendChild(h("option", { value: "", text: "Read the truck from the file" }));
    tv.appendChild(h("option", { value: "", text: state.vehicles.length ? "Choose a truck" : "Add a truck first" }));
    state.vehicles.forEach(function (v) {
      iv.appendChild(h("option", { value: v.reg, text: v.reg }));
      tv.appendChild(h("option", { value: v.reg, text: v.reg + " · " + v.class }));
    });
  }

  function renderCounts(c, lines) {
    var box = clear($("counts"));
    function tile(n, l, cls) { box.appendChild(h("div", { class: "c " + (cls || "") }, h("div", { class: "n", text: n }), h("div", { class: "l", text: l }))); }
    tile(rupees(c.claimNet), "owed back on " + c.claims + " line(s)", c.claimNet > 0 ? "bad" : "ok");
    tile(String(c.checks), "lines to check", c.checks ? "warn" : "");
    tile(String(c.notChecked), "tolls whose fee is not checked", c.notChecked ? "warn" : "");
    tile(String(c.draft), "claims still DRAFT", c.draft ? "warn" : "");
    tile(String(c.tolls) + " / " + lines, "tolls / statement lines held", "");
  }

  // ───────── one statement line ─────────
  var verdictChip = {
    "ok": ["fee correct", "ok"], "wrong-class": ["wrong class", "bad"], "upi-rate": ["1.25× the fee", "bad"],
    "enotice-rate": ["2× the fee", "bad"], "over": ["over the fee", "bad"], "below": ["below the fee", ""],
    "not-checked": ["fee not checked", "warn"]
  };
  var kindText = { toll: "Toll", other: "Other charge", reversal: "Refund", recharge: "Recharge", credit: "Credit" };

  function lineCard(r) {
    var open = r.status === "open" || r.status === "not-ours" || r.status === "raised";
    var check = r.flags.some(function (f) { return f.level === "check"; }) && r.status === "open";
    var cls = "line" + (r.net > 0 && open ? " claim" : check ? " check" : "");
    var truck = r.vehicleReg || ((r.vehicle || r.tag) ? (r.vehicle || r.tag) + " (not on your list)" : "no truck on the line");
    var plaza = r.plazaName || (r.plaza ? r.plaza + " (not on your list)" : "");
    var chips = [];
    if (r.verdict && verdictChip[r.verdict]) chips.push(h("span", { class: "chip " + verdictChip[r.verdict][1], text: verdictChip[r.verdict][0] }));
    if (r.duplicateOf) chips.push(h("span", { class: "chip bad", text: "duplicate" }));
    if (r.draft && r.net > 0) chips.push(h("span", { class: "chip draft", text: "DRAFT" }));
    if (r.status !== "open") chips.push(h("span", { class: "chip", text: r.status }));
    var top = h("div", { class: "top" },
      h("strong", { text: r.when }),
      h("span", { text: kindText[r.kind] || r.kind }),
      h("span", { class: "amt", text: (r.dir === "credit" ? "+" : "−") + rupees(r.amount) }),
      h("span", { text: truck }), plaza ? h("span", { text: "at " + plaza }) : null,
      r.tripId ? h("span", { text: "trip " + r.tripId }) : null, chips);
    var owed = null;
    if (r.net > 0 && open) {
      owed = h("div", { class: "top" }, h("span", { class: "owed", text: "Owed back " + rupees(r.net) }),
        h("span", { class: "meta", text: r.reason + (r.reversed ? " · already refunded " + rupees(r.reversed) : "") }),
        r.daysLeft !== undefined && r.daysLeft !== null ? h("span", { class: r.daysLeft < 0 ? "chip bad" : "chip", text: r.daysLeft < 0 ? "past your dispute limit" : r.daysLeft + " day(s) left to dispute" }) : null);
    }
    var fee = r.hasExpected ? h("div", { class: "meta", text: "Fee on file: " + rupees(r.expected) + " for " + r.feeClass + (r.feeSource ? ", from " + r.feeSource : "") + (r.feeVerified ? " (checked)" : " (NOT checked yet)") }) : null;
    var flags = h("ul", { class: "flags" }, r.flags.map(function (f) { return h("li", { class: f.level, text: f.text }); }));
    var aka = [];
    if (r.plazaLookAlikes && r.plazaLookAlikes.length) aka.push(h("div", { class: "aka", text: "Looks like " + r.plazaLookAlikes.join(", ") + " on your list. If it is the same plaza, add “" + r.plaza + "” as another spelling on the Plazas tab." }));
    if (r.vehicleLookAlikes && r.vehicleLookAlikes.length) aka.push(h("div", { class: "aka", text: "Looks like " + r.vehicleLookAlikes.join(", ") + " on your list. Check the number before adding it as a tag." }));
    var status = r.statusNote ? h("div", { class: "status", text: r.statusNote }) : null;
    var meta = h("div", { class: "meta", text: [r.ref ? "ref " + r.ref : "", r.narration, r.source].filter(Boolean).join(" · ") });
    var acts = null;
    if (r.kind === "toll") {
      var b = [];
      var step = function (kind, label, what, fields) {
        b.push(h("button", { type: "button", text: label, on: { click: function () {
          openStep(label, what, fields, function (v) {
            return api("POST", "api/events", { txns: [r.key], kind: kind, on: v.on, ref: v.ref || "", note: v.note || "" });
          });
        } } }));
      };
      var desc = r.when + ", " + rupees(r.amount) + " at " + (plaza || "no plaza") + ", " + truck;
      if (r.status === "open" || r.status === "not-ours") step("dismiss", "The charge is right", desc + ". Say why, for example a return-journey fee or a second real trip.", ["on", "note"]);
      if (r.status === "open") step("not-ours", "The truck was not there", desc + ". The whole toll becomes a claim. Say how you know: GPS, trip sheet, the driver.", ["on", "note"]);
      if (r.status === "raised") { step("refunded", "Issuer refunded it", desc + ". Import the statement that shows the credit too.", ["on"]); step("rejected", "Issuer refused it", desc, ["on", "note"]); }
      if (r.status === "dismissed" || r.status === "rejected" || r.status === "not-ours") step("reopen", "Reopen", desc, ["on"]);
      if (b.length) acts = h("div", { class: "acts" }, b);
    }
    return h("div", { class: cls }, top, owed, fee, r.flags.length ? flags : null, aka, status, meta, acts);
  }

  // ───────── needs attention ─────────
  loaders.attention = function () {
    var view = $("show").value;
    api("GET", "api/analysis?show=" + encodeURIComponent(view)).then(function (a) {
      var box = clear($("lines"));
      renderCounts(a.counts, a.total);
      if (!a.total) { box.appendChild(h("p", { class: "empty", text: "No statement imported yet. Add your trucks and plazas, then import a FASTag statement." })); return; }
      if (!a.rows.length) {
        box.appendChild(h("p", { class: "empty", text: view === "attention" ? "Nothing to claim or check in the " + a.total + " lines held, as far as the fees and trips you entered allow. Tolls whose fee is not checked are counted above: that is not the same as correct." : "No lines in this view." }));
        return;
      }
      a.rows.forEach(function (r) { box.appendChild(lineCard(r)); });
    }).catch(fail);
  };
  $("show").addEventListener("change", loaders.attention);

  // ───────── step dialog ─────────
  var stepSave = null;
  function openStep(title, what, fields, save) {
    $("step-title").textContent = title; $("step-what").textContent = what;
    ["on", "at", "amount", "outcome", "ref", "note"].forEach(function (f) { $("step-" + f + "-field").hidden = fields.indexOf(f) < 0; $("step-" + f).value = ""; });
    $("step-on").value = localNow().slice(0, 10); $("step-at").value = localNow();
    $("step-error").hidden = true; stepSave = save;
    $("step-dialog").showModal();
  }
  $("step-cancel").addEventListener("click", function () { $("step-dialog").close(); });
  $("step-save").addEventListener("click", function () {
    var v = {}; ["on", "at", "amount", "outcome", "ref", "note"].forEach(function (f) { v[f] = $("step-" + f).value; });
    stepSave(v).then(function () { $("step-dialog").close(); flash("Saved.", "ok"); refresh(); })
      .catch(function (e) { $("step-error").textContent = e.message; $("step-error").hidden = false; });
  });

  // ───────── import ─────────
  function importURL(preview) {
    var q = "api/import?file=" + encodeURIComponent(importFile.name) + "&vehicle=" + encodeURIComponent($("imp-vehicle").value) + (preview ? "&preview=1" : "");
    if (importMap) Object.keys(importMap).forEach(function (r) { q += "&col." + r + "=" + encodeURIComponent(importMap[r]); });
    return q;
  }
  function runImport(preview) {
    var f = $("imp-file").files[0];
    if (!f) { flash("Choose the statement file first.", "bad"); return; }
    if (!importFile || importFile.file !== f) { importFile = { file: f, name: f.name }; importMap = null; }
    f.text().then(function (text) {
      importFile.text = text;
      return api("POST", importURL(preview), text, true);
    }).then(function (r) {
      if (preview) { importReport(r, null); return; }
      flash("Imported " + r.result.added + " new line(s) from " + importFile.name + "; " + r.result.already + " were already held.", "ok");
      clear($("imp-report")); $("imp-file").value = ""; importFile = null; importMap = null;
      refresh();
    }).catch(function (e) { importReport(e.data || {}, e.message); });
  }
  function importReport(r, error) {
    var box = clear($("imp-report"));
    if (error) box.appendChild(h("p", { class: "flash", "data-level": "bad", text: error }));
    if (r.headers && r.headers.length) {
      var grid = h("div", { class: "mapgrid" });
      (state.roles || []).forEach(function (role) {
        var id = "map-" + role, sel = h("select", { id: id, "data-role": role });
        sel.appendChild(h("option", { value: "", text: "(not in this file)" }));
        r.headers.forEach(function (hd) { if (hd.trim()) sel.appendChild(h("option", { value: hd.trim(), text: hd.trim() })); });
        sel.value = (r.mapping && r.mapping[role]) || "";
        sel.addEventListener("change", function () {
          importMap = {}; grid.querySelectorAll("select").forEach(function (s) { importMap[s.getAttribute("data-role")] = s.value; });
          runImport(true);
        });
        grid.appendChild(h("div", { class: "field" }, h("label", { for: id, text: roleLabel[role] || role }), sel));
      });
      box.appendChild(h("h3", { class: "sub", text: "Which column is which" }));
      box.appendChild(h("p", { class: "hint", text: "Read from the headings. Change any that are wrong; the file is read again at once." }));
      box.appendChild(grid);
    }
    if (r.result) {
      var res = r.result;
      box.appendChild(h("div", { class: "counts" },
        h("div", { class: "c" }, h("div", { class: "n", text: String(r.rows) }), h("div", { class: "l", text: "data rows in the file" })),
        h("div", { class: "c " + (r.skipped ? "bad" : "ok") }, h("div", { class: "n", text: String(r.skipped) }), h("div", { class: "l", text: "rows refused (listed below)" })),
        h("div", { class: "c" }, h("div", { class: "n", text: String(res.added) }), h("div", { class: "l", text: "new lines to add" })),
        h("div", { class: "c" }, h("div", { class: "n", text: String(res.already) }), h("div", { class: "l", text: "already held, will be skipped" }))));
      if (r.fromText) box.appendChild(h("p", { class: "note", text: r.fromText + " row(s) had no debit/credit column or sign, so the direction was read from words like “toll” or “recharge” in the description. If the file has a Dr/Cr column, choose it above." }));
    }
    if (r.warnings && r.warnings.length) box.appendChild(h("ul", { class: "warn-list" }, r.warnings.map(function (w) { return h("li", { text: w }); })));
    if (r.result && r.result.added > 0) box.appendChild(h("div", { class: "btnrow" }, h("button", { class: "btn primary", type: "button", text: "Import " + r.result.added + " new line(s)", on: { click: function () { runImport(false); } } })));
    else if (r.result) box.appendChild(h("p", { class: "empty", text: "Nothing new in this file: every line is already held." }));
  }
  var roleLabel = { date: "Date (or date and time)", time: "Time, if separate", vehicle: "Vehicle number", tag: "Tag ID", plaza: "Plaza", ref: "Transaction ID", narration: "Description", debit: "Debit amount", credit: "Credit amount", amount: "Amount (one column)", type: "Dr/Cr or type", class: "Vehicle class charged" };
  $("imp-preview").addEventListener("click", function () { importMap = null; runImport(true); });
  $("imp-file").addEventListener("change", function () { clear($("imp-report")); importFile = null; importMap = null; });
  $("imp-vehicle").addEventListener("change", function () { if (importFile) runImport(true); });

  // ───────── dispute notes ─────────
  function noteText(n, meta) {
    var out = ["DISPUTE NOTE: FASTag deductions at " + n.plaza, (meta.fleet ? "From: " + meta.fleet + "\n" : "") + "Prepared: " + meta.prepared, ""];
    n.rows.forEach(function (r, i) {
      out.push((i + 1) + ". " + r.when + " · " + (r.vehicleReg || r.vehicle || r.tag) + (r.tag ? " · tag " + r.tag : "") + (r.ref ? " · txn " + r.ref : ""));
      out.push("   Charged " + rupees(r.amount) + (r.hasExpected ? ", fee for " + r.feeClass + " " + rupees(r.expected) : "") + ". Asking back " + rupees(r.net) + ": " + r.reason + ".");
    });
    out.push("", "Total asked back: " + rupees(n.total));
    out.push("", "(Working layout prepared with the Open MSME FASTag reconciliation tool; not a prescribed form.)");
    if (n.draft) out.unshift("DRAFT: NOT CHECKED. " + n.draftWhy.join("; "), "");
    return out.join("\n");
  }
  loaders.notes = function () {
    api("GET", "api/notes").then(function (d) {
      var box = clear($("notes"));
      if (!d.notes.length) { box.appendChild(h("p", { class: "empty", text: "No open claims. A note appears here when a duplicate, an overcharge, or a toll you mark “the truck was not there” is found and not yet refunded." })); return; }
      d.notes.forEach(function (n) {
        var sheet = h("div", { class: "sheet" });
        sheet.appendChild(h("h3", { text: "Dispute note: " + n.plaza + (n.known ? "" : " (not a plaza on your list)") }));
        sheet.appendChild(h("p", { class: "sheet-meta", text: (d.fleet ? d.fleet + " · " : "") + "prepared " + d.prepared + " · " + n.rows.length + " line(s) · " + n.toRaise + " to raise, " + n.raised + " raised" }));
        if (n.draft) sheet.appendChild(h("div", { class: "draft-banner", text: "DRAFT: not ready to send. " + n.draftWhy.join("; ") + ". Check those fees and tick them checked on the Plazas tab." }));
        var tb = h("tbody");
        n.rows.forEach(function (r) {
          var td = function (label, text, cls) { return h("td", { "data-label": label, class: cls, text: text }); };
          tb.appendChild(h("tr", null, td("When", r.when, "mono"), td("Truck", r.vehicleReg || r.vehicle || r.tag || "—"), td("Tag", r.tag || "—", "mono brk"),
            td("Statement ref", r.ref || "—", "mono"), td("Charged", rupees(r.amount), "num"), td("Fee on file", r.hasExpected ? rupees(r.expected) + (r.feeVerified ? "" : " (not checked)") : "—", "num"),
            td("Asking back", rupees(r.net), "num"), td("Why", r.reason + (r.daysLeft !== undefined && r.daysLeft !== null ? (r.daysLeft < 0 ? " · past your dispute limit" : " · " + r.daysLeft + " day(s) left") : "")),
            td("Status", r.status === "raised" ? r.statusNote : r.status === "not-ours" ? "to raise (truck was not there)" : "to raise")));
        });
        tb.appendChild(h("tr", { class: "total" }, h("td", { "data-label": "", colspan: "6", text: "Total asked back" }), h("td", { "data-label": "Asking back", class: "num", text: rupees(n.total) }), h("td", { colspan: "2" })));
        sheet.appendChild(h("div", { class: "tablewrap", tabindex: "0", role: "region", "aria-label": "Lines in the note for " + n.plaza },
          h("table", { class: "breakdown stack" }, h("thead", null, h("tr", null, ["When", "Truck", "Tag", "Statement ref", "Charged", "Fee on file", "Asking back", "Why", "Status"].map(function (t, i) { return h("th", { class: i >= 4 && i <= 6 ? "num" : null, text: t }); }))), tb)));
        sheet.appendChild(h("p", { class: "layout-note", text: "This note is this tool's own working layout, not an NPCI, NHAI or bank form. The tool has sent nothing: raise it yourself, then record the complaint number." }));
        var toRaise = n.rows.filter(function (r) { return r.status !== "raised"; }).map(function (r) { return r.key; });
        var raise = h("button", { class: "btn primary", type: "button", text: "I have raised it: record the complaint", disabled: n.draft || !toRaise.length });
        raise.addEventListener("click", function () {
          openStep("Record the complaint", "Every line of this note not yet raised (" + toRaise.length + ") is marked raised under one complaint number.", ["on", "ref"], function (v) {
            return api("POST", "api/events", { txns: toRaise, kind: "raised", on: v.on, ref: v.ref, note: "" });
          });
        });
        sheet.appendChild(h("div", { class: "btnrow" },
          h("button", { class: "btn ghost", type: "button", text: "Print this note", on: { click: function () {
            document.body.classList.add("print-one"); sheet.classList.add("print-me"); window.print();
            sheet.classList.remove("print-me"); document.body.classList.remove("print-one");
          } } }),
          h("button", { class: "btn ghost", type: "button", text: "Copy as text", on: { click: function () {
            navigator.clipboard.writeText(noteText(n, d)).then(function () { flash("Copied. Paste it into your issuer's complaint form or an email.", "ok"); }, function () { flash("This browser refused the clipboard: print the note instead.", "bad"); });
          } } }),
          raise));
        if (n.draft) sheet.appendChild(h("p", { class: "hint", text: "Recording a complaint is blocked while the note is a draft." }));
        box.appendChild(sheet);
      });
    }).catch(fail);
  };

  // ───────── cost ─────────
  function costTable(label, cols, rows, total) {
    var tb = h("tbody");
    rows.forEach(function (l) {
      tb.appendChild(h("tr", { class: l.matched === false ? "unmatched" : null }, cols.map(function (c) { return h("td", { "data-label": c[0], class: c[2], text: c[1](l) }); })));
    });
    if (total) tb.appendChild(h("tr", { class: "total" }, cols.map(function (c, i) { return h("td", { "data-label": c[0], class: c[2], text: i === 0 ? "Total" : c[3] ? c[1](total) : "" }); })));
    return h("div", { class: "tablewrap", tabindex: "0", role: "region", "aria-label": label },
      h("table", { class: "breakdown stack" }, h("thead", null, h("tr", null, cols.map(function (c) { return h("th", { class: c[2], text: c[0] }); }))), tb));
  }
  loaders.cost = function () {
    api("GET", "api/cost").then(function (c) {
      var box = clear($("cost"));
      if (!c.byTruck.length) { box.appendChild(h("p", { class: "empty", text: "No tolls imported yet." })); return; }
      var money = function (k) { return function (l) { return rupees(l[k]); }; };
      box.appendChild(h("h3", { class: "sub", text: "Per truck, per month" }));
      box.appendChild(costTable("Toll per truck per month", [
        ["Month", function (l) { return l.month; }, "mono"], ["Truck", function (l) { return l.vehicle; }],
        ["Tolls", function (l) { return String(l.tolls); }, "num", 1], ["Charged", money("charged"), "num", 1], ["Refunded", money("refunded"), "num", 1],
        ["Net toll cost", money("net"), "num", 1], ["Still disputed", money("disputed"), "num", 1], ["Other charges", money("other"), "num", 1]], c.byTruck, c.total));
      box.appendChild(h("h3", { class: "sub", text: "Per trip" }));
      box.appendChild(costTable("Toll per trip", [
        ["Trip", function (l) { return l.trip || "(on no trip)"; }], ["Truck", function (l) { return l.vehicle; }], ["Span", function (l) { return l.tripSpan || "—"; }, "mono"],
        ["Tolls", function (l) { return String(l.tolls); }, "num"], ["Charged", money("charged"), "num"], ["Refunded", money("refunded"), "num"],
        ["Net toll cost", money("net"), "num"], ["Still disputed", money("disputed"), "num"]], c.byTrip, null));
      if (c.unmatchedCredits.length) {
        box.appendChild(h("h3", { class: "sub", text: "Refunds tied to no toll on file" }));
        box.appendChild(h("p", { class: "hint", text: "These are not subtracted from any truck: the toll they refund may be on a statement you have not imported." }));
        box.appendChild(costTable("Refunds tied to no toll", [["Month", function (l) { return l.month; }, "mono"], ["Refunded", money("refunded"), "num"]], c.unmatchedCredits, null));
      }
      box.appendChild(h("p", { class: "hint", text: "Recharges in the period: " + rupees(c.recharged) + " (not cost). Rows marked “Not matched” are tolls on trucks or tags not on your list: add the truck or its tag to move them." }));
    }).catch(fail);
  };
  $("cost-print").addEventListener("click", function () { window.print(); });

  // ───────── trucks & trips ─────────
  function item(title, sub, buttons, extra) {
    return h("div", { class: "item" }, h("div", { class: "head" }, h("strong", { text: title }), h("span", { class: "sub3", text: sub }), h("span", { class: "sp2" }, buttons)), extra);
  }
  function mini(text, fn) { return h("button", { class: "mini", type: "button", text: text, on: { click: fn } }); }
  function afterSave(r, what) { if (r) { flash(what + " saved" + (r.changes && r.changes.length ? "; " + r.changes.length + " statement line(s) re-read." : "."), "ok"); refresh(); } }

  loaders.fleet = function () {
    var vb = clear($("vehicles")), tb = clear($("trips"));
    if (!state.vehicles.length) vb.appendChild(h("p", { class: "empty", text: "No trucks yet." }));
    state.vehicles.forEach(function (v) {
      vb.appendChild(item(v.reg, v.class + (v.tags.length ? " · tags " + v.tags.join(", ") : " · no tag ID entered") + (v.tagClass ? " · statement class " + v.tagClass : "") + (v.note ? " · " + v.note : ""), [
        mini("Edit", function () { $("veh-was").value = v.reg; $("veh-reg").value = v.reg; $("veh-class").value = v.class; $("veh-tags").value = v.tags.join(", "); $("veh-tagclass").value = v.tagClass || ""; $("veh-note").value = v.note || ""; $("veh-reg").focus(); }),
        mini("Remove", function () { guarded("DELETE", "api/vehicle?reg=" + encodeURIComponent(v.reg), undefined, "Removing " + v.reg + " (and its trips)").then(function (r) { afterSave(r, "Removal"); }).catch(fail); })]));
    });
    if (!state.trips.length) tb.appendChild(h("p", { class: "empty", text: "No trips yet. Without trips, tolls are costed per truck only." }));
    state.trips.slice().reverse().forEach(function (t) {
      var reg = (state.vehicles.filter(function (v) { return v.reg.replace(/[^A-Za-z0-9]/g, "").toUpperCase() === t.vehicle; })[0] || {}).reg || t.vehicle;
      tb.appendChild(item(t.id, reg + " · " + stamp(t.from) + " to " + stamp(t.to) + (t.route && t.route.length ? " · via " + t.route.join(", ") : "") + (t.note ? " · " + t.note : ""), [
        mini("Edit", function () { $("trip-was").value = t.id; $("trip-id").value = t.id; $("trip-vehicle").value = reg; $("trip-from").value = t.from.slice(0, 16); $("trip-to").value = t.to.slice(0, 16); $("trip-route").value = (t.route || []).join(", "); $("trip-note").value = t.note || ""; $("trip-id").focus(); }),
        mini("Remove", function () { guarded("DELETE", "api/trip?id=" + encodeURIComponent(t.id), undefined, "Removing trip " + t.id).then(function (r) { afterSave(r, "Removal"); }).catch(fail); })]));
    });
  };
  $("veh-form").addEventListener("submit", function (e) {
    e.preventDefault();
    guarded("PUT", "api/vehicle", { was: $("veh-was").value, reg: $("veh-reg").value, class: $("veh-class").value, tags: $("veh-tags").value, tagClass: $("veh-tagclass").value, note: $("veh-note").value }, "This truck")
      .then(function (r) { if (r) { $("veh-form").reset(); $("veh-was").value = ""; } afterSave(r, "Truck"); }).catch(fail);
  });
  $("veh-form").addEventListener("reset", function () { $("veh-was").value = ""; });
  $("trip-form").addEventListener("submit", function (e) {
    e.preventDefault();
    guarded("PUT", "api/trip", { was: $("trip-was").value, id: $("trip-id").value, vehicle: $("trip-vehicle").value, from: $("trip-from").value, to: $("trip-to").value, route: $("trip-route").value, note: $("trip-note").value }, "This trip")
      .then(function (r) { if (r) { $("trip-form").reset(); $("trip-was").value = ""; } afterSave(r, "Trip"); }).catch(fail);
  });
  $("trip-form").addEventListener("reset", function () { $("trip-was").value = ""; });
  // A trip's times depend on the truck: clear them when the truck changes.
  $("trip-vehicle").addEventListener("change", function () { if (!$("trip-was").value) { $("trip-from").value = ""; $("trip-to").value = ""; } });

  // ───────── plazas & fees ─────────
  var feeSeq = 0;
  function feeRow(f) {
    var n = ++feeSeq, id = function (k) { return "fee-" + k + "-" + n; };
    var row = h("div", { class: "fee-row" },
      h("div", { class: "field" }, h("label", { for: id("class"), text: "Class" }), h("input", { type: "text", id: id("class"), list: "class-list", value: f ? f.class : "", "data-k": "class" })),
      h("div", { class: "field" }, h("label", { for: id("from"), text: "Applies from" }), h("input", { type: "date", id: id("from"), value: f ? f.from.slice(0, 10) : "", "data-k": "from" })),
      h("div", { class: "field" }, h("label", { for: id("amount"), text: "Fee, ₹" }), h("input", { type: "text", id: id("amount"), inputmode: "decimal", value: f ? plainRupees(f.amount) : "", "data-k": "amount" })),
      h("div", { class: "field" }, h("label", { for: id("source"), text: "Where you read it" }), h("input", { type: "text", id: id("source"), value: f ? f.source : "", placeholder: "fee board photo, NHAI fee page…", "data-k": "source" })),
      h("label", { class: "tick", for: id("ok") }, h("input", { type: "checkbox", id: id("ok"), "data-k": "verified", checked: f && f.verified }), "checked"),
      h("button", { class: "mini", type: "button", text: "Remove", "aria-label": "Remove this fee row" }));
    row.querySelector("button").addEventListener("click", function () { row.remove(); });
    $("fee-rows").appendChild(row);
  }
  function editPlaza(p) {
    $("plaza-was").value = p ? p.name : ""; $("plaza-name").value = p ? p.name : ""; $("plaza-aliases").value = p ? (p.aliases || []).join(", ") : "";
    clear($("fee-rows"));
    if (p && p.fees.length) p.fees.forEach(feeRow); else feeRow(null);
  }
  function savePlaza(body, what) {
    return guarded("PUT", "api/plaza", body, what).then(function (r) { if (r) editPlaza(null); afterSave(r, "Plaza"); });
  }
  loaders.plazas = function () {
    if (!$("fee-rows").children.length) feeRow(null);
    var pb = clear($("plazas"));
    if (!state.plazas.length) pb.appendChild(h("p", { class: "empty", text: "No plazas yet. Plazas named on your statements but not on this list are shown above once a statement is imported." }));
    state.plazas.forEach(function (p) {
      var fees = h("ul", null, p.fees.length ? p.fees.slice().sort(function (a, b) { return a.class < b.class ? -1 : a.class > b.class ? 1 : a.from < b.from ? -1 : 1; }).map(function (f) {
        return h("li", { class: f.verified ? null : "check", text: f.class + ": " + rupees(f.amount) + " from " + f.from.slice(0, 10) + (f.source ? " · " + f.source : "") + (f.verified ? " · checked" : " · NOT checked") });
      }) : h("li", { class: "check", text: "No fees entered: tolls here cannot be checked" }));
      pb.appendChild(item(p.name, (p.aliases && p.aliases.length ? "also spelt " + p.aliases.join(", ") : ""), [
        mini("Edit", function () { editPlaza(p); $("plaza-name").focus(); }),
        mini("Remove", function () { guarded("DELETE", "api/plaza?name=" + encodeURIComponent(p.name), undefined, "Removing " + p.name).then(function (r) { afterSave(r, "Removal"); }).catch(fail); })], fees));
    });
    api("GET", "api/analysis?show=unmatched").then(function (a) {
      var box = clear($("unknown-plazas")), seen = {};
      a.rows.forEach(function (r) {
        if (r.plazaId || !r.plaza) return;
        var k = r.plaza.toUpperCase();
        if (!seen[k]) seen[k] = { name: r.plaza, n: 0, aka: r.plazaLookAlikes || [] };
        seen[k].n++;
      });
      var keys = Object.keys(seen);
      if (!keys.length) return;
      box.appendChild(h("h3", { class: "sub", text: "Plazas on your statements that are not on your list" }));
      keys.forEach(function (k) {
        var u = seen[k], btns = [mini("Add as a plaza", function () { editPlaza(null); $("plaza-name").value = u.name; $("plaza-name").focus(); })];
        u.aka.forEach(function (name) {
          btns.push(mini("Same as " + name, function () {
            var p = state.plazas.filter(function (x) { return x.name === name; })[0];
            savePlaza({ was: p.name, name: p.name, aliases: (p.aliases || []).concat([u.name]).join(", "), fees: p.fees.map(function (f) { return { class: f.class, from: f.from.slice(0, 10), amount: plainRupees(f.amount), source: f.source, verified: f.verified }; }) }, "Adding “" + u.name + "” as a spelling of " + name).catch(fail);
          }));
        });
        box.appendChild(item(u.name, u.n + " toll(s)" + (u.aka.length ? " · looks like " + u.aka.join(", ") : ""), btns));
      });
    }).catch(fail);
  };
  $("fee-add").addEventListener("click", function () { feeRow(null); });
  $("plaza-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var fees = Array.prototype.map.call($("fee-rows").children, function (row) {
      var g = function (k) { var el = row.querySelector('[data-k="' + k + '"]'); return k === "verified" ? el.checked : el.value; };
      return { class: g("class"), from: g("from"), amount: g("amount"), source: g("source"), verified: g("verified") };
    });
    savePlaza({ was: $("plaza-was").value, name: $("plaza-name").value, aliases: $("plaza-aliases").value, fees: fees }, "This plaza's fees").catch(fail);
  });
  $("plaza-reset").addEventListener("click", function (e) { e.preventDefault(); editPlaza(null); });

  // ───────── e-notices ─────────
  var stageChip = { "plain-fee": ["plain fee due", "warn"], "double-fee": ["2× now due", "bad"], "vahan": ["recorded in VAHAN", "bad"], "represented": ["representation pending", "warn"], "lapsed": ["claim lapsed", "ok"], "paid": ["paid", "ok"], "closed": ["upheld", "ok"], "withdrawn": ["withdrawn", ""] };
  loaders.notices = function () {
    api("GET", "api/notices").then(function (d) {
      var box = clear($("notices"));
      if (!d.clocks.length) { box.appendChild(h("p", { class: "empty", text: "No e-notices recorded." })); return; }
      box.appendChild(h("p", { class: "hint", text: "Worked out as of " + d.now + " (Indian time). Reload to bring the clocks up to date." }));
      d.clocks.slice().reverse().forEach(function (c) {
        var chip = stageChip[c.stage] || [c.stage, ""], btns = [], closed = ["paid", "closed", "withdrawn"].indexOf(c.stage) >= 0;
        var step = function (kind, label, fields, extra) {
          btns.push(mini(label, function () {
            openStep(label, "Notice " + (c.ref || "#" + c.id) + " for " + c.vehicle, fields, function (v) {
              return api("POST", "api/notice/step", { id: c.id, kind: kind, at: v.at, amount: v.amount || "", outcome: v.outcome || "", ref: v.ref || "", note: v.note || "" });
            });
            if (extra) extra();
          }));
        };
        var represented = c.steps.some(function (s) { return s.kind === "represented"; }), decided = c.steps.some(function (s) { return s.kind === "decided"; });
        if (!closed) {
          step("paid", "Paid…", ["at", "amount", "ref"], function () { $("step-amount").value = plainRupees(c.dueNow || c.fee); });
          if (!represented) step("represented", "Representation filed…", ["at", "ref", "note"]);
          if (represented && !decided) step("decided", "Decision…", ["at", "outcome", "note"]);
          step("withdrawn", "Withdraw (entered by mistake)…", ["at", "note"]);
        }
        var lines = [
          h("li", { text: "Issued " + stamp(c.issued) + (c.passed && c.passed.indexOf("0001") !== 0 ? " · passage " + stamp(c.passed) : "") + " · fee " + rupees(c.fee) + (c.demanded ? " · asked " + rupees(c.demanded) : "") }),
          h("li", { text: "Plain fee only if paid by " + c.plainUntil + " · representation by " + c.representUntil + " · VAHAN after " + c.vahanAfter + (c.decideBy ? " · decision due by " + c.decideBy : "") })
        ].concat(c.alerts.map(function (a) { return h("li", { class: a.level, text: a.text }); }))
          .concat(c.steps.map(function (s) { return h("li", { text: "You recorded: " + s.kind + " " + stamp(s.at) + (s.amount ? " " + rupees(s.amount) : "") + (s.outcome ? " (" + s.outcome + ")" : "") + (s.ref ? " ref " + s.ref : "") + (s.note ? " · " + s.note : "") }); }));
        box.appendChild(item(c.vehicle + (c.plaza ? " at " + c.plaza : ""), (c.ref ? "notice " + c.ref + " · " : "") + (c.stage === "paid" || c.stage === "closed" || c.stage === "withdrawn" || c.stage === "lapsed" ? "" : "due now " + rupees(c.dueNow)),
          [h("span", { class: "chip " + chip[1], text: chip[0] })].concat(btns), h("ul", null, lines)));
      });
    }).catch(fail);
  };
  $("notice-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "api/notice", { vehicle: $("n-vehicle").value, plaza: $("n-plaza").value, issued: $("n-issued").value, passed: $("n-passed").value, fee: $("n-fee").value, demanded: $("n-demanded").value, ref: $("n-ref").value })
      .then(function () { $("notice-form").reset(); flash("Notice recorded.", "ok"); refresh(); }).catch(fail);
  });

  // ───────── settings ─────────
  loaders.settings = function () {
    var s = state.settings;
    $("set-fleet").value = state.fleet || ""; $("set-dup").value = s.duplicateMinutes; $("set-rev").value = s.reversalDays;
    $("set-tol").value = plainRupees(s.tolerance); $("set-days").value = s.disputeDays ? s.disputeDays : "";
    $("set-upi").value = s.upiPercent; $("set-en").value = s.enoticePercent;
    var tb = clear($("rules").querySelector("tbody"));
    state.rules.forEach(function (r) {
      tb.appendChild(h("tr", null, h("td", { "data-label": "Rule", text: r.what }), h("td", { "data-label": "Figure", text: r.value }), h("td", { "data-label": "From", text: r.effective || "—" }),
        h("td", { "data-label": "Source" }, r.source ? h("a", { href: r.source, rel: "noreferrer", target: "_blank", text: r.checked }) : r.checked)));
    });
    var ib = clear($("imports"));
    if (!state.imports.length) ib.appendChild(h("p", { class: "empty", text: "Nothing imported yet." }));
    state.imports.slice().reverse().forEach(function (im) {
      ib.appendChild(item(im.file, stamp(im.at) + " · read " + im.read + ", added " + im.added + ", already held " + im.already + (im.removed ? " · REMOVED" : ""),
        im.removed || !im.added ? [] : [mini("Remove its lines", function () {
          guarded("POST", "api/import/remove?batch=" + im.batch, undefined, "Removing the " + im.added + " line(s) this import added").then(function (r) { afterSave(r, "Removal"); }).catch(fail);
        })]));
    });
  };
  $("set-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var n = function (id) { return parseInt($(id).value || "0", 10); };
    guarded("PUT", "api/settings", { fleet: $("set-fleet").value, duplicateMinutes: n("set-dup"), reversalDays: n("set-rev"), tolerance: $("set-tol").value, disputeDays: n("set-days"), upiPercent: n("set-upi"), enoticePercent: n("set-en") }, "These settings")
      .then(function (r) { afterSave(r, "Settings"); }).catch(fail);
  });

  refresh();
})();
