// Supplies: who holds what, kits and their contents, and requests.
//
// Stored under "items" (stock), "holders", "kits", "requests" and "log".
// Everything belongs to whoever added it, through their account or a code. What
// a holder has belongs to the holder. The owner can let anyone update the
// amounts, because a count that is easy to fix is more often right. Every
// change is written to the log.

var DAY = 86400000, MOST = { items: 3000, holders: 500, kits: 200, requests: 1000, log: 300 };
var CATS = ["Water", "Food", "Medical", "Warmth and shelter", "Power and light", "Fuel", "Tools and repair", "Radio", "Hygiene", "Children", "Animals", "Other"];
var HOLDERS = ["Household", "Business", "Clinic", "School", "Town store", "Team", "Outpost", "Other"];
var TERMS = [["ask", "Ask first"], ["free", "Free to anyone"], ["trade", "For trade"], ["emergency", "Emergencies only"]];
var URGENT = [["now", "Needed today"], ["soon", "Needed this week"], ["whenever", "Whenever possible"]];
var e = outpost.escape, own = outpost.owner, T = outpost.t; // T is for the lists above

// --- Data -----------------------------------------------------------------
function get(k) { return outpost.storage.get(k, []); }
function put(k, v) { outpost.storage.set(k, v); }
function by(list, id) { return list.filter(function (x) { return x.id === id; })[0]; }
function tidy(s, n) { return String(s || "").replace(/[ \t\r]+/g, " ").trim().slice(0, n); }
function number(s) { var n = parseFloat(String(s === undefined ? "" : s).replace(",", ".")); return isFinite(n) ? Math.max(0, Math.min(1e6, Math.round(n * 100) / 100)) : 0; }
function same(a, b) { return String(a || "").toLowerCase() === String(b || "").toLowerCase(); }
function pick(list, v, other) { return list.indexOf(v) >= 0 ? v : other; }
function named(list, v) { return (list.filter(function (x) { return x[0] === v; })[0] || list[0]).slice(1).map(T)[0]; }
function told(list) { return list.map(function (x) { return [x[0], T(x[1])]; }); }
function day(t) { return new Date(t).toISOString().slice(0, 10); }
function items() { // version 0.1 stored only a name, count and unit
  return get("items").map(function (i) { if (!i.id) i.id = "i" + outpost.hash(i.name.toLowerCase()).slice(0, 10); if (!i.cat) i.cat = "Other"; return i; });
}
function saveItems(l) { l.sort(function (a, b) { return a.name.localeCompare(b.name); }); put("items", l); }
function note(req, text) { var l = get("log"); l.unshift({ time: Date.now(), text: text + ", by " + (req.user ? req.user.name : req.operator ? "the operator" : "a guest") }); put("log", l.slice(0, MOST.log)); }
function holderName(id, holders) { var h = by(holders || get("holders"), id); return h ? h.name : "Shared"; }
function amount(n, unit) { return n + (unit ? " " + unit : ""); }
function low(i) { return i.low > 0 && i.count <= i.low; }
function dated(i) { return i.expires && i.expires < Date.now() + 30 * DAY; }
// lock is what decides who may change an item: its holder, or for shared stock
// the item itself.
function lock(i, holders) { return by(holders, i.holder) || i; }
function mayCount(req, x, field) { return !!x.open || own.may(req, x, field); }
function freely(req, x) { return !!x.open || own.known(req, x); } // without a code
function refuse(x) { return x.code ? "Enter the code for " + x.name + ", or ask them to do it." : "Only the people looking after " + x.name + " and the operator can change that."; }
function release(i) { ["owner", "helpers", "code", "staff", "open"].forEach(function (k) { delete i[k]; }); return i; }
function openField(x) { return '<label class="radio"><input type="checkbox" name="open" value="1"' + (x.open ? " checked" : "") + "> <span>Anyone may update the amounts</span></label>"; }
function left(r) { return Math.max(0, r.count - (r.pledges || []).reduce(function (s, p) { return s + p.count; }, 0)); }
function live(r) { return !r.closed && r.ends > Date.now(); }
function total(list, name) { return list.reduce(function (s, i) { return s + (same(i.name, name) ? i.count : 0); }, 0); }

// --- Pieces of pages --------------------------------------------------------
function tabs(now) {
  return '<p class="tabs">' + [["/", "Stock"], ["/requests", "Requests"], ["/kits", "Kits"], ["/holders", "Who holds it"], ["/log", "Changes"]].map(function (t) {
    return t[0] === now ? "<strong>" + t[1] + "</strong>" : '<a href="' + e(outpost.url(t[0])) + '">' + t[1] + "</a>";
  }).join(" ") + "</p>";
}
function link(path, text, q, cls) { return "<a" + (cls ? ' class="' + cls + '"' : "") + ' href="' + e(outpost.url(path, q)) + '">' + e(text) + "</a>"; }
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }
function input(label, name, v, o) {
  o = o || {};
  return "<label>" + label + (o.hint ? ' <span class="hint">' + o.hint + "</span>" : "") + '<input name="' + name + '" value="' + e(v === undefined || v === null ? "" : String(v)) + '"' +
    (o.type ? ' type="' + o.type + '"' : "") + (o.type === "number" ? ' min="0" step="any" inputmode="decimal"' : ' maxlength="' + (o.max || 80) + '"') + (o.list ? ' list="' + o.list + '"' : "") + (o.must ? " required" : "") + "></label>";
}
function select(label, name, list, now) {
  return "<label>" + label + '<select name="' + name + '">' + list.map(function (x) {
    var v = typeof x === "string" ? [x, T(x)] : x;
    return '<option value="' + e(v[0]) + '"' + (v[0] === now ? " selected" : "") + ">" + e(v[1]) + "</option>";
  }).join("") + "</select></label>";
}
function holderList(first) { return [["", first || "Shared, nobody in particular"]].concat(get("holders").map(function (h) { return [h.id, h.name + (h.place ? ", " + h.place : "")]; })); }
function names() {
  var seen = {}, l = [];
  items().forEach(function (i) { if (!seen[i.name.toLowerCase()]) { seen[i.name.toLowerCase()] = 1; l.push(i.name); } });
  return '<datalist id="names">' + l.map(function (n) { return '<option value="' + e(n) + '">'; }).join("") + "</datalist>";
}
function hidden(n, v) { return '<input type="hidden" name="' + n + '" value="' + e(v) + '">'; }
function tag(text, cls) { return ' <span class="tag ' + (cls || "community") + '">' + e(text) + "</span>"; }
function via(o) { return '<p class="meta">From ' + e(o.from) + (o.trusted ? "" : ", not confirmed by the operator") + ", as of " + day(o.time) + "</p>"; }
function gone(what) { return { status: 404, html: "<h1>Not here</h1><p>" + what + "</p><p>" + link("/", "Back to supplies") + "</p>" }; }

