// Check-in. After a storm or a fire, people say that they are safe, or who
// they are looking for, and runners carry it to other outposts.
//
// Where someone is can put them in danger, so:
// - Everyone chooses who sees it. Nothing is chosen for them.
// - What can only be found by full name is never listed, searched, downloaded
//   or sent elsewhere. Whoever looks for that person is not told either. The
//   person is told who is looking, and decides.
// - Everything has an end, and is erased then, at other outposts too.

var KINDS = { safe: "Safe", help: "Needs help", looking: "Looking for" };
var TITLES = { safe: "I’m safe", help: "I need help", looking: "I’m looking for someone" };
var SEES = [["all", "Everyone, also at other outposts", "Runners take it along. Choose this if the people who miss you are elsewhere."],
  ["here", "Everyone at this outpost", ""],
  ["name", "Only someone who types my full name", "It is not on any list and stays at this outpost. Anyone who knows your name can find it."]];
var DAYS = [[3, "3 days"], [7, "1 week"], [14, "2 weeks"], [30, "1 month"]];
var FIELDS = { name: 80, by: 60, place: 120, contact: 120, note: 300 };
var MOST = 5000, SHOWN = 200, DAY = 86400000;
var e = outpost.escape, own = outpost.owner, T = outpost.t; // T is for the lists above

