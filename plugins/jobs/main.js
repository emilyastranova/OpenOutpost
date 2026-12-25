// Job board. Listings end by themselves, so the board stays current without
// anyone tidying it. Whoever posts one gets a code for changing it.

var FIELDS = { title: 100, details: 2000, pay: 100, place: 100, contact: 120, name: 60 };
var DAYS = [["7", "1 week"], ["30", "1 month"], ["90", "3 months"]];
var MOST = 2000, DAY = 86400000;
var e = outpost.escape;

function load() {
  // Ended listings are kept for a month in case the clock was wrong.
  return outpost.storage.get("jobs", []).filter(function (j) { return j.ends > Date.now() - 30 * DAY; });
}
function save(list) { outpost.storage.set("jobs", list); }
function open(j) { return !j.filled && j.ends > Date.now(); }
function tidy(s, n) { return String(s || "").replace(/[ \t\r]+/g, " ").trim().slice(0, n); }
function matches(j, q) {
  var text = [j.title, j.details, j.place, j.name].join(" ").toLowerCase();
  return q.toLowerCase().split(/\s+/).every(function (w) { return text.indexOf(w) >= 0; });
}
function day(t) { return new Date(t).toISOString().slice(0, 10); }

function show(j, plain) {
  var facts = [["Pay or trade", j.pay], ["Where", j.place], ["Contact", j.contact]].filter(function (f) { return f[1]; });
  return '<li class="item" id="' + e(j.id) + '"><strong>' + e(j.title) + "</strong>" + (j.filled ? ' <span class="tag bad">Filled</span>' : "") + outpost.markdown(j.details) +
    "<p>" + facts.map(function (f) { return f[0] + ": <strong>" + e(f[1]) + "</strong>"; }).join("<br>") + "</p>" +
    '<p class="meta">' + e(j.name || "Anonymous") + ", posted " + day(j.time) + ", until " + day(j.ends) + ' <span class="tag community">Community</span>' +
    (plain ? "" : ' <a href="' + e(outpost.url("/edit", { id: j.id })) + '" aria-label="Change ' + e(j.title) + '">Change</a>') + "</p></li>";
}

outpost.page("/", { title: "Jobs", nav: true, offline: true }, function (req) {
  var q = tidy(req.query.q, 100), html = "<h1>Jobs</h1>";
  var list = load().filter(function (j) { return j.ends > Date.now() && (!q || matches(j, q)); }).sort(function (a, b) { return (a.filled ? 1 : 0) - (b.filled ? 1 : 0) || b.time - a.time; });
  if (!req.download) {
    html += '<form class="search"><input type="search" name="q" aria-label="Search jobs" placeholder="Try carpentry or childcare" value="' + e(q) + '"><button>Search</button></form>' +
      '<p><a class="button" href="' + e(outpost.url("/add", { kind: "help" })) + '">I need someone</a> <a class="button" href="' + e(outpost.url("/add", { kind: "work" })) + '">I am looking for work</a></p>';
  }
  [["help", "Help wanted"], ["work", "Looking for work"]].forEach(function (k) {
    var some = list.filter(function (j) { return j.kind === k[0]; });
    html += "<h2>" + k[1] + "</h2>" + (some.length ? '<ul class="list">' + some.map(function (j) { return show(j, req.download); }).join("") + "</ul>" : "<p>Nothing listed" + (q ? " for that search" : "") + ".</p>");
  });
  var far = outpost.share.others().filter(function (o) { return o.data.ends > Date.now() && (!q || matches(o.data, q)); });
  if (far.length) html += '<h2>At other outposts</h2><ul class="list">' + far.slice(0, 200).map(function (o) { return away(o.data, o); }).join("") + "</ul>";
  return html;
});
function away(j, o) {
  return '<li class="item"><strong>' + e(j.title) + "</strong>, " + (j.kind === "work" ? "looking for work" : "help wanted") + outpost.markdown(j.details || "") + "<p>" + [j.pay, j.place, j.contact].filter(Boolean).map(e).join("<br>") + "</p>" +
    '<p class="meta">From ' + e(o.from) + (o.trusted ? "" : ", not confirmed by the operator") + ", until " + day(j.ends) + "</p></li>";
}
function plain(j) { var o = {}; Object.keys(j).forEach(function (k) { if (k !== "code" && k !== "sample") o[k] = j[k]; }); return o; }
outpost.share.provide(function () { return load().filter(function (j) { return open(j) && !j.sample; }).map(function (j) { return { id: j.id, time: j.time, data: plain(j) }; }); });