function stockRow(i, holders, plain, req) {
  var h = by(holders, i.holder);
  return '<tr id="' + e(i.id) + '"><td>' + (plain ? e(i.name) : link("/item", i.name, { id: i.id })) +
    (low(i) ? tag(i.count ? "Low" : "Out", "bad") : "") + (dated(i) ? tag(i.expires < Date.now() ? "Expired" : "Use by " + day(i.expires), "bad") : "") + "</td>" +
    "<td>" + e(amount(i.count, i.unit)) + "</td><td>" + (h ? (plain ? e(h.name) : link("/holder", h.name, { id: h.id })) : "Shared") + (i.terms ? '<br><span class="hint">' + e(named(TERMS, i.terms)) + "</span>" : "") + "</td>" +
    (plain ? "" : "<td>" + (!freely(req, lock(i, holders)) ? "" : '<form method="post" action="' + e(outpost.url("/")) + '">' + hidden("id", i.id) +
      '<button name="change" value="-1" aria-label="One less ' + e(i.name) + '">−</button> <button name="change" value="1" aria-label="One more ' + e(i.name) + '">+</button></form>') + "</td>") + "</tr>";
}
function stockTable(list, holders, plain, req) {
  return '<div class="scroll"><table><thead><tr><th>Item</th><th>Amount</th><th>Held by</th>' + (plain ? "" : "<th>Change</th>") + "</tr></thead><tbody>" +
    list.map(function (i) { return stockRow(i, holders, plain, req); }).join("") + "</tbody></table></div>";
}
function requestRow(r, plain) {
  var need = left(r);
  return '<li class="item" id="' + e(r.id) + '"><strong>' + (plain ? e(r.item) : link("/request", r.item, { id: r.id })) + "</strong>, " + e(amount(r.count, r.unit)) +
    tag(named(URGENT, r.when), r.when === "now" ? "bad" : "community") + (need ? "" : tag("All promised", "outpost")) +
    "<p>" + e((r.who || "Someone") + (own.guest(r) ? " (guest)" : "")) + (r.place ? ", " + e(r.place) : "") + (r.why ? ". " + e(r.why) : "") + "</p>" +
    (r.pledges && r.pledges.length ? "<p>" + e(amount(r.count - need, r.unit)) + " promised, " + e(amount(need, r.unit)) + " still needed</p>" : "") + "</li>";
}

// --- Stock ------------------------------------------------------------------
function readItem(form, old) {
  var i = old || {};
  i.name = tidy(form.name, 60); i.count = number(form.count); i.unit = tidy(form.unit, 20) || (form.unit === undefined ? i.unit || "" : "");
  ["low", "note", "expires", "cat", "holder", "terms"].forEach(function (k) {
    if (form[k] === undefined) return;
    if (k === "low") i.low = number(form.low);
    else if (k === "note") i.note = tidy(form.note, 300);
    else if (k === "cat") i.cat = pick(CATS, form.cat, "Other");
    else if (k === "holder") { if (!old) i.holder = by(get("holders"), form.holder) ? form.holder : ""; }
    else if (k === "terms") i.terms = named(TERMS, form.terms) && form.terms;
    else { var t = Date.parse(form.expires); i.expires = isNaN(t) ? 0 : t; }
  });
  i.cat = i.cat || "Other"; i.holder = i.holder || ""; i.time = Date.now();
  return i;
}
function itemFields(i) {
  return names() + input("Item", "name", i.name, { must: true, max: 60, list: "names" }) + '<div class="pair">' + input("Amount", "count", i.count === undefined ? 1 : i.count, { type: "number" }) +
    input("Unit", "unit", i.unit, { hint: "such as litres", max: 20 }) + "</div>" + select("Kind", "cat", CATS, i.cat || "Other") + (i.id ? "" : select("Held by", "holder", holderList(), i.holder || "")) + select("Who may have it", "terms", told(TERMS), i.terms || "ask") +
    '<div class="pair">' + input("Warn when down to", "low", i.low || "", { type: "number", hint: "optional" }) + input("Use by", "expires", i.expires ? day(i.expires) : "", { type: "date", hint: "optional" }) + "</div>" +
    input("Note", "note", i.note, { hint: "optional, such as where it is kept", max: 300 });
}

