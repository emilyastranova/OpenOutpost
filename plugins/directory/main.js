// White and yellow pages. Anyone can add an entry. Whoever adds one owns
// it, through their account or a code, and the operator can change any.

var KINDS = [["person", "Person"], ["business", "Business"], ["service", "Public service"]];
var GROUPS = ["Food and farming", "Health", "Repairs and building", "Transport", "Power and radio", "Teaching and childcare", "Shops and trade", "Government", "Other"];
var FIELDS = { name: 80, group: 40, does: 200, phone: 60, place: 120, hours: 80 };
var MOST = 5000;
var e = outpost.escape, own = outpost.owner, T = outpost.t; // T is for the lists above

function all() { return outpost.storage.get("entries", []); }
function save(list) {
  list.sort(function (a, b) { return a.name.localeCompare(b.name); });
  outpost.storage.set("entries", list);
}
function kindName(k) { return KINDS.filter(function (x) { return x[0] === k; }).map(function (x) { return T(x[1]); })[0] || ""; }
function tidy(s, n) { return String(s || "").replace(/\s+/g, " ").trim().slice(0, n); }
function matches(i, q) {
  var text = [i.name, i.group, i.does, i.phone, i.place].join(" ").toLowerCase();
  return q.toLowerCase().split(/\s+/).every(function (w) { return text.indexOf(w) >= 0; });
}

function show(i, plain, req) {
  var phone = /^\+?[0-9][0-9 ().-]{2,20}$/.test(i.phone || "")
    ? '<a href="tel:' + e(i.phone.replace(/[^0-9+]/g, "")) + '">' + e(i.phone) + "</a>" : e(i.phone || "");
  return '<li class="item" id="' + e(i.id) + '"><strong>' + e(i.name) + "</strong> " +
    (i.confirmed ? '<span class="tag outpost">Confirmed by operator</span>' : '<span class="tag community">' + (own.guest(i) ? "Guest" : "Community") + "</span>") +
    (i.does ? "<p>" + e(i.does) + "</p>" : "") + (phone ? '<p class="detail">' + phone + "</p>" : "") +
    '<p class="meta">' + [e(kindName(i.kind)), e(T(i.group)), e(i.place), e(i.hours)].filter(Boolean).join(", ") + "</p>" +
    (plain || !own.possible(req, i) ? "" : '<p class="meta"><a href="' + e(outpost.url("/edit", { id: i.id })) + '" aria-label="Change ' + e(i.name) + '">Change</a></p>') + "</li>";
}

outpost.page("/", { title: "Directory", nav: true, offline: true }, function (req) {
  var q = tidy(req.query.q, 100), kind = req.query.kind || "", group = req.query.group || "", list = all();
  var found = list.filter(function (i) { return (!kind || i.kind === kind) && (!group || i.group === group) && (!q || matches(i, q)); });
  var html = "<h1>Directory</h1>";
  if (!req.download) {
    html += "<p>People, businesses and services nearby. Entries are written by the people in them, unless marked as confirmed.</p>" +
      '<form class="form filters"><label>Find a name, trade or place<input type="search" name="q" value="' + e(q) + '"></label>' +
      "<label>Kind<select name=\"kind\"><option value=\"\">All</option>" + KINDS.map(function (k) { return option(k[0], T(k[1]), kind); }).join("") + "</select></label>" +
      "<label>Category<select name=\"group\"><option value=\"\">All</option>" + GROUPS.map(function (g) { return option(g, T(g), group); }).join("") + "</select></label>" +
      '<button>Find</button></form><p><a class="button" href="' + e(outpost.url("/add")) + '">Add yourself or a business</a></p>';
  }
  if (!found.length) html += list.length ? "<p>No entries match that.</p>" : "<p>Nobody is listed yet.</p>";
  else html += "<h2>" + found.length + (found.length === 1 ? " entry" : " entries") + '</h2><ul class="list">' + found.map(function (i) { return show(i, req.download, req); }).join("") + "</ul>";
  // Only businesses and public services travel to other outposts, never people.
  var far = outpost.share.others().filter(function (o) { var i = o.data; return (!kind || i.kind === kind) && (!group || i.group === group) && (!q || matches(i, q)); });
  if (far.length) html += '<h2>Near other outposts</h2><ul class="list">' + far.slice(0, 200).map(function (o) {
    return '<li class="item"><strong>' + e(o.data.name) + "</strong>" + (o.data.does ? "<p>" + e(o.data.does) + "</p>" : "") + '<p class="meta">' + [o.data.phone, T(o.data.group || ""), o.data.place, o.data.hours].filter(Boolean).map(e).join(", ") + ". From " + e(o.from) + (o.trusted ? "" : ", not confirmed by the operator") + "</p></li>";
  }).join("") + "</ul>";
  return html;
});
outpost.share.provide(function () {
  return all().filter(function (i) { return i.kind !== "person" && !i.sample; }).map(function (i) { return { id: i.id, time: i.time || 0, data: { kind: i.kind, name: i.name, group: i.group, does: i.does, phone: i.phone, place: i.place, hours: i.hours } }; });
});

