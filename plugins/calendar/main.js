// Calendar. Times are kept as they would be written on a poster, without a
// time zone, so 18:00 at the town hall stays 18:00 wherever it is read.
// Inside, a day or moment is a number of milliseconds counted as if the clock
// on the wall were UTC, which keeps daylight saving out of the sums.

var FIELDS = { title: 100, details: 4000, place: 160, host: 100, contact: 300, cost: 100, bring: 200, name: 60 };
var CATS = ["Gathering", "Meeting", "Class", "Volunteering", "Market", "Health", "Sport", "Other"];
var REPEATS = [["", "Does not repeat"], ["day", "Every day"], ["week", "Every week"], ["2week", "Every 2 weeks"], ["month", "Every month, on the same date"], ["nth", "Every month, on the same weekday, such as the second Monday"], ["last", "Every month, on the last such weekday"], ["year", "Every year"]];
var DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
var MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
var ANSWERS = [["yes", "Going"], ["maybe", "Maybe"], ["no", "Can't come"]];
var DAY = 86400000, MOST = 1000, MOST_ANSWERS = 500;
var e = outpost.escape, own = outpost.owner, T = outpost.t; // T is for the lists above

// --- Days and times ----------------------------------------------------------
function two(n) { return (n < 10 ? "0" : "") + n; }
function now() { var d = new Date(); return Date.UTC(d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes()); }
function today() { return Math.floor(now() / DAY) * DAY; }
function parse(s) { // a day such as 2026-12-25, or null
  var m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(String(s || "")), t = m && Date.UTC(+m[1], m[2] - 1, +m[3]);
  return m && +m[1] > 1999 && +m[1] < 2200 && iso(t) === m[0] ? t : null;
}
function iso(t) { return new Date(t).toISOString().slice(0, 10); }
function clock(s) { var m = /^([01]?\d|2[0-3]):([0-5]\d)$/.exec(String(s || "").trim()); return m ? two(+m[1]) + ":" + m[2] : ""; }
function minutes(s) { return s ? +s.slice(0, 2) * 60 + +s.slice(3) : 0; }
function long(t, year) { var d = new Date(t); return T(DAYS[d.getUTCDay()]) + " " + d.getUTCDate() + " " + T(MONTHS[d.getUTCMonth()]) + (year ? " " + d.getUTCFullYear() : ""); }
function dayTag(t, year) { return '<span data-day="' + iso(t) + '">' + long(t, year) + "</span>"; }
function weekStart(t) { return t - ((new Date(t).getUTCDay() + 6) % 7) * DAY; }

function tidy(s, n) { return String(s || "").replace(/[ \t\r]+/g, " ").trim().slice(0, n); }
function known(list, v) { return list.some(function (x) { return x[0] === v; }); }

// --- Events ------------------------------------------------------------------
// span: how many days an event covers beyond its first.
function span(v) { return v.endDate && v.endDate > v.date ? (parse(v.endDate) - parse(v.date)) / DAY : 0; }
// ends: the moment it is over, for the time that starts on day t.
function ends(v, t) {
  if (v.end) return t + span(v) * DAY + minutes(v.end) * 60000 + (!span(v) && v.start && v.end <= v.start ? DAY : 0);
  return t + span(v) * DAY + (v.start && !span(v) ? (minutes(v.start) + 120) * 60000 : DAY);
}
// days lists the days an event starts on, from one day up to another.
function days(v, from, to, most) {
  var base = parse(v.date), out = [], stop = v.last ? Math.min(to, parse(v.last)) : to, t, n, d;
  function add(x) { if (x >= from && x <= stop && x >= base) out.push(x); return out.length < most; }
  if (!v.repeat) { if (base >= from && base <= to) out.push(base); return out; }
  if (v.repeat === "day") { for (t = Math.max(base, from); t <= stop; t += DAY) if (!add(t)) break; return out; }
  if (v.repeat === "week" || v.repeat === "2week") {
    var step = v.repeat === "week" ? 7 : 14, on = v.days && v.days.length ? v.days : [new Date(base).getUTCDay()], first = weekStart(base);
    on = on.map(function (x) { return (x + 6) % 7; }).sort();
    for (t = first + Math.max(0, Math.floor((from - first) / DAY / step)) * step * DAY; t <= stop; t += step * DAY) {
      for (n = 0; n < on.length; n++) if (!add(t + on[n] * DAY)) return out;
    }
    return out;
  }
  d = new Date(base);
  var date = d.getUTCDate(), wd = d.getUTCDay(), y = d.getUTCFullYear(), m = d.getUTCMonth(), at = new Date(Math.max(base, from));
  if (v.repeat === "year") {
    for (y = Math.max(y, at.getUTCFullYear() - 1); Date.UTC(y, 0, 1) <= stop; y++) { t = Date.UTC(y, m, date); if (new Date(t).getUTCMonth() === m && !add(t)) break; }
    return out;
  }
  for (n = Math.max(y * 12 + m, at.getUTCFullYear() * 12 + at.getUTCMonth() - 1); Date.UTC(Math.floor(n / 12), n % 12, 1) <= stop; n++) {
    var yy = Math.floor(n / 12), mm = n % 12, size = new Date(Date.UTC(yy, mm + 1, 0)).getUTCDate(), start = new Date(Date.UTC(yy, mm, 1)).getUTCDay(), pick;
    if (v.repeat === "month") pick = date;
    else { pick = 1 + (wd - start + 7) % 7 + (v.repeat === "nth" ? Math.floor((date - 1) / 7) : Math.floor((size - 1 - (wd - start + 7) % 7) / 7)) * 7; }
    if (pick <= size && !add(Date.UTC(yy, mm, pick))) break; // months without that day are left out
  }
  return out;
}
var FAR = Date.UTC(2200, 0, 1);
// next: the first time that is not over yet, or null.
function next(v) { return days(v, today() - (span(v) + 1) * DAY, FAR, span(v) + 4).filter(function (t) { return ends(v, t) > now(); })[0]; }
function skipped(v, t) { return !!(v.skip && v.skip[iso(t)]); }
function off(v, t) { return !!v.off || skipped(v, t); }