outpost.page("/", { title: "Supplies", nav: true, offline: true }, function (req) {
  var list = items(), holders = get("holders"), error = "";
  if (req.method === "POST") {
    var f = req.form, found = f.id ? by(list, f.id) : list.filter(function (i) { return same(i.name, tidy(f.name, 60)) && (i.holder || "") === (f.holder || ""); })[0];
    var h = by(holders, found ? found.holder : f.holder), key = h || found;
    if (key && !mayCount(req, key)) error = refuse(key);
    else if (f.change) {
      if (!found) error = "That item is no longer on the list.";
      else { found.count = Math.max(0, Math.round((found.count + (f.change === "1" ? 1 : -1)) * 100) / 100); found.time = Date.now(); }
    } else if (!tidy(f.name, 60)) error = "Give the item a name.";
    else if (found) {
      if (own.may(req, key)) readItem(f, found); else { found.count = number(f.count); found.time = Date.now(); }
      note(req, found.name + " set to " + amount(found.count, found.unit) + ", held by " + holderName(found.holder, holders));
    } else if (h && !own.may(req, h)) error = refuse(h);
    else if (list.length >= MOST.items) error = "The list is full.";
    else {
      var n = readItem(f), code = h ? "" : own.claim(req, n); n.id = outpost.token(); if (!h && f.open) n.open = true; list.push(n);
      note(req, amount(n.count, n.unit) + " of " + n.name + " added, held by " + holderName(n.holder, holders));
      if (code) { saveItems(list); return "<h1>" + e(n.name) + " is on the list</h1>" + own.receipt(code, "it") + "<p>" + link("/", "Back to supplies", null, "button") + "</p>"; }
    }
    if (!error) { saveItems(list); return { redirect: f.change ? "/#" + found.id : "/" }; }
  }

  var q = tidy(req.query.q, 60), cat = pick(CATS, req.query.cat, ""), who = req.query.holder || "";
  var shown = list.filter(function (i) { return (!q || (i.name + " " + (i.note || "")).toLowerCase().indexOf(q.toLowerCase()) >= 0) && (!cat || i.cat === cat) && (!who || i.holder === who); });
  var html = "<h1>Supplies</h1>" + (req.download ? "" : tabs("/")) + alarm(error);
  var open = get("requests").filter(function (r) { return live(r) && left(r) > 0; }), short = list.filter(function (i) { return low(i) || dated(i); });
  if (!q && !cat && !who) {
    var urgent = req.download ? open : open.filter(function (r) { return r.when === "now"; });
    if (urgent.length) html += "<h2>Needed" + (req.download ? "" : " today") + '</h2><ul class="list">' + urgent.map(function (r) { return requestRow(r, req.download); }).join("") + "</ul>";
    if (short.length) html += "<h2>Running low or out of date</h2>" + stockTable(short, holders, req.download, req);
  }
  if (!req.download) {
    html += '<form class="form filters"><label>Find<input type="search" name="q" value="' + e(q) + '"></label>' + select("Kind", "cat", [["", "All"]].concat(CATS), cat) + select("Held by", "holder", holderList("Anyone"), who) + "<button>Show</button></form>";
  }
  if (!shown.length) html += "<p>" + (list.length ? "Nothing matches that." : "Nothing listed yet.") + "</p>";
  CATS.forEach(function (c) {
    var some = shown.filter(function (i) { return i.cat === c; });
    if (some.length) html += "<h2>" + T(c) + "</h2>" + stockTable(some, holders, req.download, req);
  });
  var far = outpost.share.others().filter(function (o) { return o.data.type === "item" && (!q || o.data.name.toLowerCase().indexOf(q.toLowerCase()) >= 0) && (!cat || o.data.cat === cat) && !who; });
  if (far.length) html += "<h2>At other outposts</h2><ul class=\"list\">" + far.slice(0, 200).map(function (o) {
    return '<li class="item"><strong>' + e(o.data.name) + "</strong>, " + e(amount(o.data.count, o.data.unit)) + (o.data.holder ? ", held by " + e(o.data.holder) : "") + via(o) + "</li>";
  }).join("") + "</ul>";
  if (req.download) return html;
  return html + '<h2 id="add">Add an item or set its amount</h2><form method="post" action="' + e(outpost.url("/")) + '" class="form">' + itemFields({ holder: who, cat: cat || "Other" }) + openField({}) + (req.operator ? "" : input("Code", "code", "", { hint: "only for stock that is already someone’s, if you are not signed in as them", max: 40 })) + "<button>Save item</button></form>";
});

