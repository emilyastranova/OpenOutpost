// Market: things to sell, trade, lend or give away, and things people want.
// Whoever posts a listing owns it, through their account or a code.

var KINDS = [["sell", "For sale", "I am selling"], ["trade", "To trade", "I want to trade"], ["free", "Free to take", "I am giving away"], ["lend", "To borrow", "I can lend"], ["want", "Wanted", "I am looking for"]];
var CATS = ["Food and plants", "Animals", "Tools", "Building materials", "Clothing", "Home and furniture", "Children", "Books and games", "Power and electronics", "Transport", "Medical", "Other"];
var STATE = [["open", "Available"], ["held", "Set aside for someone"], ["done", "Gone"]];
var DAYS = [["7", "1 week"], ["30", "1 month"], ["90", "3 months"]];
var FIELDS = { title: 100, details: 2000, price: 100, swap: 160, amount: 60, place: 100, contact: 300, name: 60 };
var MOST = 3000, DAY = 86400000, e = outpost.escape, own = outpost.owner, T = outpost.t; // T is for the lists above

function load() { return outpost.storage.get("listings", []).filter(function (x) { return x.ends > Date.now() - 30 * DAY; }); }
function save(l) { outpost.storage.set("listings", l); }
function live(x) { return x.ends > Date.now() && x.state !== "done"; }
function tidy(s, n) { return String(s || "").replace(/[ \t\r]+/g, " ").trim().slice(0, n); }
function named(l, v) { return (l.filter(function (x) { return x[0] === v; })[0] || l[0]).slice(1).map(T)[0]; }
function day(t) { return new Date(t).toISOString().slice(0, 10); }
function text(x) { return [x.title, x.details, x.swap, x.cat, x.place].join(" ").toLowerCase(); }
function matches(x, q) { var t = text(x); return q.toLowerCase().split(/\s+/).every(function (w) { return t.indexOf(w) >= 0; }); }
function words(s) { return String(s || "").toLowerCase().split(/[^a-z0-9\u00c0-\uffff]+/).filter(function (w) { return w.length > 3 && ["with", "have", "some", "good", "from", "that", "this", "want", "need", "looking", "used"].indexOf(w) < 0; }).map(function (w) { return w.replace(/(es|s)$/, ""); }); }

// Finds the other half of a deal: what I offer that they want, or the reverse.
function fits(x, list) {
  var have = words(x.title), want = words(x.kind === "want" ? x.title : x.swap);
  return list.filter(function (y) {
    if (y.id === x.id || !live(y)) return false;
    var theirs = words(y.title), wish = words(y.kind === "want" ? y.title : y.swap);
    var theyWant = x.kind !== "want" && have.some(function (w) { return wish.indexOf(w) >= 0; });
    var iWant = y.kind !== "want" && want.some(function (w) { return theirs.indexOf(w) >= 0; });
    return theyWant || iWant;
  }).slice(0, 6);
}

function facts(x) {
  return [[x.kind === "want" ? "Offering" : "Price", x.price], ["Would swap for", x.kind === "want" ? "" : x.swap], ["How much", x.amount], ["Where", x.place], ["Contact", x.contact]].filter(function (f) { return f[1]; })
    .map(function (f) { return f[0] + ": <strong>" + e(f[1]) + "</strong>"; }).join("<br>");
}
function show(x, plain, from) {
  return '<li class="item"' + (from ? "" : ' id="' + e(x.id) + '"') + "><strong>" + (plain || from ? e(x.title) : '<a href="' + e(outpost.url("/listing", { id: x.id })) + '">' + e(x.title) + "</a>") + '</strong> <span class="tag community">' + named(KINDS, x.kind) + "</span>" +
    (x.state === "held" ? ' <span class="tag bad">Set aside</span>' : "") + (plain || from ? outpost.markdown(x.details || "", from ? from.code : "") : "") + "<p>" + facts(x) + "</p>" +
    '<p class="meta">' + (from ? e(x.name || "Anonymous") : own.person(x, x.name, plain)) + ", " + e(T(x.cat)) + ", until " + day(x.ends) + (from ? ". From " + e(from.from) + (from.trusted ? "" : ", not confirmed by the operator") : "") + "</p></li>";
}
function option(v, t, now) { return '<option value="' + e(v) + '"' + (v === now ? " selected" : "") + ">" + e(t) + "</option>"; }