function repeatText(v) {
  if (!v.repeat) return "";
  var t = parse(v.date), d = new Date(t), nth = [T("first"), T("second"), T("third"), T("fourth"), T("fifth")][Math.floor((d.getUTCDate() - 1) / 7)];
  var on = (v.days && v.days.length ? v.days.slice().sort(function (a, b) { return (a + 6) % 7 - (b + 6) % 7; }) : [d.getUTCDay()]).map(function (x) { return T(DAYS[x]); });
  var list = on.length > 1 ? on.slice(0, -1).join(", ") + " and " + on[on.length - 1] : on[0];
  var s = { day: "Every day", week: "Every " + list, "2week": "Every 2 weeks on " + list, month: "Every month on day " + d.getUTCDate(), nth: "The " + nth + " " + T(DAYS[d.getUTCDay()]) + " of every month", last: "The last " + T(DAYS[d.getUTCDay()]) + " of every month", year: "Every year" }[v.repeat];
  return s + (v.last ? ", until " + long(parse(v.last), true) : "");
}
function times(v) { return !v.start ? (span(v) ? "" : "All day") : v.start + (v.end && !span(v) ? " to " + v.end : ""); }
function when(v, t) {
  var n = span(v);
  if (!n) return dayTag(t, true) + (v.start ? ", " + times(v) : ", all day");
  return dayTag(t, true) + (v.start ? ", " + v.start : "") + " to " + long(t + n * DAY, true) + (v.end ? ", " + v.end : "");
}

function load() {
  // Events that ended half a year ago are cleared out.
  var old = today() - 183 * DAY;
  return outpost.storage.get("events", []).filter(function (v) { return v.repeat ? !v.last || parse(v.last) > old : parse(v.date) + span(v) * DAY > old; });
}
function save(l) { outpost.storage.set("events", l); }

// What other outposts send is checked like anything a stranger types.
function others() {
  return outpost.share.others().filter(function (o) { return o.data && o.data.type === "event" && parse(o.data.date) !== null; }).map(function (o) {
    var d = o.data, v = { id: String(o.id), far: o, cat: CATS.indexOf(d.cat) >= 0 ? d.cat : "Other", date: d.date, start: clock(d.start), end: clock(d.end), repeat: known(REPEATS, d.repeat) ? d.repeat : "", off: !!d.off, rsvp: !!d.rsvp, room: Math.max(0, Math.floor(Number(d.room)) || 0), going: Math.max(0, Math.floor(Number(d.going)) || 0), was: tidy(d.was, 300), why: tidy(d.why, 200), list: "all", days: [], skip: {}, changed: o.received, time: o.time };
    Object.keys(FIELDS).forEach(function (k) { v[k] = tidy(d[k], FIELDS[k]); });
    if (parse(d.endDate) !== null && parse(d.endDate) > parse(d.date) && parse(d.endDate) - parse(d.date) < 366 * DAY) v.endDate = d.endDate;
    if (parse(d.last) !== null) v.last = d.last;
    if (Array.isArray(d.days)) v.days = d.days.filter(function (x) { return typeof x === "number" && x >= 0 && x < 7 && x % 1 === 0; }).slice(0, 7);
    if (d.skip && typeof d.skip === "object") Object.keys(d.skip).slice(0, 400).forEach(function (k) { if (parse(k) !== null) v.skip[k] = true; });
    return v;
  });
}
function key(v) { return v.far ? v.far.code + "~" + v.id : v.id; }
function find(id) { return (id.indexOf("~") > 0 ? others() : load()).filter(function (v) { return key(v) === id; })[0]; }
function link(v, t) { var q = { id: key(v) }; if (v.repeat && t !== undefined) q.on = iso(t); return outpost.url("/event", q); }

// --- Answers -----------------------------------------------------------------
// Kept by event and day. Those given here to events elsewhere travel back with
// the next parcel, and those given elsewhere to events here arrive the same way.
function answersAt(all, v, t) { return (all[key(v)] || {})[iso(t)] || []; }
function answers(v, t) {
  var list = answersAt(outpost.storage.get("answers", {}), v, t).slice();
  if (!v.far) outpost.share.others().forEach(function (o) {
    var d = o.data;
    if (d && d.type === "answers" && d.event === v.id && d.date === iso(t) && Array.isArray(d.people)) d.people.slice(0, MOST_ANSWERS).forEach(function (p) {
      if (p && known(ANSWERS, p.answer)) list.push({ name: tidy(p.name, 60), answer: p.answer, count: Math.min(20, Math.max(1, Math.floor(Number(p.count)) || 1)), time: Number(p.time) || o.received, via: o.from });
    });
  });
  list.sort(function (a, b) { return a.time - b.time; });
  var used = 0; // with limited room, whoever answered first has a place
  list.forEach(function (a) { if (a.answer !== "yes") return; a.waits = !!v.room && used + a.count > v.room; if (!a.waits) used += a.count; });
  return list;
}
function tally(list) {
  var n = { yes: 0, maybe: 0, no: 0, waits: 0 };
  list.forEach(function (a) { n[a.waits ? "waits" : a.answer] += a.count; });
  return n;
}
function going(v, t) { return v.rsvp ? tally(answers(v, t)).yes + (v.far && !v.repeat ? v.going : 0) : 0; }

// --- Lists -------------------------------------------------------------------
function tag(text, kind) { return ' <span class="tag ' + (kind || "community") + '">' + e(text) + "</span>"; }
function from(v) { return v.far ? "From " + e(v.far.from) + (v.far.trusted ? "" : ", not confirmed by the operator") : ""; }
function row(v, t, plain) {
  var g = going(v, t), no = off(v, t);
  return '<li class="item event' + (no ? " off" : "") + '"><p class="time">' + e(v.start || "All day") + '</p><div><a href="' + e(link(v, t)) + '"><strong>' + e(v.title) + "</strong></a>" + (no ? tag("Cancelled", "bad") : "") +
    '<p class="meta">' + [e(T(v.cat)), v.place && e(v.place), v.host && "with " + e(v.host), v.repeat && e(repeatText(v).replace(/^[A-Z]/, function (c) { return c.toLowerCase(); })), span(v) && "until " + long(parse(v.endDate) - parse(v.date) + t), g && g + " going", from(v)].filter(Boolean).join(", ") + "</p>" + (plain ? outpost.markdown(v.details, v.far ? v.far.code : "") : "") + "</div></li>";
}
function matches(v, q) { var t = [v.title, v.details, v.place, v.host, v.cat].join(" ").toLowerCase(); return q.toLowerCase().split(/\s+/).every(function (w) { return t.indexOf(w) >= 0; }); }
function gather(list, a, b, each) {
  var out = [];
  list.forEach(function (v) { days(v, a - span(v) * DAY, b, each).forEach(function (t) { out.push([t, v]); }); });
  return out.sort(function (x, y) { return x[0] - y[0] || (x[1].start < y[1].start ? -1 : x[1].start > y[1].start ? 1 : 0); });
}
function byDay(list, plain) {
  var html = "", last = null;
  list.forEach(function (x) {
    if (x[0] !== last) { html += (last === null ? "" : "</ul></section>") + '<section class="day" data-until="' + iso(x[0] + span(x[1]) * DAY) + '" id="d-' + iso(x[0]) + '"><h2>' + dayTag(x[0], new Date(x[0]).getUTCFullYear() !== new Date(today()).getUTCFullYear()) + '</h2><ul class="list events">'; last = x[0]; }
    html += row(x[1], x[0], plain);
  });
  return html + (last === null ? "" : "</ul></section>");
}
function option(v, t, sel) { return '<option value="' + e(v) + '"' + (v === sel ? " selected" : "") + ">" + e(t) + "</option>"; }