outpost.page("/item", { title: "Supplies" }, function (req) {
  var list = items(), holders = get("holders"), i = by(list, req.query.id || ""), error = "";
  if (!i) return gone("That item has been removed.");
  var h = by(holders, i.holder), key = h || i;
  if (req.method === "POST") {
    var f = req.form, was = amount(i.count, i.unit);
    if (f.action === "owner") { error = h ? "Choose helpers on the holder’s page." : own.save(req, i); if (!error) { saveItems(list); return { redirect: "/item?id=" + i.id }; } }
    else if (f.action === "count" ? !mayCount(req, key) : !own.may(req, key)) error = refuse(key);
    else if (f.action === "count") { i.count = number(f.count); i.time = Date.now(); note(req, i.name + " changed from " + was + " to " + amount(i.count, i.unit) + ", held by " + holderName(i.holder, holders)); saveItems(list); return { redirect: "/item?id=" + i.id }; }
    else if (f.action === "remove") { note(req, i.name + " taken off the list, held by " + holderName(i.holder, holders)); saveItems(list.filter(function (x) { return x !== i; })); return { redirect: "/" }; }
    else if (f.action === "move") {
      var n = Math.min(i.count, number(f.count)), to = f.to || "", target = by(holders, to);
      if (!n) error = "Say how much to move.";
      else if (to === (i.holder || "")) error = "It is already there.";
      else {
        var there = list.filter(function (x) { return same(x.name, i.name) && (x.holder || "") === to; })[0], code = "";
        if (target ? !mayCount(req, target, "tocode") : there && !mayCount(req, there, "tocode")) error = refuse(target || there);
      }
      if (!error) {
        if (!there) { there = JSON.parse(JSON.stringify(i)); there.id = outpost.token(); there.holder = to; there.count = 0; delete there.sample; release(there); if (!target) code = own.claim(req, there); list.push(there); }
        i.count = Math.round((i.count - n) * 100) / 100; there.count = Math.round((there.count + n) * 100) / 100; i.time = there.time = Date.now();
        note(req, amount(n, i.unit) + " of " + i.name + " moved from " + holderName(i.holder, holders) + " to " + holderName(to, holders)); saveItems(list);
        if (code) return "<h1>It is moved</h1>" + own.receipt(code, "the shared stock") + "<p>" + link("/item", "See it", { id: there.id }, "button") + "</p>";
        return { redirect: "/item?id=" + there.id };
      }
    } else if (!tidy(f.name, 60)) error = "Give the item a name.";
    else { readItem(f, i); if (!h) i.open = !!f.open; note(req, i.name + " changed from " + was + " to " + amount(i.count, i.unit) + ", held by " + holderName(i.holder, holders)); saveItems(list); return { redirect: "/item?id=" + i.id }; }
  }
  return "<p>" + link("/", "Supplies") + "</p><h1>" + e(i.name) + "</h1><p>" + e(amount(i.count, i.unit)) + ", held by " + e(holderName(i.holder, holders)) + (i.time ? ", counted " + day(i.time) : "") + "</p>" + (i.note ? "<p>" + e(i.note) + "</p>" : "") +
    (h && h.contact ? "<p>Contact: <strong>" + e(h.contact) + "</strong></p>" : "") + alarm(error) +
    (i.open || h && h.open ? '<h2>Update the amount</h2><form method="post" class="row">' + hidden("action", "count") + '<label>Amount<input name="count" type="number" min="0" step="any" value="' + e(String(i.count)) + '"></label><button>Save</button></form>' : "") +
    (!own.possible(req, key) ? (key.open ? "" : own.only(key, "the people looking after " + e(key.name))) :
    '<h2>Change it</h2><form method="post" class="form">' + itemFields(i) + (h ? "" : openField(i)) + own.field(req, key, "Code for " + e(key.name)) + '<button>Save</button><button name="action" value="remove" class="quiet" formnovalidate>Take it off the list</button></form>' +
    '<h2>Hand some over</h2><form method="post" class="form">' + hidden("action", "move") + input("Amount", "count", "", { type: "number", must: true }) + select("To", "to", holderList(), "") + own.field(req, key, "Code for " + e(key.name)) + (req.operator ? "" : input("Their code", "tocode", "", { hint: "if you do not look after theirs too", max: 40 })) + "<button>Move it</button></form>" + (h ? "" : own.settings(req, i)));
});

// --- Holders ----------------------------------------------------------------
outpost.page("/holders", { title: "Who holds it" }, function (req) {
  var l = get("holders"), stock = items(), f = req.form || {}, error = "";
  if (req.method === "POST") {
    var h = { id: outpost.token(), name: tidy(f.name, 80), kind: pick(HOLDERS, f.kind, "Other"), place: tidy(f.place, 120), contact: tidy(f.contact, 300), open: !!f.open, time: Date.now() };
    if (!h.name) error = "Give a name.";
    else if (l.some(function (x) { return same(x.name, h.name); })) error = "That name is already on the list.";
    else if (l.length >= MOST.holders) error = "The list is full.";
    else {
      var code = own.claim(req, h);
      l.push(h); l.sort(function (a, b) { return a.name.localeCompare(b.name); }); put("holders", l); note(req, h.name + " added as a holder");
      return "<h1>" + e(h.name) + " is on the list</h1>" + own.receipt(code, "these details and the stock") + "<p>" + link("/", "Add what they have", { holder: h.id }, "button") + "</p>";
    }
  }
  return "<h1>Who holds it</h1>" + tabs("/holders") + (l.length ? '<ul class="list">' + l.map(function (h) {
    var n = stock.filter(function (i) { return i.holder === h.id; }).length;
    return '<li class="item"><strong>' + link("/holder", h.name, { id: h.id }) + "</strong>" + (h.open ? tag("Anyone may update amounts") : "") + '<p class="meta">' + [e(T(h.kind)), e(h.place), n + (n === 1 ? " item" : " items")].filter(Boolean).join(", ") + "</p></li>";
  }).join("") + "</ul>" : "<p>Add the households, businesses and stores that keep supplies, so people know whom to ask.</p>") +
    "<h2>Add a holder</h2>" + alarm(error) + '<form method="post" class="form">' + holderFields(f) + '<p class="hint">Everyone on this network can see it. Leave out what should stay private.</p><button>Add</button></form>';
});
function holderFields(h) {
  return input("Name", "name", h.name, { must: true, hint: "a family, shop, clinic or team" }) + select("Kind", "kind", HOLDERS, h.kind) + input("Where", "place", h.place, { hint: "optional", max: 120 }) + input("How to reach them", "contact", h.contact, { hint: "optional", max: 300 }) +
    openField(h);
}
outpost.page("/holder", { title: "Who holds it" }, function (req) {
  var l = get("holders"), h = by(l, req.query.id || ""), error = "", stock = items();
  if (!h) return gone("That holder has been removed.");
  if (req.method === "POST") {
    var f = req.form;
    if (f.action === "owner") { error = own.save(req, h); if (!error) { put("holders", l); return { redirect: "/holder?id=" + h.id }; } }
    else if (!own.may(req, h)) error = refuse(h);
    else if (f.action === "remove" && !own.controls(req, h)) error = "Only the owner of this entry can remove it.";
    else if (f.action === "remove") {
      if (stock.some(function (i) { return i.holder === h.id; })) error = "Move or remove their items first.";
      else { put("holders", l.filter(function (x) { return x !== h; })); note(req, h.name + " removed as a holder"); return { redirect: "/holders" }; }
    } else if (!tidy(f.name, 80)) error = "Give a name.";
    else { h.name = tidy(f.name, 80); h.kind = pick(HOLDERS, f.kind, "Other"); h.place = tidy(f.place, 120); h.contact = tidy(f.contact, 300); h.open = !!f.open; delete h.locked; put("holders", l); return { redirect: "/holder?id=" + h.id }; }
  }
  var stock_ = stock.filter(function (i) { return i.holder === h.id; });
  return "<p>" + link("/holders", "Who holds it") + "</p><h1>" + e(h.name) + "</h1><p>" + [e(T(h.kind)), e(h.place), h.contact ? "Contact: <strong>" + e(h.contact) + "</strong>" : ""].filter(Boolean).join(", ") + "</p>" +
    (stock_.length ? stockTable(stock_, l, false, req) : "<p>Nothing listed yet.</p>") + "<p>" + link("/", "Add an item", { holder: h.id }, "button") + "</p>" + alarm(error) +
    (!own.possible(req, h) ? own.only(h, "the people looking after " + e(h.name)) : '<details><summary>Change these details</summary><form method="post" class="form">' + holderFields(h) + own.field(req, h) + '<button>Save</button><button name="action" value="remove" class="quiet">Remove</button></form></details>' + own.settings(req, h));
});