outpost.page("/", { title: "Market", nav: true, offline: true }, function (req) {
  var q = tidy(req.query.q, 100), kind = req.query.kind || "", cat = req.query.cat || "";
  function ok(x) { return live(x) && (!kind || x.kind === kind) && (!cat || x.cat === cat) && (!q || matches(x, q)); }
  var list = load().filter(ok).sort(function (a, b) { return b.time - a.time; }), far = outpost.share.others().filter(function (o) { return ok(o.data); });
  var html = "<h1>Market</h1>";
  if (!req.download) {
    html += '<p>' + KINDS.map(function (k) { return '<a class="button" href="' + e(outpost.url("/add", { kind: k[0] })) + '">' + T(k[2]) + "</a>"; }).join(" ") + "</p>" +
      '<form class="form filters"><label>Find<input type="search" name="q" value="' + e(q) + '"></label><label>Show<select name="kind">' + option("", "Everything", kind) + KINDS.map(function (k) { return option(k[0], T(k[1]), kind); }).join("") + "</select></label>" +
      '<label>Category<select name="cat">' + option("", "All", cat) + CATS.map(function (c) { return option(c, T(c), cat); }).join("") + "</select></label><button>Show</button></form>";
  }
  html += list.length ? '<ul class="list">' + list.map(function (x) { return show(x, req.download); }).join("") + "</ul>" : "<p>Nothing listed" + (q || kind || cat ? " that matches" : " yet") + ".</p>";
  if (far.length) html += '<h2>At other outposts</h2><ul class="list">' + far.slice(0, 200).map(function (o) { return show(o.data, req.download, o); }).join("") + "</ul>";
  return html;
});

function input(label, name, v, hint) {
  return "<label>" + label + (hint ? ' <span class="hint">' + hint + "</span>" : "") + '<input name="' + name + '" maxlength="' + FIELDS[name] + '" value="' + e(v[name] || "") + '"' + (name === "title" || name === "contact" ? " required" : "") + "></label>";
}
function fields(req, v, keep) {
  var want = v.kind === "want";
  return '<label>Listing<select name="kind">' + KINDS.map(function (k) { return option(k[0], T(k[2]), v.kind); }).join("") + "</select></label>" + input(want ? "What you are looking for" : "What it is", "title", v) +
    '<label>Category<select name="cat">' + CATS.map(function (c) { return option(c, T(c), v.cat || "Other"); }).join("") + "</select></label>" +
    '<label>Details <span class="hint">optional, such as its condition</span><textarea name="details" data-md rows="4" maxlength="' + FIELDS.details + '">' + e(v.details || "") + "</textarea></label>" + outpost.markdownHelp +
    input(want ? "What you can pay or give" : "Price", "price", v, "optional") + (want ? "" : input("What you would swap it for", "swap", v, "optional. People offering that are shown to you.")) + input("How much or how many", "amount", v, "optional") + input("Where", "place", v, "optional") + input("How to reach you", "contact", v) + who(req, v) +
    '<label>Show it for<select name="days">' + (keep ? option("keep", "Until " + day(keep) + ", as now", "keep") : "") + DAYS.map(function (d) { return option(d[0], T(d[1]), keep ? "" : "30"); }).join("") + "</select></label>";
}
// Someone signed in posts under their own name. An entry keeps the name it has.
function who(req, v) { return v.owner ? "" : req.user && !v.id ? '<p class="as">Posting as <strong>' + e(req.user.name) + "</strong></p>" : input("Your name", "name", v, "optional"); }
function read(f) {
  var x = { kind: KINDS.some(function (k) { return k[0] === f.kind; }) ? f.kind : "sell", cat: CATS.indexOf(f.cat) >= 0 ? f.cat : "Other" };
  Object.keys(FIELDS).forEach(function (k) { x[k] = tidy(f[k], FIELDS[k]); });
  return x;
}
function wrong(x) { return !x.title ? "Say what it is." : !x.contact ? "Add a way to reach you." : ""; }
function until(f) { return Date.now() + (f.days === "7" ? 7 : f.days === "90" ? 90 : 30) * DAY; }
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }
function pairs(x, l) { var f = fits(x, l); return f.length ? '<h2>This might fit</h2><ul class="list">' + f.map(function (y) { return show(y); }).join("") + "</ul>" : ""; }

outpost.page("/add", { title: "Add a listing" }, function (req) {
  var v = { kind: req.query.kind, contact: req.user ? req.user.contact : "" }, error = "";
  if (req.method === "POST") {
    v = read(req.form); if (req.user) v.name = req.user.name; error = wrong(v) || own.nameError(req, v.name); var l = load();
    if (!error && l.length >= MOST) { l = l.filter(live); if (l.length >= MOST) error = "The market is full. Ask the operator to clear out old listings."; }
    if (!error) {
      var code = own.claim(req, v); v.id = outpost.token(); v.time = Date.now(); v.ends = until(req.form); v.state = "open"; l.push(v); save(l);
      return '<h1>It is in the market</h1>' + own.receipt(code, "the listing or mark it as gone") + '<p><a class="button" href="' + e(outpost.url("/listing", { id: v.id })) + '">See the listing</a></p>' + pairs(v, l);
    }
  }
  return "<h1>Add a listing</h1>" + alarm(error) + '<form method="post" class="form">' + fields(req, v) + '<p class="hint">Everyone on this network can see it, including how to reach you, and it may be carried to other outposts.</p><button>Put it in the market</button></form>';
});