function tidy(s, n) { return String(s || "").replace(/\s+/g, " ").trim().slice(0, n); }
function words(s) { return String(s || "").toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/[’'.]/g, "").split(/[\s,\-]+/).filter(Boolean); }
function same(a, b) { return words(a).sort().join(" ") === words(b).sort().join(" "); }
function within(q, name) { var n = words(name), w = words(q); return w.length > 0 && w.every(function (x) { return n.indexOf(x) >= 0; }); }
function when(t) {
  var d = new Date(t), two = function (n) { return (n < 10 ? "0" : "") + n; };
  return d.getDate() + " " + ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][d.getMonth()] + " " + d.getFullYear() + ", " + two(d.getHours()) + ":" + two(d.getMinutes());
}
function save(list) { outpost.storage.set("entries", list); }
function all() {
  var list = outpost.storage.get("entries", []), now = Date.now(), left = list.filter(function (x) { return x.ends > now; });
  if (left.length < list.length) save(left);
  return left;
}
function byTime(a, b) { return b.changed - a.changed; }

// far is what other outposts sent, checked like anything a stranger typed.
function far() {
  var now = Date.now(), out = [];
  outpost.share.others().forEach(function (o) {
    var d = o.data || {}, x = { far: o, id: o.code + "~" + o.id, kind: d.kind, ends: +d.ends };
    if (!KINDS.hasOwnProperty(d.kind) || !(x.ends > now) || x.ends > now + 32 * DAY || typeof d.name !== "string" || !tidy(d.name, 80)) return;
    Object.keys(FIELDS).forEach(function (k) { x[k] = typeof d[k] === "string" ? tidy(d[k], FIELDS[k]) : ""; });
    x.note = typeof d.details === "string" ? tidy(d.details, FIELDS.note) : "";
    x.changed = Math.min(+d.changed || o.received, o.received); // their clock may run ahead
    out.push(x);
  });
  return out;
}
function listed() { return all().filter(function (x) { return x.see !== "name"; }); }
function writer(x, plain) { return x.far ? e(x.by || "Someone") : own.person(x, x.by, plain); }

function show(x, req, plain) {
  var tag = { safe: "signed", help: "bad", looking: "community" }[x.kind];
  // The address of one that is not listed is only for its writer.
  return '<li class="item"' + (x.see === "name" ? "" : ' id="' + e(x.id) + '" data-news="x:checkin:' + e(x.id) + '"') + "><strong>" + e(x.name) + '</strong> <span class="tag ' + tag + '">' + T(KINDS[x.kind]) + "</span>" +
    (x.note ? "<p>" + e(x.note) + "</p>" : "") + (x.place ? '<p class="detail">' + e(x.place) + "</p>" : "") + (x.contact ? '<p class="detail">Reach: ' + e(x.contact) + "</p>" : "") +
    '<p class="meta">' + when(x.changed) + ", written by " + writer(x, plain) + (x.far ? ". From " + e(x.far.from) + (x.far.trusted ? "" : ", not confirmed by the operator") : "") +
    (!plain && !x.far && own.possible(req, x) ? ' <a href="' + e(outpost.url("/entry", { id: x.id })) + '" aria-label="Change ' + e(x.name) + '">Change</a>' : "") + "</p></li>";
}
function group(title, list, req, plain, more) {
  if (!list.length) return "";
  return "<section><h2>" + title + "</h2>" + (more || "") + '<ul class="list">' + list.slice(0, SHOWN).map(function (x) { return show(x, req, plain); }).join("") + "</ul>" +
    (list.length > SHOWN ? "<p>Only the newest " + SHOWN + " of " + list.length + " are shown. Look the others up by name.</p>" : "") + "</section>";
}
function find(value) {
  return '<form method="post" action="' + e(outpost.url("/find")) + '" class="form"><label>Look someone up <span class="hint">their first and last name</span><input name="name" maxlength="80" required autocomplete="off" value="' + e(value || "") + '"></label><button class="quiet">Look up</button></form>';
}
function nobody() { return '<p class="hint">People write this themselves, and nobody checks it.</p>'; }

outpost.page("/", { title: "Check-in", nav: true, offline: true, keep: ["/add?kind=safe", "/add?kind=help", "/add?kind=looking"] }, function (req) {
  var mine = all(), html = "<h1>Check-in</h1>", plain = !!req.download;
  // What goes into a file can end up anywhere.
  var list = (plain ? mine.filter(function (x) { return x.see === "all"; }) : listed()).concat(far()).sort(byTime);
  function of(k) { return list.filter(function (x) { return x.kind === k; }); }
  if (!plain) {
    html += "<p>Tell people that you are safe, or say who you are looking for.</p>" +
      '<p class="row"><a class="button main" href="' + e(outpost.url("/add", { kind: "safe" })) + '">I’m safe</a> <a class="button" href="' + e(outpost.url("/add", { kind: "help" })) + '">I need help</a> <a class="button" href="' + e(outpost.url("/add", { kind: "looking" })) + '">I’m looking for someone</a></p>' + find();
    // This page is stored on devices, which others may use too.
    if (req.operator || req.user) html += '<p><a href="' + e(outpost.url("/unlisted")) + '">' + (req.operator ? "Check-ins that are only found by full name" : "Yours that are only found by full name") + "</a></p>";
  }
  if (!list.length) return html + "<p>Nobody is listed yet.</p>";
  return html + group("Need help", of("help"), req, plain) + group("Looking for", of("looking"), req, plain) + group("Safe", of("safe"), req, plain) + nobody();
});

outpost.page("/unlisted", { title: "Only found by full name" }, function (req) {
  var l = all().filter(function (x) { return x.see === "name" && own.possible(req, x); }).sort(byTime);
  return "<h1>Only found by full name</h1>" + (req.operator ? '<p class="notice">You see these because you are the operator. Do not pass them on.</p>' : "") + (l.length ? '<ul class="list">' + l.map(function (x) { return show(x, req); }).join("") + "</ul>" : "<p>None of these are yours. As a guest, use your code first.</p>");
});

// The name is sent in a form, so that it is not in addresses or histories.
outpost.page("/find", { title: "Look someone up" }, function (req) {
  if (req.method !== "POST") return { redirect: "/" };
  var q = tidy(req.form.name, 80), html = "<h1>Look someone up</h1>" + find(q), full = words(q).length > 1;
  if (!words(q).length) return html;
  var hits = listed().concat(far()).filter(function (x) { return within(q, x.name); });
  if (full) hits = hits.concat(all().filter(function (x) { return x.see === "name" && same(q, x.name); }));
  hits.sort(byTime);
  var html2 = group("Checked in", hits.filter(function (x) { return x.kind !== "looking"; }), req) + group("Others are looking too", hits.filter(function (x) { return x.kind === "looking"; }), req);
  return html + (html2 ? html2 + '<p class="hint">Others can have the same name.</p>' + nobody()
    : "<p>Nothing was found for “" + e(q) + "”. That does not mean something is wrong. Many people have not checked in, and news from elsewhere takes time.</p>") + (full ? "" : '<p class="hint">Type the first and last name to find people who are not on the list.</p>') +
    '<p><a class="button" href="' + e(outpost.url("/add", { kind: "looking", name: q })) + '">Say that you are looking for them</a></p>';
});

function input(label, name, v, hint, more) {
  return "<label>" + label + (hint ? ' <span class="hint">' + hint + "</span>" : "") + '<input name="' + name + '" maxlength="' + FIELDS[name] + '" value="' + e(v[name] || "") + '"' + (more || "") + "></label>";
}
function radio(name, value, label, on, hint) {
  return '<label class="radio"><input type="radio" name="' + name + '" value="' + value + '"' + (on ? " checked" : "") + " required> <span>" + label + (hint ? '<span class="hint">' + hint + "</span>" : "") + "</span></label>";
}
function fields(v) {
  var look = v.kind === "looking";
  return (look ? "" : v.id ? '<fieldset><legend>How are you?</legend>' + radio("kind", "safe", "Safe", v.kind === "safe") + radio("kind", "help", "I need help", v.kind === "help") + "</fieldset>" : "") +
    input(look ? "Who are you looking for?" : "Name", "name", v, look ? "first and last name" : "first and last name, as people know you", ' required autocomplete="' + (look ? "off" : "name") + '"') +
    (look ? input("How can they reach you?", "contact", v, "everyone who sees this can read it", " required") + input("Anything that helps", "note", v, "optional. Do not write where they live, or anything they would not want known.")
      : input(v.kind === "help" ? "What do you need?" : "A few words", "note", v, v.kind === "help" ? "" : "optional", v.kind === "help" ? " required" : "") +
        input("Where are you?", "place", v, "optional. An area or a shelter is enough. Do not say that a home is empty.") + input("How can people reach you?", "contact", v, "optional")) +
    "<fieldset><legend>Who may see this?</legend>" + SEES.filter(function (s) { return !look || s[0] !== "name"; }).map(function (s) { return radio("see", s[0], T(s[1]), v.see === s[0], look && s[0] === "all" ? "Runners take it along." : T(s[2])); }).join("") + '<p class="hint">The operator can see it in any case.</p></fieldset>' +
    '<label>Erase it after<select name="days">' + DAYS.map(function (d) { return '<option value="' + d[0] + '"' + (d[0] === (v.days || 7) ? " selected" : "") + ">" + T(d[1]) + "</option>"; }).join("") + "</select></label>";
}
function read(form, kind) {
  var v = { kind: kind === "looking" ? "looking" : form.kind === "help" || !form.kind && kind === "help" ? "help" : "safe" };
  Object.keys(FIELDS).forEach(function (k) { v[k] = tidy(form[k], FIELDS[k]); });
  if (v.kind === "looking") v.place = "";
  v.see = SEES.some(function (s) { return s[0] === form.see; }) ? form.see : "";
  v.days = DAYS.some(function (d) { return d[0] === +form.days; }) ? +form.days : 7;
  // It may have waited on a phone that was out of range.
  var now = Date.now(), t = +form.written;
  v.changed = t > now - 30 * DAY && t < now ? t : now;
  v.ends = v.changed + v.days * DAY;
  return v;
}
function wrong(v) {
  if (!words(v.name).length) return "Add a name.";
  if (v.kind === "looking" && !v.contact) return "Say how they can reach you.";
  if (v.kind === "help" && !v.note) return "Say what you need.";
  if (!v.see || v.kind === "looking" && v.see === "name") return "Choose who may see this.";
  if ((v.see === "name" || v.kind === "looking") && words(v.name).length < 2) return "Add the last name too, or it would be found by mistake or not at all.";
  if (v.ends <= Date.now()) return "This waited on your device for so long that it has ended. Write a new one.";
  return "";
}
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }
function urgent(v) { return v.kind === "help" ? '<p class="notice">This does not call anyone. If it is urgent, also tell someone near you.</p>' : ""; }
// seekers are the people looking for whoever checked in.
function seekers(v) { return v.kind === "looking" ? [] : listed().concat(far()).filter(function (x) { return x.kind === "looking" && x.id !== v.id && within(x.name, v.name); }).sort(byTime); }