function grid(list, y, m) {
  var first = Date.UTC(y, m, 1), size = new Date(Date.UTC(y, m + 1, 0)).getUTCDate(), at = {}, html = "";
  gather(list, first, first + (size - 1) * DAY, 31).forEach(function (x) { for (var i = 0; i <= span(x[1]); i++) { var k = x[0] + i * DAY; (at[k] = at[k] || []).push(x); } });
  for (var w = weekStart(first); w < first + size * DAY; w += 7 * DAY) {
    html += "<tr>";
    for (var i = 0; i < 7; i++) {
      var t = w + i * DAY, inside = new Date(t).getUTCMonth() === m, some = at[t] || [];
      html += '<td data-cell="' + iso(t) + '"' + (inside ? "" : ' class="outside"') + ">" + (inside ? (some.length ? '<a class="date" href="#d-' + iso(some[0][0]) + '" aria-label="' + long(t) + ", " + some.length + (some.length === 1 ? " event" : " events") + '">' + new Date(t).getUTCDate() + "</a>" : '<a class="date" href="' + e(outpost.url("/add", { date: iso(t) })) + '" aria-label="Add an event on ' + long(t) + '">' + new Date(t).getUTCDate() + "</a>") : "") +
        (inside ? some.slice(0, 3).map(function (x) { return '<a class="entry' + (off(x[1], x[0]) ? " off" : "") + '" href="' + e(link(x[1], x[0])) + '">' + (x[1].start && x[0] === t ? "<b>" + x[1].start + "</b> " : "") + e(x[1].title) + "</a>"; }).join("") + (some.length > 3 ? '<a class="entry more-of" href="#d-' + iso(t) + '">' + (some.length - 3) + " more</a>" : "") : "") + "</td>";
    }
    html += "</tr>";
  }
  return '<table class="month"><thead><tr>' + ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"].map(function (d) { return '<th scope="col"><abbr title="' + d + '">' + d.slice(0, 3) + "</abbr></th>"; }).join("") + "</tr></thead><tbody>" + html + "</tbody></table>";
}

outpost.page("/", { title: "Calendar", nav: true, offline: true, also: function () {
  return gather(load().concat(others()), today() - DAY, today() + 60 * DAY, 4).map(function (x) { return { path: link(x[1], x[0]).replace(/^\/x\/calendar/, ""), version: outpost.hash(JSON.stringify([x[1], answers(x[1], x[0])])).slice(0, 12) }; });
} }, function (req) {
  var q = tidy(req.query.q, 100), cat = CATS.indexOf(req.query.cat) >= 0 ? req.query.cat : "", m = /^(\d{4})-(\d\d)$/.exec(req.query.month || "");
  var list = load().concat(others()).filter(function (v) { return (!cat || v.cat === cat) && (!q || matches(v, q)); }), html = "<h1>Calendar</h1>";
  if (req.download) {
    list = list.filter(function (v) { return (!req.from || v.time >= req.from) && (!req.to || v.time <= req.to); });
    return html + (byDay(gather(list, today(), today() + 90 * DAY, 4), true) || "<p>No events in the next three months.</p>");
  }
  var keep = { q: q, cat: cat };
  function to(o) { var x = {}; [keep, o].forEach(function (s) { Object.keys(s).forEach(function (k) { if (s[k]) x[k] = s[k]; }); }); return e(outpost.url("/", x)); }
  var d = new Date(today()), y = m ? +m[1] : d.getUTCFullYear(), mo = m ? Math.min(11, Math.max(0, m[2] - 1)) : d.getUTCMonth();
  html += '<p class="cal-bar"><a class="button main" href="' + e(outpost.url("/add")) + '">Add an event</a> <span class="switch"><a href="' + to({}) + '"' + (m ? "" : ' class="on" aria-current="true"') + '>List</a><a href="' + to({ month: iso(today()).slice(0, 7) }) + '"' + (m ? ' class="on" aria-current="true"' : "") + ">Month</a></span></p>" +
    '<details class="cal-find"' + (q || cat ? " open" : "") + '><summary>Search and filter</summary><form class="form filters">' + (m ? '<input type="hidden" name="month" value="' + m[0] + '">' : "") + '<label>Find<input type="search" name="q" value="' + e(q) + '"></label><label>Kind<select name="cat">' + option("", "All", cat) + CATS.map(function (c) { return option(c, T(c), cat); }).join("") + "</select></label><button>Show</button></form></details>";
  if (m) {
    var first = Date.UTC(y, mo, 1), before = new Date(first - DAY), after = new Date(Date.UTC(y, mo + 1, 1)), size = new Date(Date.UTC(y, mo + 1, 0)).getUTCDate();
    html += '<div class="month-head"><a class="button" href="' + to({ month: iso(before).slice(0, 7) }) + '" aria-label="' + T(MONTHS[before.getUTCMonth()]) + '">‹</a><h2>' + T(MONTHS[mo]) + " " + y + '</h2><a class="button" href="' + to({ month: iso(after).slice(0, 7) }) + '" aria-label="' + T(MONTHS[after.getUTCMonth()]) + '">›</a></div>' +
      grid(list, y, mo) + (byDay(gather(list, first, first + (size - 1) * DAY, 31)) || "<p>Nothing this month" + (q || cat ? " that matches" : "") + ".</p>");
  } else {
    // A long daily or weekly series would crowd out the rest, so only its next few times are listed.
    var soon = gather(list, today() - 30 * DAY, today() + 90 * DAY, 60), shown = {};
    soon = soon.filter(function (x) { if (ends(x[1], x[0]) <= now()) return false; var k = key(x[1]); shown[k] = (shown[k] || 0) + 1; return shown[k] <= 4; });
    var going_ = soon.filter(function (x) { return x[0] < today(); }), rest = soon.filter(function (x) { return x[0] >= today(); });
    if (going_.length) html += '<section><h2>Going on now</h2><ul class="list events">' + going_.map(function (x) { return row(x[1], x[0]); }).join("") + "</ul></section>";
    html += '<div data-agenda>' + byDay(rest) + "</div>" + (soon.length ? "" : "<p>Nothing is planned" + (q || cat ? " that matches" : " in the next three months. Be the first to add something") + ".</p>");
  }
  return html + '<p class="hint cal-foot">Take the calendar to your phone or computer: <a href="' + e(outpost.url("/calendar.ics")) + '">all events (.ics)</a>. It is a copy, so later changes do not follow.</p>';
});