// --- Kits -------------------------------------------------------------------
// Contents are typed one per line, such as "2 litres water" or "Blanket".
function parseContents(text) {
  return String(text || "").split("\n").map(function (line) {
    var m = /^\s*[-*]?\s*(\d+(?:[.,]\d+)?)?\s*(?:x\s+)?(.+?)\s*$/.exec(line);
    if (!m) return null;
    var unit = "", name = m[2], u = /^(litres?|liters?|l|ml|kg|g|packs?|boxes|box|metres?|meters?|m|pairs?|tins?|cans?|rolls?|bottles?|days?)\s+(?:of\s+)?(.+)$/i.exec(name);
    if (m[1] && u) { unit = u[1]; name = u[2]; }
    return { need: m[1] ? number(m[1]) || 1 : 1, unit: unit, name: name.slice(0, 60) };
  }).filter(Boolean).slice(0, 60);
}
function writeContents(l) { return (l || []).map(function (c) { return c.need + (c.unit ? " " + c.unit : "") + " " + c.name; }).join("\n"); }
function canMake(k, stock) { return !k.contents.length ? 0 : Math.min.apply(null, k.contents.map(function (c) { return Math.floor(total(stock, c.name) / c.need); })); }
function kitFields(k) {
  return input("Name", "name", k.name, { must: true, hint: "such as Family of four, three days" }) + input("What it is for", "purpose", k.purpose, { max: 200, hint: "optional" }) +
    '<label>Contents, one per line <span class="hint">with an amount first, such as “12 litres drinking water”. Names that match the stock list are counted for you.</span><textarea name="contents" rows="9" required maxlength="4000">' + e(k.contents ? writeContents(k.contents) : "") + "</textarea></label>" +
    input("Ready to hand out", "ready", k.ready || 0, { type: "number", hint: "already packed" }) + select("Kept by", "holder", holderList(), k.holder || "");
}
function readKit(f, k) {
  k.name = tidy(f.name, 80); k.purpose = tidy(f.purpose, 200); k.contents = parseContents(f.contents); k.ready = Math.floor(number(f.ready)); k.holder = by(get("holders"), f.holder) ? f.holder : ""; k.time = Date.now();
  return !k.name ? "Give the kit a name." : !k.contents.length ? "List at least one thing in it." : "";
}
outpost.page("/kits", { title: "Kits", offline: true }, function (req) {
  var l = get("kits"), stock = items(), error = "", v = {};
  if (req.method === "POST") {
    error = readKit(req.form, v);
    if (!error && l.length >= MOST.kits) error = "The list is full.";
    if (!error) { var code = own.claim(req, v); v.id = outpost.token(); l.push(v); put("kits", l); note(req, "Kit “" + v.name + "” added"); if (code) return "<h1>" + e(v.name) + " is on the list</h1>" + own.receipt(code, "or pack the kit") + "<p>" + link("/kit", "See the kit", { id: v.id }, "button") + "</p>"; return { redirect: "/kit?id=" + v.id }; }
  }
  return "<h1>Kits</h1>" + (req.download ? "" : tabs("/kits")) + (l.length ? '<ul class="list">' + l.map(function (k) {
    return '<li class="item"><strong>' + (req.download ? e(k.name) : link("/kit", k.name, { id: k.id })) + "</strong>" + (k.ready ? tag(k.ready + " ready", "outpost") : tag("None packed", "bad")) + "<p>" + e(k.purpose) + "</p>" +
      (req.download ? "<ul>" + k.contents.map(function (c) { return "<li>" + e(amount(c.need, c.unit) + " " + c.name) + "</li>"; }).join("") + "</ul>" : '<p class="meta">' + k.contents.length + " things in it. Stock is enough for " + canMake(k, stock) + " more. Kept by " + e(holderName(k.holder)) + ".</p>") + "</li>";
  }).join("") + "</ul>" : "<p>A kit is a set of things that belong together, such as a first aid bag or three days of food for a family.</p>") +
    (req.download ? "" : "<h2>Describe a kit</h2>" + alarm(error) + '<form method="post" class="form">' + kitFields(v) + "<button>Save kit</button></form>");
});
outpost.page("/kit", { title: "Kits" }, function (req) {
  var l = get("kits"), k = by(l, req.query.id || ""), stock = items(), error = "";
  if (!k) return gone("That kit has been removed.");
  if (req.method === "POST") {
    var f = req.form, n = Math.max(1, Math.floor(number(f.n) || 1));
    if (f.action === "owner") error = own.save(req, k);
    else if (!own.may(req, k)) error = refuse(k);
    if (error) { /* nothing to do */ }
    else if (f.action === "owner") { put("kits", l); return { redirect: "/kit?id=" + k.id }; }
    else if (f.action === "remove") { put("kits", l.filter(function (x) { return x !== k; })); note(req, "Kit “" + k.name + "” removed"); return { redirect: "/kits" }; }
    else if (f.action === "pack") {
      // Only stock that whoever packs may change can be used up.
      var holders = get("holders"), open = stock.filter(function (i) { return freely(req, lock(i, holders)); }), can = canMake(k, open);
      if (can < n) error = can ? "There is only enough for " + can + ", counting the stock you may change." : "Something is missing, counting the stock you may change.";
      else {
        k.contents.forEach(function (c) { var need = c.need * n; open.forEach(function (i) { if (need > 0 && same(i.name, c.name)) { var t = Math.min(need, i.count); i.count = Math.round((i.count - t) * 100) / 100; i.time = Date.now(); need -= t; } }); });
        k.ready += n; put("kits", l); saveItems(stock); note(req, n + " × “" + k.name + "” packed from stock"); return { redirect: "/kit?id=" + k.id };
      }
    } else if (f.action === "give") {
      if (k.ready < n) error = "Only " + k.ready + " are ready.";
      else { k.ready -= n; put("kits", l); note(req, n + " × “" + k.name + "” handed out" + (tidy(f.to, 80) ? " to " + tidy(f.to, 80) : "")); return { redirect: "/kit?id=" + k.id }; }
    } else if (f.action === "ask") {
      var r = get("requests"), added = 0;
      k.contents.forEach(function (c) {
        var short = Math.round((c.need * n - total(stock, c.name)) * 100) / 100;
        if (short > 0 && r.length < MOST.requests && !r.some(function (x) { return live(x) && same(x.item, c.name) && x.kit === k.id; })) {
          r.push(own.keep(k, { id: outpost.token(), item: c.name, count: short, unit: c.unit, who: "Kit “" + k.name + "”", place: "", contact: "", why: "For " + n + (n === 1 ? " kit" : " kits"), when: "soon", kit: k.id, time: Date.now(), ends: Date.now() + 30 * DAY, pledges: [] })); added++;
        }
      });
      if (added) { put("requests", r); note(req, added + " requests made for “" + k.name + "”"); return { redirect: "/requests" }; }
      error = "Nothing is missing, or it has been asked for already.";
    } else { var copy = JSON.parse(JSON.stringify(k)); error = readKit(f, copy); if (!error) { l[l.indexOf(k)] = copy; put("kits", l); return { redirect: "/kit?id=" + k.id }; } }
  }
  function act(a, label, extra) { return '<form method="post" class="row">' + hidden("action", a) + '<label>How many<input name="n" type="number" min="1" value="1"></label>' + (extra || "") + own.field(req, k) + "<button>" + label + "</button></form>"; }
  return "<p>" + link("/kits", "Kits") + "</p><h1>" + e(k.name) + "</h1><p>" + e(k.purpose) + "</p><p><strong>" + k.ready + " ready</strong>, kept by " + e(holderName(k.holder)) + ". Stock is enough for " + canMake(k, stock) + " more.</p>" + alarm(error) +
    '<div class="scroll"><table><thead><tr><th>In the kit</th><th>Each needs</th><th>In stock</th></tr></thead><tbody>' + k.contents.map(function (c) {
      var t = total(stock, c.name);
      return "<tr><td>" + e(c.name) + "</td><td>" + e(amount(c.need, c.unit)) + "</td><td>" + t + (t < c.need ? tag("Short", "bad") : "") + "</td></tr>";
    }).join("") + "</tbody></table></div>" + (!own.possible(req, k) ? own.only(k) : "<h2>Pack or hand out</h2>" + act("pack", "Pack from stock") + act("give", "Hand out", '<label>To <span class="hint">optional</span><input name="to" maxlength="80"></label>') + act("ask", "Request what is missing") +
    '<details><summary>Change this kit</summary><form method="post" class="form">' + kitFields(k) + own.field(req, k) + '<button>Save</button><button name="action" value="remove" class="quiet">Remove the kit</button></form></details>' + own.settings(req, k));
});