outpost.page("/add", { title: "Check in" }, function (req) {
  var kind = KINDS.hasOwnProperty(req.query.kind) ? req.query.kind : "safe", v = { kind: kind, name: tidy(req.query.name, 80) }, error = "";
  if (kind !== "looking" && !v.name && req.user) v.name = req.user.name;
  if (req.method === "POST") {
    v = read(req.form, kind);
    var list = all(), once = tidy(req.form.once, 40), code = "", twin = once && list.filter(function (x) { return x.once === outpost.hash(once); })[0];
    if (twin) return { json: { ok: true, title: twin.name, url: outpost.url("/entry", { id: twin.id }), message: "It is here." } };
    error = wrong(v) || !req.user && own.nameError(req, v.by) || "";
    if (!error && !req.form.agree) error = "Tick the box first.";
    if (!error && list.length >= MOST) error = "The list is full. Tell the operator.";
    if (!error) {
      code = own.claim(req, v); v.id = outpost.token() + outpost.token().replace(/-/g, ""); if (once) v.once = outpost.hash(once);
      list.push(v); save(list);
      var n = seekers(v).length, to = outpost.url("/entry", { id: v.id });
      if (req.form.later) return { json: { ok: true, code: code, title: v.name, url: to, message: (v.kind === "looking" ? "It is posted." : "You are checked in.") + (n ? " Someone is looking for a person with this name." : "") } };
      return "<h1>" + (v.kind === "looking" ? "It is posted" : "You are checked in") + "</h1>" + urgent(v) + own.receipt(code, "or remove it") + sought(v, req) + '<p><a class="button" href="' + e(to) + '">See it</a></p>';
    }
    if (req.form.later) return { status: 400, json: { error: error.replace(/\.$/, "") } };
  }
  return "<h1>" + T(TITLES[kind]) + "</h1>" + alarm(error) + urgent(v) + '<form method="post" class="form" data-later="check-in">' + fields(v) +
    (req.user ? '<p class="as">Written by <strong>' + e(req.user.name) + "</strong></p>" : input("Your own name", "by", v, kind === "looking" ? "optional, but it helps them to know who is asking" : "only if you write this for someone else", ' data-remember="author"')) +
    '<label class="radio"><input type="checkbox" name="agree" value="1" required> <span>' + (kind === "looking" ? "I know this person, and they would not mind that I ask." : "This is about me, or they agreed to it. For a child, a parent agreed.") + "</span></label><button>" + (kind === "looking" ? "Post it" : "Check in") + "</button></form>" +
    '<p class="hint">Do not write here that someone is hurt or has died. Tell their family in person.</p>';
});