// --- One event ---------------------------------------------------------------
function placeLink(v) {
  var hit = !v.far && outpost.places().filter(function (p) { return p.name.toLowerCase() === v.place.toLowerCase(); })[0];
  return hit ? '<a href="' + e(hit.url) + '">' + e(v.place) + "</a>, on the map" : e(v.place);
}
function alarm(t) { return t ? '<p class="error" role="alert">' + e(t) + "</p>" : ""; }
function people(list, v, req) {
  var names = !v.far && own.may(req, v) || v.list === "all", html = "";
  if (!names) return '<p class="hint">Only the host can see who is coming.</p>';
  [["yes", "Going"], ["waits", "Waiting for a place"], ["maybe", "Maybe"], ["no", "Can't come"]].forEach(function (k) {
    var some = list.filter(function (a) { return (a.waits ? "waits" : a.answer) === k[0]; });
    if (some.length) html += "<h3>" + k[1] + "</h3><ul class=\"people\">" + some.map(function (a) {
      return "<li>" + (a.via ? e(a.name || "Someone") + " (at " + e(a.via) + ")" : own.person(a, a.name)) + (a.count > 1 ? " and " + (a.count - 1) + " more" : "") + (a.note && !v.far && own.may(req, v) ? '<br><span class="hint">' + e(a.note) + "</span>" : "") + "</li>";
    }).join("") + "</ul>";
  });
  return html ? "<details><summary>See who answered</summary>" + html + "</details>" : "";
}
function answerForm(req, v, t, error) {
  var list = answers(v, t), n = tally(list), mine = req.user && answersAt(outpost.storage.get("answers", {}), v, t).filter(function (a) { return a.owner === req.user.id; })[0], f = error ? req.form : mine || {};
  var left = v.room ? Math.max(0, v.room - n.yes) : 0, spot = "answer:" + key(v) + ":" + iso(t);
  var counts = [n.yes + " going", n.maybe && n.maybe + " maybe", n.waits && n.waits + " waiting"].filter(Boolean).join(", ") + (v.far && !v.repeat && v.going ? " here, and " + v.going + " at " + e(v.far.from) : "");
  return '<section class="rsvp" id="answer"><h2>Are you coming?</h2><p><strong>' + counts + "</strong>" + (v.room ? ". " + (left ? "Room for " + left + " more of " + v.room + "." : "It is full. If you answer Going, you are put on the waiting list.") : ".") + "</p>" + alarm(error) +
    '<form method="post" class="form" action="' + e(link(v, t)) + '" data-later="answer" data-keep-code="' + e(spot) + '"><input type="hidden" name="action" value="answer"><fieldset class="choices"><legend class="sr">Your answer</legend>' +
    ANSWERS.map(function (a) { return '<label><input type="radio" name="answer" value="' + a[0] + '" required' + (f.answer === a[0] ? " checked" : "") + "><span>" + T(a[1]) + "</span></label>"; }).join("") + "</fieldset>" +
    (req.user ? "" : '<label>Your name<input name="name" maxlength="60" required data-remember="author" value="' + e(f.name || "") + '"></label>') +
    '<div class="pair"><label>How many, with you<input type="number" name="count" min="1" max="20" value="' + e(String(f.count || 1)) + '"></label><label>Note for the host <span class="hint">optional</span><input name="note" maxlength="200" value="' + e(f.note || "") + '"></label></div>' +
    (req.user ? "" : '<details data-code-box><summary>I answered before and want to change it</summary><label>Code <span class="hint">given with your first answer</span><input name="code" maxlength="40" autocomplete="off" value="' + e(error ? f.code || "" : "") + '"></label></details>') +
    "<button>" + (mine ? "Change my answer" : "Send my answer") + "</button>" + (v.far ? '<p class="hint">' + e(v.far.from) + " gets your answer with the next parcel somebody carries there. Anyone who opens the parcel can read it. The note stays here.</p>" : "") + "</form>" + people(list, v, req) + "</section>";
}

// answer stores someone's reply. It returns {error} or {code, told}.
function answer(req, v, t) {
  var f = req.form, all = outpost.storage.get("answers", {}), k = key(v), d = iso(t), list = answersAt(all, v, t), code = tidy(f.code, 40);
  if (!known(ANSWERS, f.answer)) return { error: "Choose an answer first." };
  if (!v.rsvp || off(v, t)) return { error: "This event does not take answers." };
  if (ends(v, t) <= now()) return { error: "This event is over." };
  var old = list.filter(function (a) { return req.user ? a.owner === req.user.id : code && own.may({ form: { code: code } }, a); })[0];
  if (code && !old && !req.user) return { error: "That code does not belong to an answer for this day." };
  var name = req.user ? req.user.name : tidy(f.name, 60) || (old || {}).name, wrong = name ? own.nameError(req, name) : "Add your name, so the host knows who is coming.";
  if (wrong) return { error: wrong };
  if (!old && list.length >= MOST_ANSWERS) return { error: "This event has too many answers already." };
  var a = old || { time: Date.now() }, count = Math.min(20, Math.max(1, Math.floor(Number(f.count)) || 1)), secret = "";
  if (!old) { secret = own.claim({ form: {}, user: req.user }, a); list.push(a); }
  // Coming after all, or with more people, means joining the end of the queue.
  else if (f.answer === "yes" && (a.answer !== "yes" || count > a.count)) a.time = Date.now();
  a.name = name; a.answer = f.answer; a.count = count; a.note = tidy(f.note, 200);
  all[k] = all[k] || {}; all[k][d] = list;
  // Clear out what is long past, together with events that are gone.
  Object.keys(all).forEach(function (x) { Object.keys(all[x]).forEach(function (y) { if (parse(y) < today() - 60 * DAY) delete all[x][y]; }); if (!Object.keys(all[x]).length) delete all[x]; });
  outpost.storage.set("answers", all);
  var waits = answers(v, t).some(function (x) { return x.waits && x.name === a.name && x.time === a.time; });
  return { code: secret, told: waits ? "It is full, so you are on the waiting list." : { yes: "See you there!", maybe: "Noted as maybe.", no: "Thanks for letting them know." }[a.answer] };
}