// --- Requests ---------------------------------------------------------------
function requestFields(r) {
  return names() + input("What is needed", "item", r.item, { must: true, list: "names", max: 60 }) + '<div class="pair">' + input("Amount", "count", r.count || 1, { type: "number" }) + input("Unit", "unit", r.unit, { max: 20, hint: "optional" }) + "</div>" + select("When", "when", told(URGENT), r.when || "soon") +
    input("Who needs it", "who", r.who, { must: true }) + input("Where", "place", r.place, { hint: "optional", max: 120 }) + input("How to reach you", "contact", r.contact, { must: true, max: 300 }) + input("Why", "why", r.why, { hint: "optional", max: 200 });
}
function readRequest(f, r) {
  r.item = tidy(f.item, 60); r.count = number(f.count) || 1; r.unit = tidy(f.unit, 20); r.when = URGENT.some(function (u) { return u[0] === f.when; }) ? f.when : "soon";
  r.who = tidy(f.who, 80); r.place = tidy(f.place, 120); r.contact = tidy(f.contact, 300); r.why = tidy(f.why, 200);
  return !r.item ? "Say what is needed." : !r.who || !r.contact ? "Say who needs it and how to reach them." : "";
}
outpost.page("/requests", { title: "Supply requests", offline: true }, function (req) {
  var l = get("requests"), stock = items(), v = { item: req.query.item, who: req.user ? req.user.name : "", contact: req.user ? req.user.contact : "" }, error = "";
  if (req.method === "POST") {
    error = readRequest(req.form, v) || own.nameError(req, v.who);
    if (!error && l.length >= MOST.requests) { l = l.filter(live); if (l.length >= MOST.requests) error = "The list is full."; }
    if (!error) {
      var code = own.claim(req, v); v.id = outpost.token(); v.time = Date.now(); v.ends = v.time + (v.when === "now" ? 7 : 30) * DAY; v.pledges = [];
      l.push(v); put("requests", l); note(req, amount(v.count, v.unit) + " of " + v.item + " requested by " + v.who);
      return '<h1>Your request is up</h1>' + own.receipt(code, "or close the request") + "<p>" + link("/request", "See the request", { id: v.id }, "button") + "</p>";
    }
  }
  var rank = { now: 0, soon: 1, whenever: 2 }, open = l.filter(live).sort(function (a, b) { return (left(a) ? 0 : 1) - (left(b) ? 0 : 1) || rank[a.when] - rank[b.when] || a.time - b.time; });
  var far = outpost.share.others().filter(function (o) { return o.data.type === "request" && o.data.ends > Date.now(); });
  return "<h1>Supply requests</h1>" + (req.download ? "" : tabs("/requests")) + (open.length ? '<ul class="list">' + open.map(function (r) { return requestRow(r, req.download); }).join("") + "</ul>" : "<p>Nobody is asking for anything right now.</p>") +
    (far.length ? '<h2>From other outposts</h2><ul class="list">' + far.slice(0, 200).map(function (o) {
      var have = total(stock, o.data.item);
      return '<li class="item"><strong>' + e(o.data.item) + "</strong>, " + e(amount(o.data.left, o.data.unit)) + tag(named(URGENT, o.data.when), o.data.when === "now" ? "bad" : "community") + "<p>" + e([o.data.who, o.data.place, o.data.contact].filter(Boolean).join(", ")) + "</p>" + (have ? "<p>There are " + have + " here.</p>" : "") + via(o) + "</li>";
    }).join("") + "</ul>" : "") +
    (req.download ? "" : '<h2 id="ask">Ask for something</h2>' + alarm(error) + '<form method="post" class="form">' + requestFields(v) + '<p class="hint">Everyone on this network can see it, and it may be carried to other outposts.</p><button>Ask for it</button></form>');
});
function promised(req, p) { return !!(p && p.by && req.user && p.by === req.user.id); }
outpost.page("/request", { title: "Supply request" }, function (req) {
  var l = get("requests"), r = by(l, req.query.id || ""), error = "";
  if (!r) return gone("That request has been removed.");
  if (req.method === "POST") {
    var f = req.form;
    if (f.action === "promise") {
      var p = { who: req.user ? req.user.name : tidy(f.who, 80), contact: tidy(f.contact, 300), count: Math.min(number(f.count), left(r)), time: Date.now() };
      if (req.user) p.by = req.user.id; else error = own.nameError(req, p.who);
      if (error) { /* said below */ }
      else if (!p.who || !p.count) error = "Say who you are and how much you can give.";
      else { r.pledges = (r.pledges || []).concat([p]); put("requests", l); note(req, p.who + " promised " + amount(p.count, r.unit) + " of " + r.item + " to " + r.who); return { redirect: "/request?id=" + r.id }; }
    } else if (f.action === "owner") { error = own.save(req, r); if (!error) { put("requests", l); return { redirect: "/request?id=" + r.id }; } }
    else if (f.action === "drop" ? !own.may(req, r) && !promised(req, (r.pledges || [])[Number(f.n)]) : !own.may(req, r)) error = own.refusal(r);
    else if (f.action === "close") { r.closed = Date.now(); put("requests", l); note(req, "Request for " + r.item + " by " + r.who + " closed"); return { redirect: "/requests" }; }
    else if (f.action === "drop") { r.pledges = (r.pledges || []).filter(function (p, n) { return String(n) !== f.n; }); put("requests", l); return { redirect: "/request?id=" + r.id }; }
  }
  var have = items().filter(function (i) { return i.count > 0 && (i.name.toLowerCase().indexOf(r.item.toLowerCase()) >= 0 || r.item.toLowerCase().indexOf(i.name.toLowerCase()) >= 0); }), need = left(r);
  var code = own.field(req, r, "Code for this request"), can = own.possible(req, r);
  return "<p>" + link("/requests", "Requests") + "</p><h1>" + e(r.item) + ", " + e(amount(r.count, r.unit)) + "</h1>" + (r.closed ? "<p><strong>This request is closed.</strong></p>" : "") +
    "<p>" + e(named(URGENT, r.when)) + ". " + e(amount(need, r.unit)) + " still needed.</p><p>" + [e(r.who), e(r.place), r.contact ? "Contact: <strong>" + e(r.contact) + "</strong>" : ""].filter(Boolean).join("<br>") + "</p>" + (r.why ? "<p>" + e(r.why) + "</p>" : "") + '<p class="meta">Asked by ' + own.person(r, r.who) + ", " + day(r.time) + ", until " + day(r.ends) + "</p>" + alarm(error) +
    (have.length ? "<h2>Who has some</h2>" + stockTable(have, get("holders"), true) : "") +
    (r.pledges && r.pledges.length ? '<h2>Promised</h2><ul class="list">' + r.pledges.map(function (p, n) {
      return '<li class="item">' + e(amount(p.count, r.unit)) + " by <strong>" + e(p.who) + "</strong>" + (p.by ? "" : " (guest)") + (p.contact ? ", " + e(p.contact) : "") + ", " + day(p.time) +
        (r.closed || !can && !promised(req, p) ? "" : '<details><summary>Take this off</summary><form method="post" class="form">' + hidden("action", "drop") + hidden("n", String(n)) + (promised(req, p) ? "" : code) + "<button>It fell through</button></form></details>") + "</li>";
    }).join("") + "</ul>" : "") +
    (need && !r.closed ? '<h2>I can help</h2><form method="post" class="form">' + hidden("action", "promise") + input("How much", "count", need, { type: "number", must: true }) + (req.user ? '<p class="as">As <strong>' + e(req.user.name) + "</strong></p>" : input("Your name", "who", "", { must: true })) + input("How to reach you", "contact", "", { hint: "optional", max: 300 }) + "<button>Promise it</button></form>" : "") +
    (r.closed ? "" : !can ? own.only(r) : '<h2>Close the request</h2><form method="post" class="form">' + hidden("action", "close") + code + "<button>It has arrived, or is not needed</button></form>" + own.settings(req, r));
});