function sought(v, req) {
  var l = seekers(v);
  return l.length ? group("Someone is looking for a person with this name", l, req, true, '<p class="hint">They are not told that you checked in. It is up to you to answer.</p>') : "";
}

outpost.page("/entry", { title: "Check-in" }, function (req) {
  var list = all(), at = -1, error = "";
  list.forEach(function (x, n) { if (x.id === req.query.id) at = n; });
  if (at < 0) return { status: 404, html: "<h1>No longer here</h1><p>It has ended or was removed.</p>" };
  var old = list[at], v = old;
  if (req.method === "POST") {
    if (!own.controls(req, old)) error = own.refusal(old);
    else if (req.form.action === "remove") { list.splice(at, 1); save(list); return { redirect: "/" }; }
    else {
      v = read(req.form, old.kind); error = wrong(v); v.id = old.id;
      if (!error) { own.keep(old, v); v.by = old.by; v.once = old.once; list[at] = v; save(list); return { redirect: "/entry?id=" + v.id }; }
    }
  }
  var see = SEES.filter(function (s) { return s[0] === old.see; })[0][1], may = own.possible(req, old);
  var html = "<h1>" + (old.kind === "looking" ? "Looking for someone" : "Check-in") + "</h1>" + alarm(error) + '<ul class="list">' + show(old, req, true) + "</ul>";
  if (!may) return { status: error ? 403 : 200, html: html + own.only(old) };
  html += '<p class="meta">Seen by: ' + e(see === SEES[2][1] ? "only someone who types the full name" : T(see).toLowerCase()) + ". Erased on " + when(old.ends) + ".</p>" + sought(old, req);
  if (old.kind === "looking") {
    var hits = listed().concat(far()).filter(function (x) { return x.kind !== "looking" && within(old.name, x.name); }).sort(byTime);
    html += group("This may be them", hits, req, true);
  }
  return html + "<h2>Change it</h2>" + '<p class="hint">Saving also shows that this is your latest word.' + (old.see === "all" ? " Other outposts hear of changes when the next runner comes by." : "") + "</p>" +
    '<form method="post" class="form">' + fields(v) + own.field(req, old) + '<button>Save</button><button name="action" value="remove" class="quiet" formnovalidate>' + (old.kind === "looking" ? "I found them, remove it" : "Remove it now") + "</button></form>";
});