outpost.page("/event", { title: "Event" }, function (req) {
  var v = find(String(req.query.id || "")), gone = { status: 404, html: "<h1>Not on the calendar</h1><p>That event is over or was removed.</p><p><a class=\"button\" href=\"" + e(outpost.url("/")) + '">Calendar</a></p>' };
  if (!v) return req.form.later ? { status: 404, json: { error: "That event is no longer on the calendar" } } : gone;
  var t = parse(req.query.on), some = days(v, t === null ? 0 : t, t === null ? FAR : t, 1)[0], error = "", told = "";
  if (t === null || some === undefined) { t = next(v); if (t === undefined) t = days(v, 0, FAR, 1)[0]; if (t === undefined) return gone; }
  if (req.method === "POST") {
    if (req.form.action === "answer") {
      var a = answer(req, v, t);
      if (req.form.later) return a.error ? { status: 400, json: { error: a.error.replace(/\.$/, "") } } : { json: { ok: true, code: a.code, message: a.told, title: v.title, url: link(v, t) + "#answer" } };
      error = a.error || "";
      if (!error) told = '<div class="receipt" role="status"><p><strong>' + e(a.told) + "</strong></p>" + (a.code ? own.receipt(a.code, "your answer") : "") + "</div>";
    } else if (!v.far) {
      var list = load(), x = list.filter(function (y) { return y.id === v.id; })[0];
      if (!own.may(req, x)) error = own.refusal(x);
      else if (req.form.action === "skip" || req.form.action === "unskip") {
        x.skip = x.skip || {}; if (req.form.action === "skip") x.skip[iso(t)] = true; else delete x.skip[iso(t)];
        x.changed = Date.now(); save(list); return { redirect: link(v, t).replace(/^\/x\/calendar/, "") };
      }
    }
  }
  var no = off(v, t), over = ends(v, t) <= now(), can = !v.far && own.possible(req, v);
  var facts = [["When", when(v, t) + (v.repeat ? "<br>" + e(repeatText(v)) : "")], ["Where", v.place && placeLink(v)], ["Host", e(v.host || "")], ["Contact", e(v.contact || "")], ["Cost", e(v.cost || "")], ["Bring", e(v.bring || "")]].filter(function (f) { return f[1]; });
  var html = '<p><a href="' + e(outpost.url("/")) + '">Calendar</a></p><div data-news="x:calendar:' + e(key(v)) + '"><h1>' + e(v.title) + "</h1><p class=\"meta\"><span>" + e(T(v.cat)) + "</span>" + tag(v.far ? "From " + v.far.from + (v.far.trusted ? "" : ", not confirmed") : "Community") + "</p>" +
    (no ? '<p class="error"><strong>Cancelled.</strong> ' + e(v.off ? v.why || "" : "Only this day is cancelled.") + "</p>" : over ? '<p class="notice">This is over.</p>' : v.was ? '<p class="notice"><strong>Changed.</strong> It was ' + e(v.was) + "</p>" : "") + told +
    '<dl class="facts">' + facts.map(function (f) { return "<div><dt>" + f[0] + "</dt><dd>" + f[1] + "</dd></div>"; }).join("") + "</dl>" + outpost.markdown(v.details, v.far ? v.far.code : "");
  if (!no && !over) html += '<div class="event-tools"><a class="button" href="' + e(outpost.url("/event.ics", { id: key(v) })) + '">Add to my phone\'s calendar</a> <span data-remind hidden data-title="' + e(v.title) + '" data-key="x:calendar:' + e(key(v)) + '" data-url="' + e(link(v, t)) + '" data-at="' + iso(t) + "T" + (v.start || "09:00") + '" data-place="' + e(v.place) + '"><select aria-label="How long before"><option value="60">1 hour before</option><option value="1440" selected>1 day before</option><option value="10080">1 week before</option></select> <button type="button">Remind me</button></span> <button type="button" data-save hidden>Save for offline</button> <span data-save-status role="status"></span></div>';
  if (v.rsvp && !no && !over) html += answerForm(req, v, t, req.form.action === "answer" ? error : "");
  if (v.repeat) {
    var more = days(v, today(), FAR, 9).filter(function (x) { return x !== t; }).slice(0, 8);
    if (more.length) html += '<section><h2>Other days</h2><ul class="dates">' + more.map(function (x) { return "<li><a href=\"" + e(link(v, x)) + '">' + dayTag(x) + "</a>" + (off(v, x) ? tag("Cancelled", "bad") : "") + "</li>"; }).join("") + "</ul></section>";
  }
  html += '<p class="meta">' + (v.far ? from(v) : "Added by " + own.person(v, v.name)) + "</p></div>";
  if (can) {
    html += '<section class="own"><h2>Your event</h2>' + (req.form.action !== "answer" ? alarm(error) : "") + '<p><a class="button" href="' + e(outpost.url("/edit", { id: v.id })) + '">Change or cancel it</a> <a class="button" href="' + e(outpost.url("/add", { copy: v.id })) + '">Make a copy</a></p>';
    if (v.repeat && !v.off && !over) html += '<form method="post" class="form" action="' + e(link(v, t)) + '">' + own.field(req, v) + '<button name="action" value="' + (skipped(v, t) ? "unskip" : "skip") + '" class="quiet">' + (skipped(v, t) ? "Hold it on this day after all" : "Cancel only " + long(t)) + "</button></form>";
    html += "</section>";
  }
  return { title: v.title, html: html };
});