outpost.page("/listing", { title: "Market" }, function (req) {
  var l = load(), id = req.query.id || "", x = l.filter(function (y) { return y.id === id; })[0], error = "", v = x;
  if (!x) return { status: 404, html: "<h1>Not in the market</h1><p>That listing has ended or been removed.</p>" };
  if (req.method === "POST") {
    var f = req.form;
    if (f.action === "owner") { error = own.save(req, x); if (!error) { save(l); return { redirect: "/listing?id=" + x.id }; } }
    else if (!own.may(req, x)) error = own.refusal(x);
    else if (f.action === "remove" && !own.controls(req, x)) error = "Only the person who added this can remove it.";
    else if (f.action === "remove") { save(l.filter(function (y) { return y !== x; })); return { redirect: "/" }; }
    if (f.action !== "owner") { v = read(f); if (x.owner) v.name = x.name; error = error || wrong(v) || (v.name === x.name ? "" : own.nameError(req, v.name)); }
    if (!error) {
      v.id = x.id; own.keep(x, v); v.time = x.time; v.ends = f.days === "keep" ? x.ends : until(f); v.state = STATE.some(function (s) { return s[0] === f.state; }) ? f.state : "open";
      l[l.indexOf(x)] = v; save(l); return { redirect: "/listing?id=" + v.id };
    }
  }
  return '<p><a href="' + e(outpost.url("/")) + '">Market</a></p><h1>' + e(x.title) + '</h1><p><span class="tag community">' + named(KINDS, x.kind) + "</span> " + named(STATE, x.state) + "</p>" + outpost.markdown(x.details || "") + "<p>" + facts(x) + '</p><p class="meta">' + own.person(x, x.name) + ", " + e(T(x.cat)) + ", posted " + day(x.time) + ", until " + day(x.ends) + "</p>" +
    alarm(error) + (own.possible(req, x) ? "<details" + (error ? " open" : "") + '><summary>Change this listing</summary><form method="post" class="form"><label>Is it still there?<select name="state">' + STATE.map(function (s) { return option(s[0], T(s[1]), v.state || "open"); }).join("") + "</select></label>" + fields(req, own.keep(x, v), x.ends) +
    own.field(req, x) + "<button>Save changes</button>" + (own.known(req, x) && !own.controls(req, x) ? "" : '<button name="action" value="remove" class="quiet">Remove the listing</button>') + "</form></details>" + own.settings(req, x) : own.only(x)) + pairs(x, l);
});

function open(x) { var o = own.open(x); if (x.owner) o.name = own.label(x, x.name); o.guest = own.guest(x); return o; }
own.list(function (id) { return load().filter(function (x) { return x.owner === id; }).map(function (x) { return { title: x.title, path: "/listing?id=" + x.id, snippet: named(STATE, x.state) + ", until " + day(x.ends) }; }); });
// For other devices and apps: /x/market/list
outpost.page("/list", {}, function () { return { json: { listings: load().filter(live).map(open) } }; });
outpost.search.provide(function (q) {
  return load().filter(function (x) { return live(x) && matches(x, q); }).slice(0, 10).map(function (x) { return { title: x.title, path: "/listing?id=" + x.id, snippet: [named(KINDS, x.kind), x.price, x.place].filter(Boolean).join(", ") }; });
});
outpost.share.provide(function () { return load().filter(function (x) { return live(x) && !x.sample; }).map(function (x) { return { id: x.id, time: x.time, data: open(x) }; }); });
outpost.news.provide(function () {
  function one(x, o) {
    return { id: o ? o.code + "~" + o.id : x.id, kind: "Market", title: x.title, path: o ? "/" : "/listing?id=" + x.id, changed: o ? o.received : x.time, by: o ? "" : x.owner, from: o ? o.from : "", trusted: !o || o.trusted, text: [named(KINDS, x.kind), x.price, x.place].filter(Boolean).join(", "), html: "<p>" + named(KINDS, x.kind) + "</p>" + outpost.markdown(x.details || "", o ? o.code : "") + "<p>" + facts(x) + "</p>" };
  }
  return load().filter(live).map(function (x) { return one(x); }).concat(outpost.share.others().filter(function (o) { return live(o.data); }).map(function (o) { return one(o.data, o); }));
});