outpost.page("/log", { title: "Changes to supplies" }, function (req) {
  var l = get("log");
  return "<h1>Changes to supplies</h1>" + tabs("/log") + (l.length ? '<ul class="list">' + l.map(function (x) { return '<li class="item">' + e(x.text) + '<p class="meta">' + new Date(x.time).toISOString().slice(0, 16).replace("T", " ") + " UTC</p></li>"; }).join("") + "</ul>" : "<p>Nothing has changed yet.</p>");
});

// --- For other devices, search and other outposts ---------------------------
function open(o) { var r = own.open(o); if (r.pledges) r.pledges = r.pledges.map(function (p) { return { who: p.who, contact: p.contact, count: p.count, time: p.time }; }); return r; }
own.list(function (id) {
  function some(k, path, title, text) { return get(k).filter(function (x) { return x.owner === id; }).map(function (x) { return { title: x[title], path: path + "?id=" + x.id, snippet: text }; }); }
  return some("holders", "/holder", "name", "who holds it").concat(some("items", "/item", "name", "stock"), some("kits", "/kit", "name", "kit"), some("requests", "/request", "item", "request"));
});
outpost.page("/list", {}, function () {
  var h = get("holders");
  return { json: { items: items().map(function (i) { var o = open(i); o.holderName = i.holder ? holderName(i.holder, h) : ""; return o; }), holders: h.map(open), kits: get("kits").map(open), requests: get("requests").filter(live).map(open) } };
});
outpost.search.provide(function (query) {
  var q = query.toLowerCase(), h = get("holders");
  function hit(s) { return s.toLowerCase().indexOf(q) >= 0; }
  return items().filter(function (i) { return hit(i.name); }).map(function (i) { return { title: i.name, path: "/item?id=" + i.id, snippet: amount(i.count, i.unit) + " in stock, held by " + holderName(i.holder, h) }; })
    .concat(get("kits").filter(function (k) { return hit(k.name + " " + writeContents(k.contents)); }).map(function (k) { return { title: k.name, path: "/kit?id=" + k.id, snippet: "Kit, " + k.ready + " ready" }; }))
    .concat(get("requests").filter(function (r) { return live(r) && hit(r.item); }).map(function (r) { return { title: r.item + " needed", path: "/request?id=" + r.id, snippet: named(URGENT, r.when) + ", " + r.who }; })).slice(0, 12);
});
outpost.share.provide(function () {
  var h = get("holders"), out = [];
  items().forEach(function (i) { if (i.count > 0 && !i.sample) out.push({ id: "i-" + i.id, time: i.time || Date.now(), data: { type: "item", name: i.name, count: i.count, unit: i.unit, cat: i.cat, holder: i.holder ? holderName(i.holder, h) : "", terms: i.terms || "" } }); });
  get("requests").forEach(function (r) { if (live(r) && left(r) && !r.sample) out.push({ id: "r-" + r.id, time: r.time, data: { type: "request", item: r.item, left: left(r), unit: r.unit, when: r.when, who: r.who, place: r.place, contact: r.contact, ends: r.ends } }); });
  return out;
});
outpost.news.provide(function () { // requests only, as stock changes all day
  function one(r, o) {
    return { id: o ? o.code + "~" + o.id : r.id, kind: "Needed", title: r.item, path: o ? "/requests" : "/request?id=" + r.id, changed: o ? o.received : r.time, by: o ? "" : r.owner, from: o ? o.from : "", trusted: !o || o.trusted, text: [named(URGENT, r.when), r.who, r.place].filter(Boolean).join(", "),
      html: "<p>" + [named(URGENT, r.when), r.who, r.place, r.contact].filter(Boolean).map(e).join("<br>") + "</p>" };
  }
  return get("requests").filter(function (r) { return live(r) && left(r); }).map(function (r) { return one(r); }).concat(outpost.share.others().filter(function (o) { return o.data.type === "request" && o.data.ends > Date.now(); }).map(function (o) { return one(o.data, o); }));
});