// --- Adding and changing -----------------------------------------------------
function input(label, name, v, hint, extra) {
  return "<label>" + label + (hint ? ' <span class="hint">' + hint + "</span>" : "") + '<input name="' + name + '"' + (FIELDS[name] ? ' maxlength="' + FIELDS[name] + '"' : "") + ' value="' + e(String(v[name] || "")) + '"' + (extra || "") + "></label>";
}
function check(name, label, on, hint) { return '<label class="radio"><input type="checkbox" name="' + name + '" value="1"' + (on ? " checked" : "") + "> <span>" + label + (hint ? '<span class="hint"> ' + hint + "</span>" : "") + "</span></label>"; }
function fields(req, v) {
  var on = v.days || [], places = outpost.places();
  return input("What is happening", "title", v, "", " required") +
    '<div class="pair">' + input("Day", "date", v, "", ' type="date" required') + '<label>Kind<select name="cat">' + CATS.map(function (c) { return option(c, T(c), v.cat || "Gathering"); }).join("") + "</select></label></div>" +
    '<div class="pair">' + input("Starts", "start", v, "empty means all day", ' type="time"') + input("Ends", "end", v, "optional", ' type="time"') + "</div>" +
    '<details' + (v.endDate ? " open" : "") + "><summary>It lasts more than one day</summary>" + input("Last day", "endDate", v, "", ' type="date"') + "</details>" +
    input("Where", "place", v, places.length ? "pick a place from the map, or describe it" : "optional", places.length ? ' list="places"' : "") + (places.length ? '<datalist id="places">' + places.slice(0, 300).map(function (p) { return '<option value="' + e(p.name) + '">'; }).join("") + "</datalist>" : "") +
    '<label>Details<textarea name="details" data-md rows="5" maxlength="' + FIELDS.details + '">' + e(v.details || "") + "</textarea></label>" + outpost.markdownHelp +
    '<div class="pair">' + input("Who is hosting", "host", v, "a person or group") + input("How to reach them", "contact", v, "optional") + "</div>" +
    '<div class="pair">' + input("Cost", "cost", v, "optional") + input("What to bring", "bring", v, "optional") + "</div>" +
    '<fieldset><legend>Repeats</legend><label class="sr" for="repeat">How often</label><select name="repeat" id="repeat" data-shows="repeat">' + REPEATS.map(function (r) { return option(r[0], T(r[1]), v.repeat || ""); }).join("") + "</select>" +
    '<div data-shown-for="week 2week"><p class="hint">On these days. If you tick none, it is the weekday of the first day.</p><p class="weekdays">' + [1, 2, 3, 4, 5, 6, 0].map(function (d) { return '<label><input type="checkbox" name="wd' + d + '" value="1"' + (on.indexOf(d) >= 0 ? " checked" : "") + "><span>" + T(DAYS[d]).slice(0, 3) + "</span></label>"; }).join("") + "</p></div>" +
    '<div data-shown-for="day week 2week month nth last year">' + input("Until", "last", v, "empty means it goes on", ' type="date"') + "</div></fieldset>" +
    "<fieldset><legend>Answers</legend>" + check("rsvp", "Ask people if they are coming", v.rsvp !== false, "") + input("Room for", "room", v, "people. Empty means no limit. When it is full, others go on a waiting list.", ' type="number" min="1" max="100000"') + check("private", "Only show me who is coming", v.list === "host", "Others see how many.") + "</fieldset>";
}
function read(f) {
  var v = { cat: CATS.indexOf(f.cat) >= 0 ? f.cat : "Other", repeat: known(REPEATS, f.repeat) ? f.repeat : "", start: clock(f.start), end: clock(f.end), date: String(f.date || ""), rsvp: !!f.rsvp, room: Math.min(100000, Math.max(0, Math.floor(Number(f.room)) || 0)), list: f["private"] ? "host" : "all", days: [] };
  Object.keys(FIELDS).forEach(function (k) { v[k] = tidy(f[k], FIELDS[k]); });
  if (f.endDate) v.endDate = f.endDate;
  if (v.repeat && f.last) v.last = f.last;
  if (v.repeat === "week" || v.repeat === "2week") {
    [0, 1, 2, 3, 4, 5, 6].forEach(function (d) { if (f["wd" + d]) v.days.push(d); });
    // The first time is the first ticked day from the day given.
    var t = parse(v.date);
    if (t !== null && v.days.length) while (v.days.indexOf(new Date(t).getUTCDay()) < 0) t += DAY;
    if (t !== null) v.date = iso(t);
  }
  return v;
}
function wrong(v, f, fresh) {
  var t = parse(v.date);
  if (!v.title) return "Say what is happening.";
  if (t === null) return "Choose the day.";
  if (f.start && !v.start || f.end && !v.end) return "Write times like 18:30.";
  if (v.end && !v.start) return "Add when it starts.";
  if (v.endDate) { var u = parse(v.endDate); if (u === null || u < t) return "The last day has to come after the first."; if (u - t > 60 * DAY) return "An event can last up to 60 days."; if (u === t) delete v.endDate; }
  if (v.last && (parse(v.last) === null || v.last < v.date)) return "It has to repeat until a day after it starts.";
  if (v.repeat && span(v) && days(v, t, FAR, 2)[1] - t <= span(v) * DAY) return "It would start again before it has ended.";
  if (fresh && next(v) === undefined) return "That time has already passed.";
  return "";
}