// For other devices and apps: /x/checkin/list
outpost.page("/list", {}, function () { return { json: { entries: listed().map(open) } }; });
function open(x) {
  return { id: x.id, kind: x.kind, title: x.name + ": " + T(KINDS[x.kind]).toLowerCase(), name: x.name, by: own.label(x, x.by), place: x.place, contact: x.contact, details: x.note, changed: x.changed, ends: x.ends };
}

outpost.share.provide(function () {
  return all().filter(function (x) { return x.see === "all"; }).map(function (x) {
    var d = open(x); delete d.id; d.title = (x.kind === "looking" ? "Looking for " : "") + x.name + (x.kind === "looking" ? "" : ": " + T(KINDS[x.kind]).toLowerCase());
    return { id: x.id, time: x.changed, until: x.ends, data: d };
  });
});
own.list(function (id) { return all().filter(function (x) { return x.owner === id; }).map(function (x) { return { title: x.name, path: "/entry?id=" + x.id, snippet: T(KINDS[x.kind]) }; }); });
outpost.search.provide(function (q) {
  return listed().concat(far()).filter(function (x) { return within(q, x.name); }).sort(byTime).slice(0, 10).map(function (x) {
    return { title: x.name, path: "/#" + x.id, snippet: T(KINDS[x.kind]) + ", " + when(x.changed) };
  });
});
// Only what someone could act on. A list of who is safe would be too much, and
// news is kept on everybody's device.
outpost.news.provide(function () {
  return listed().concat(far()).filter(function (x) { return x.kind !== "safe"; }).map(function (x) {
    return { id: x.id, kind: "Check-in", title: (x.kind === "looking" ? "Looking for " : "Needs help: ") + x.name, path: "/#" + x.id, changed: x.far ? x.far.received : x.changed, by: x.far ? "" : x.owner, from: x.far ? x.far.from : "", trusted: !x.far || x.far.trusted,
      text: [x.note, x.place].filter(Boolean).join(", "), html: "<p>" + [x.note, x.place, x.contact].filter(Boolean).map(e).join("<br>") + "</p>" };
  });
});