function option(v, t, now) { return '<option value="' + e(v) + '"' + (v === now ? " selected" : "") + ">" + e(t) + "</option>"; }
function input(label, name, v, hint) {
  return "<label>" + label + (hint ? ' <span class="hint">' + hint + "</span>" : "") + '<input name="' + name + '" maxlength="' + FIELDS[name] + '" value="' + e(v[name] || "") + '"' + (name === "name" ? " required" : "") + "></label>";
}
function fields(v) {
  return "<fieldset><legend>Kind</legend>" + KINDS.map(function (k) {
    return '<label class="radio"><input type="radio" name="kind" value="' + k[0] + '"' + ((v.kind || "person") === k[0] ? " checked" : "") + "> " + k[1] + "</label>";
  }).join("") + "</fieldset>" + input("Name", "name", v) +
    "<label>Category<select name=\"group\">" + GROUPS.map(function (g) { return option(g, T(g), v.group || "Other"); }).join("") + "</select></label>" +
    input("What you do or offer", "does", v, "optional") + input("Phone, radio channel or other way to reach you", "phone", v) +
    input("Place", "place", v, "optional, a street or area is enough") + input("Hours", "hours", v, "optional");
}
function read(form) {
  var out = {};
  Object.keys(FIELDS).forEach(function (k) { out[k] = tidy(form[k], FIELDS[k]); });
  out.kind = kindName(form.kind) ? form.kind : "person";
  if (GROUPS.indexOf(out.group) < 0) out.group = "Other";
  return out;
}
function wrong(v) {
  if (!v.name) return "Add a name.";
  if (!v.phone && !v.place) return "Add a way to reach you, or a place to find you.";
  return "";
}
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }

outpost.page("/add", { title: "Add to the directory" }, function (req) {
  var v = {}, error = "";
  if (req.method === "POST") {
    v = read(req.form); error = wrong(v);
    if (!error && !req.form.agree) error = "Tick the box to confirm this may be shown to everyone.";
    var list = all();
    if (!error && list.length >= MOST) error = "The directory is full. Ask the operator to clear out old entries.";
    if (!error) {
      var code = own.claim(req, v);
      v.id = outpost.token(); v.time = Date.now(); v.confirmed = req.operator;
      list.push(v); save(list);
      return "<h1>You are listed</h1>" + own.receipt(code, "or remove the entry") +
        '<p><a class="button" href="' + e(outpost.url("/")) + "#" + e(v.id) + '">See the entry</a></p>';
    }
  }
  return "<h1>Add to the directory</h1>" + alarm(error) + '<form method="post" class="form">' + fields(v) +
    '<label class="radio"><input type="checkbox" name="agree" value="1"> <span>Everyone on this network may see this. If it is about someone else, they have agreed.</span></label><button>Add to the directory</button></form>';
});

outpost.page("/edit", { title: "Change an entry" }, function (req) {
  var list = all(), id = req.query.id || "", at = -1, error = "";
  list.forEach(function (i, n) { if (i.id === id) at = n; });
  if (at < 0) return { status: 404, html: "<h1>Not listed</h1><p>That entry has been removed.</p>" };
  var old = list[at], v = old;
  if (req.method === "POST") {
    if (req.form.action === "owner") { error = own.save(req, old); if (!error) { save(list); return { redirect: "/edit?id=" + old.id }; } }
    else if (!own.may(req, old)) error = own.refusal(old);
    else if (req.form.action === "remove" && !own.controls(req, old)) error = "Only the person who added this can remove it.";
    else if (req.form.action === "remove") { list.splice(at, 1); save(list); return { redirect: "/" }; }
    if (req.form.action !== "owner") { v = read(req.form); error = error || wrong(v); }
    if (!error) {
      v.id = old.id; own.keep(old, v); v.time = Date.now();
      // What the operator confirmed is no longer what the entry says.
      v.confirmed = req.operator ? !!req.form.confirmed : false;
      list[at] = v; save(list);
      return { redirect: "/#" + v.id };
    }
  }
  if (!own.possible(req, old)) return { status: req.method === "POST" ? 403 : 200, html: "<h1>" + e(old.name) + "</h1>" + alarm(error) + own.only(old) };
  return "<h1>Change an entry</h1>" + alarm(error) + '<form method="post" class="form">' + fields(v) +
    (req.operator ? '<label class="radio"><input type="checkbox" name="confirmed" value="1"' + (old.confirmed ? " checked" : "") + "> <span>I have confirmed this entry</span></label>" : own.field(req, old)) +
    "<button>Save changes</button>" + (own.known(req, old) && !own.controls(req, old) ? "" : '<button name="action" value="remove" class="quiet">Remove the entry</button>') + "</form>" + own.settings(req, old);
});

// For other devices and apps: /x/directory/list
outpost.page("/list", {}, function () {
  return { json: { entries: all().map(own.open) } };
});

own.list(function (id) { return all().filter(function (i) { return i.owner === id; }).map(function (i) { return { title: i.name, path: "/edit?id=" + i.id, snippet: T(i.group) }; }); });
outpost.search.provide(function (q) {
  return all().filter(function (i) { return matches(i, q); }).slice(0, 10).map(function (i) {
    return { title: i.name, path: "/#" + i.id, snippet: [i.does, i.phone, i.place].filter(Boolean).join(", ") };
  });
});
outpost.news.provide(function () {
  function one(i, o) {
    return { id: o ? o.code + "~" + o.id : i.id, kind: "Directory", title: i.name, path: o ? "/" : "/#" + i.id, changed: o ? o.received : i.time || 0, by: o ? "" : i.owner, from: o ? o.from : "", trusted: !o || o.trusted, text: i.does || T(i.group || ""), html: "<p>" + [i.does, i.phone, i.place, i.hours].filter(Boolean).map(e).join("<br>") + "</p>" };
  }
  return all().map(function (i) { return one(i); }).concat(outpost.share.others().map(function (o) { return one(o.data, o); }));
});