outpost.page("/add", { title: "Add an event" }, function (req) {
  var copy = req.query.copy && find(String(req.query.copy)), v = { date: parse(req.query.date) !== null ? req.query.date : "", contact: req.user ? req.user.contact : "", host: req.user ? req.user.name : "" }, error = "";
  if (copy && !copy.far) { v = own.open(copy); v.date = ""; delete v.last; delete v.endDate; }
  if (req.method === "POST") {
    v = read(req.form); if (req.user) v.name = req.user.name;
    error = wrong(v, req.form, true) || own.nameError(req, v.name);
    var list = load(), once = tidy(req.form.once, 40), code, twin = once && list.filter(function (x) { return x.once === outpost.hash(once); })[0];
    if (!error && !twin && list.length >= MOST) error = "The calendar is full. Ask the operator to clear out old events.";
    if (!error) {
      // A phone that lost the signal may send the same event again.
      if (twin) { code = twin.owner ? "" : own.claim(req, twin); v = twin; }
      else { code = own.claim(req, v); v.id = outpost.token(); v.time = v.changed = Date.now(); if (once) v.once = outpost.hash(once); list.push(v); }
      save(list);
      var to = link(v, next(v));
      if (req.form.later) return { json: { ok: true, code: code, title: v.title, url: to, message: "It is on the calendar." } };
      return "<h1>It is on the calendar</h1>" + own.receipt(code, "the event or cancel it") + '<p><a class="button" href="' + e(to) + '">See the event</a></p>';
    }
    if (req.form.later) return { status: 400, json: { error: error.replace(/\.$/, "") } };
  }
  return "<h1>Add an event</h1>" + alarm(error) + '<form method="post" class="form event-form" data-later="event">' + fields(req, v) + (req.user ? '<p class="as">Posting as <strong>' + e(req.user.name) + "</strong></p>" : input("Your name", "name", v, "optional", ' data-remember="author"')) +
    '<p class="hint">Everyone on this network can see it, and it may be carried to other outposts.</p><button>Put it on the calendar</button></form>';
});

function stamp(v, t) { return long(t, true) + (v.start ? ", " + v.start : "") + (v.place ? ", " + v.place : "") + "."; }
outpost.page("/edit", { title: "Change an event" }, function (req) {
  var list = load(), at = -1, error = "";
  list.forEach(function (x, n) { if (x.id === req.query.id) at = n; });
  if (at < 0) return { status: 404, html: "<h1>Not on the calendar</h1><p>That event is over or was removed.</p>" };
  var old = list[at], v = old, act = req.form.action, page = "/event?id=" + old.id;
  if (req.method === "POST") {
    if (act === "owner") { error = own.save(req, old); if (!error) { save(list); return { redirect: "/edit?id=" + old.id }; } }
    else if (!own.may(req, old)) error = own.refusal(old);
    else if (act === "remove") {
      if (!own.controls(req, old)) error = "Only the person who added this can remove it.";
      else {
        list.splice(at, 1); save(list);
        var all = outpost.storage.get("answers", {}); if (all[old.id]) { delete all[old.id]; outpost.storage.set("answers", all); }
        return { redirect: "/" };
      }
    } else if (act === "cancel" || act === "restore") {
      old.off = act === "cancel"; old.why = act === "cancel" ? tidy(req.form.why, 200) : ""; old.changed = Date.now(); save(list);
      return { redirect: page };
    } else {
      v = read(req.form); v.name = old.owner ? old.name : v.name;
      error = wrong(v, req.form, false) || (v.name === old.name ? "" : own.nameError(req, v.name));
      if (!error) {
        v.id = old.id; own.keep(old, v); v.time = old.time; v.changed = Date.now(); v.once = old.once; v.off = old.off; v.why = old.why; v.skip = old.skip; v.was = old.was || "";
        if (v.date !== old.date || v.start !== old.start || v.place !== old.place) {
          v.was = stamp(old, next(old) || parse(old.date));
          // Answers for a single event follow it to its new day.
          var a = outpost.storage.get("answers", {}), mine = a[v.id];
          if (!old.repeat && !v.repeat && v.date !== old.date && mine && mine[old.date]) { mine[v.date] = mine[old.date]; delete mine[old.date]; outpost.storage.set("answers", a); }
        }
        list[at] = v; save(list);
        return { redirect: page };
      }
    }
  }
  if (!own.possible(req, old)) return { status: req.method === "POST" ? 403 : 200, html: "<h1>" + e(old.title) + "</h1>" + alarm(error) + own.only(old) };
  var code = own.field(req, old);
  return "<h1>Change an event</h1>" + alarm(error) + '<form method="post" class="form event-form">' + fields(req, v) + (old.owner ? "" : input("Your name", "name", v, "optional")) + code + "<button>Save changes</button></form>" +
    (old.off ? '<form method="post" class="form"><p>This event is cancelled.</p>' + code + '<button name="action" value="restore">Put it back on</button></form>' :
      '<details><summary>Cancel the event</summary><form method="post" class="form"><p>It stays on the calendar, marked as cancelled, so people find out.</p>' + input("Why", "why", {}, "optional", ' maxlength="200"') + code + '<button name="action" value="cancel">Cancel ' + (old.repeat ? "every day of it" : "it") + "</button></form></details>") +
    (own.known(req, old) && !own.controls(req, old) ? "" : '<details><summary>Remove it completely</summary><form method="post" class="form"><p>It disappears, together with the answers. If people already know about it, cancel it instead.</p>' + code + '<button name="action" value="remove">Remove it</button></form></details>') + own.settings(req, old);
});