function input(label, name, v, hint) {
  return "<label>" + label + (hint ? ' <span class="hint">' + hint + "</span>" : "") + '<input name="' + name + '" maxlength="' + FIELDS[name] + '" value="' + e(v[name] || "") + '"' + (name === "title" || name === "contact" ? " required" : "") + "></label>";
}
function fields(v) {
  var help = v.kind !== "work";
  return '<input type="hidden" name="kind" value="' + (help ? "help" : "work") + '">' + input(help ? "What needs doing" : "What you can do", "title", v) +
    '<label>Details<textarea name="details" rows="5" maxlength="' + FIELDS.details + '">' + e(v.details || "") + "</textarea></label>" +
    input("Pay or trade", "pay", v, "optional") + input("Where", "place", v, "optional") + input("How to reach you", "contact", v) + input("Your name", "name", v, "optional");
}
function read(form) {
  var out = { kind: form.kind === "work" ? "work" : "help" };
  Object.keys(FIELDS).forEach(function (k) { out[k] = tidy(form[k], FIELDS[k]); });
  return out;
}
function wrong(v) { return !v.title ? "Say what the job is." : !v.contact ? "Add a way to reach you." : ""; }
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }
function until(form) { var d = DAYS.filter(function (x) { return x[0] === form.days; })[0]; return Date.now() + Number(d ? d[0] : 30) * DAY; }
function howLong(keep) {
  return "<label>Show it for<select name=\"days\">" + (keep ? '<option value="keep">Until ' + day(keep) + ", as now</option>" : "") +
    DAYS.map(function (d) { return '<option value="' + d[0] + '"' + (!keep && d[0] === "30" ? " selected" : "") + ">" + d[1] + "</option>"; }).join("") + "</select></label>";
}

outpost.page("/add", { title: "Add a job" }, function (req) {
  var v = { kind: req.query.kind }, error = "";
  if (req.method === "POST") {
    v = read(req.form); error = wrong(v);
    var list = load();
    if (!error && list.length >= MOST) error = "The board is full. Ask the operator to clear out old listings.";
    if (!error) {
      var code = outpost.token();
      v.id = outpost.token(); v.code = outpost.hash(code); v.time = Date.now(); v.ends = until(req.form);
      list.push(v); save(list);
      return "<h1>It is on the board</h1><p>Write down this code. You need it to change the listing or mark it as filled, and it is shown only once.</p>" +
        '<p class="code">' + code + '</p><p><a class="button" href="' + e(outpost.url("/")) + "#" + e(v.id) + '">See the listing</a></p>';
    }
  }
  return "<h1>" + (v.kind === "work" ? "Look for work" : "Find someone for a job") + "</h1>" + alarm(error) + '<form method="post" class="form">' + fields(v) + howLong() +
    '<p class="hint">Everyone on this network can see it, including how to reach you.</p><button>Put it on the board</button></form>';
});

outpost.page("/edit", { title: "Change a listing" }, function (req) {
  var list = load(), id = req.query.id || "", at = -1, error = "";
  list.forEach(function (j, n) { if (j.id === id) at = n; });
  if (at < 0) return { status: 404, html: "<h1>Not on the board</h1><p>That listing has ended or been removed.</p>" };
  var old = list[at], v = old;
  if (req.method === "POST") {
    if (!req.operator && outpost.hash(tidy(req.form.code, 40).toLowerCase()) !== old.code) error = "That code does not belong to this listing.";
    else if (req.form.action === "remove") { list.splice(at, 1); save(list); return { redirect: "/" }; }
    v = read(req.form); error = error || wrong(v);
    if (!error) {
      v.id = old.id; v.code = old.code; v.time = old.time; v.filled = !!req.form.filled; if (old.sample) v.sample = true;
      v.ends = req.form.days === "keep" ? old.ends : until(req.form);
      list[at] = v; save(list);
      return { redirect: "/#" + v.id };
    }
  }
  return "<h1>Change a listing</h1>" + alarm(error) + '<form method="post" class="form">' + fields(v) + howLong(old.ends) +
    '<label class="radio"><input type="checkbox" name="filled" value="1"' + (v.filled ? " checked" : "") + "> <span>This has been filled</span></label>" +
    (req.operator ? "" : '<label>Code <span class="hint">you got it when you added the listing. If it is lost, ask the operator.</span><input name="code" maxlength="40" autocomplete="off" required></label>') +
    '<button>Save changes</button><button name="action" value="remove" class="quiet">Remove the listing</button></form>';
});

// For other devices and apps: /x/jobs/list
outpost.page("/list", {}, function () {
  return { json: { jobs: load().filter(open).map(function (j) { var o = {}; Object.keys(j).forEach(function (k) { if (k !== "code") o[k] = j[k]; }); return o; }) } };
});

outpost.search.provide(function (q) {
  return load().filter(function (j) { return open(j) && matches(j, q); }).slice(0, 10).map(function (j) {
    return { title: j.title, path: "/#" + j.id, snippet: [j.kind === "work" ? "Looking for work" : "Help wanted", j.pay, j.place].filter(Boolean).join(", ") };
  });
});