// --- Files for other calendars, in the iCalendar format ------------------------
function icsText(s) { return String(s).replace(/\\/g, "\\\\").replace(/\r?\n/g, "\\n").replace(/([;,])/g, "\\$1"); }
function fold(line) { // lines may hold 75 bytes, and a letter up to four
  var out = "", n = 0, i = 0;
  while (i < line.length) {
    var c = line.charCodeAt(i), pair = c >= 0xd800 && c < 0xdc00 ? 2 : 1, size = pair === 2 ? 4 : c < 0x80 ? 1 : c < 0x800 ? 2 : 3;
    if (n + size > 74) { out += "\r\n "; n = 1; }
    out += line.substr(i, pair); n += size; i += pair;
  }
  return out;
}
function icsDay(t) { return iso(t).replace(/-/g, ""); }
function icsAt(t, c) { return c ? icsDay(t) + "T" + c.replace(":", "") + "00" : icsDay(t); }
function vevent(v) {
  var t = days(v, 0, FAR, 1)[0], last = t + span(v) * DAY, val = v.start ? ":" : ";VALUE=DATE:", d = new Date(t), l = ["BEGIN:VEVENT"], BY = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"];
  l.push("UID:" + icsText(key(v)) + "@openoutpost", "DTSTAMP:" + new Date(v.changed || v.time || Date.now()).toISOString().replace(/[-:]|\.\d+/g, ""), "SEQUENCE:" + Math.floor((v.changed || 0) / 1000 % 2000000000), "SUMMARY:" + icsText(v.title), "DTSTART" + val + icsAt(t, v.start));
  if (v.start) { var end = new Date(ends(v, t)); l.push("DTEND:" + icsAt(end.getTime(), v.end || two(end.getUTCHours()) + ":" + two(end.getUTCMinutes()))); } else l.push("DTEND" + val + icsDay(last + DAY));
  if (v.repeat) {
    var n = Math.floor((d.getUTCDate() - 1) / 7) + 1, on = (v.days && v.days.length ? v.days : [d.getUTCDay()]).map(function (x) { return BY[x]; }).join(",");
    l.push("RRULE:" + { day: "FREQ=DAILY", week: "FREQ=WEEKLY;BYDAY=" + on, "2week": "FREQ=WEEKLY;INTERVAL=2;WKST=MO;BYDAY=" + on, month: "FREQ=MONTHLY", nth: "FREQ=MONTHLY;BYDAY=" + n + BY[d.getUTCDay()], last: "FREQ=MONTHLY;BYDAY=-1" + BY[d.getUTCDay()], year: "FREQ=YEARLY" }[v.repeat] + (v.last ? ";UNTIL=" + icsAt(parse(v.last), v.start ? "23:59" : "") : ""));
    Object.keys(v.skip || {}).forEach(function (k) { l.push("EXDATE" + val + icsAt(parse(k), v.start)); });
  }
  if (v.place) l.push("LOCATION:" + icsText(v.place));
  var about = [v.details, v.host && "Host: " + v.host, v.contact && "Contact: " + v.contact, v.cost && "Cost: " + v.cost, v.bring && "Bring: " + v.bring].filter(Boolean).join("\n");
  if (about) l.push("DESCRIPTION:" + icsText(about));
  l.push("STATUS:" + (v.off ? "CANCELLED" : "CONFIRMED"));
  if (!v.off) l.push("BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:" + icsText(v.title), "TRIGGER:-PT" + (v.start ? "2H" : "12H"), "END:VALARM");
  return l.concat("END:VEVENT");
}
function ics(list) { return ["BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//OpenOutpost//Calendar//EN", "METHOD:PUBLISH"].concat(list.reduce(function (a, v) { return a.concat(vevent(v)); }, []), "END:VCALENDAR").map(fold).join("\r\n") + "\r\n"; }
outpost.page("/event.ics", {}, function (req) {
  var v = find(String(req.query.id || ""));
  if (!v || days(v, 0, FAR, 1)[0] === undefined) return { status: 404, html: "<h1>Not on the calendar</h1>" };
  return { download: (v.title.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "event") + ".ics", text: ics([v]) };
});
outpost.page("/calendar.ics", {}, function () { return { download: "calendar.ics", text: ics(load().concat(others()).filter(function (v) { return next(v) !== undefined; })) }; });

// --- The rest of the outpost -------------------------------------------------
function open(v) { var o = own.open(v); delete o.once; if (v.owner) o.name = own.label(v, v.name); o.guest = own.guest(v); return o; }
// For other devices and apps: /x/calendar/list
outpost.page("/list", {}, function () {
  return { json: { events: load().filter(function (v) { return next(v) !== undefined; }).map(function (v) { var o = open(v), t = next(v); o.next = iso(t); o.going = going(v, t); return o; }) } };
});
outpost.search.provide(function (q) {
  return load().concat(others()).filter(function (v) { return next(v) !== undefined && matches(v, q); }).slice(0, 10).map(function (v) { var t = next(v); return { title: v.title, path: link(v).replace(/^\/x\/calendar/, ""), snippet: [long(t), v.start, v.place].filter(Boolean).join(", ") }; });
});
own.list(function (id) {
  return load().filter(function (v) { return v.owner === id; }).map(function (v) { var t = next(v); return { title: v.title, path: "/event?id=" + v.id, snippet: v.off ? T("cancelled") : t === undefined ? T("over") : long(t) + (v.rsvp ? ", " + going(v, t) + " going" : "") }; });
});
outpost.share.provide(function () {
  var out = load().filter(function (v) { return !v.sample && next(v) !== undefined; }).map(function (v) { var o = open(v); o.type = "event"; o.going = going(v, next(v)); return { id: v.id, time: v.time, data: o }; });
  var all = outpost.storage.get("answers", {});
  Object.keys(all).forEach(function (k) {
    var i = k.indexOf("~");
    if (i > 0) Object.keys(all[k]).forEach(function (d) {
      if (parse(d) < today()) return;
      out.push({ id: "a-" + k + "-" + d, time: all[k][d].reduce(function (n, a) { return Math.max(n, a.time); }, 0), data: { type: "answers", event: k.slice(i + 1), date: d, people: all[k][d].slice(0, 200).map(function (a) { return { name: own.label(a, a.name), answer: a.answer, count: a.count, time: a.time }; }) } });
    });
  });
  return out;
});
outpost.news.provide(function () {
  return load().concat(others()).filter(function (v) { return next(v) !== undefined; }).map(function (v) {
    var t = next(v), facts = [when(v, t).replace(/<[^>]+>/g, ""), repeatText(v), v.place, v.host && "with " + v.host].filter(Boolean).join(", ");
    return { id: key(v), kind: "Event", title: (v.off ? "Cancelled: " : v.was ? "Changed: " : "") + v.title, path: link(v).replace(/^\/x\/calendar/, ""), changed: v.changed || v.time, by: v.far ? "" : v.owner, from: v.far ? v.far.from : "", trusted: v.far ? v.far.trusted : true,
      text: [v.repeat ? repeatText(v) : long(t), v.start, v.place].filter(Boolean).join(", "), html: "<p><strong>" + e(v.repeat ? [repeatText(v), v.start, v.place, v.host && "with " + v.host].filter(Boolean).join(", ") : facts) + "</strong></p>" + outpost.markdown(v.details, v.far ? v.far.code : "") + (v.contact ? "<p>Contact: " + e(v.contact) + "</p>" : "") };
  });
});
outpost.upcoming.provide(function () {
  var shown = {};
  return gather(load().concat(others()), today(), today() + 7 * DAY, 8).filter(function (x) { var k = key(x[1]); if (ends(x[1], x[0]) <= now() || off(x[1], x[0]) || shown[k]) return false; return shown[k] = true; }).map(function (x) {
    return { title: x[1].title, path: link(x[1], x[0]).replace(/^\/x\/calendar/, ""), day: iso(x[0]), text: [x[1].start, x[1].place].filter(Boolean).join(", ") };
  });
});
