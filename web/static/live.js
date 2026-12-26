/* Keeps an open page up to date, so that nobody has to load it again. It asks
   the outpost every few seconds whether anything changed, and only then gets
   the page and puts in what is different. The same question shows whether the
   outpost is in range. Loaded first, to see the page as the outpost sent it. */
(function () {
  "use strict";
  var doc = document, root = doc.documentElement, body = doc.body, SOON = 5000, LATER = 30000;
  if (!window.fetch || !window.Promise || !window.DOMParser || !Element.prototype.closest) return;
  function all(s, on) { return Array.prototype.slice.call((on || doc).querySelectorAll(s)); }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }
  var eink = root.classList.contains("eink"), rendered = Number(body.getAttribute("data-rendered")) || 0;

  // --- What the outpost sent ------------------------------------------------
  // Scripts change the page later, so changes are found by comparing what the
  // outpost sends now with what it sent before.
  function name(e) { return e.getAttribute("data-fresh"); }
  function regions(d) { var o = {}; all("[data-fresh]", d).forEach(function (e) { o[name(e)] = e; }); return o; }
  function listIn(e) { return e.hasAttribute("data-list") ? e : e.querySelector("[data-list]"); }
  function parts(l) { return Array.prototype.filter.call(l.children, function (x) { return x.id; }); }
  function words(d) { // of pages that are not made of parts
    var m = d.querySelector("#main"); if (!m) return "";
    m = m.cloneNode(true); all("script,noscript,form,.wrap.told,[data-codes]", m).forEach(function (x) { x.parentNode.removeChild(x); });
    return m.textContent.replace(/\s+/g, " ");
  }
  var was = {}, known = {}, paged = location.pathname === "/board" && /[?&]page=([2-9]|\d\d)/.test(location.search), whole = null;
  function learn(d) {
    var r = regions(d);
    Object.keys(r).forEach(function (k) {
      var l = listIn(r[k]);
      was[k] = r[k].innerHTML; if (!l) return;
      known[k] = {}; parts(l).forEach(function (x) { known[k][x.id] = x.outerHTML; });
    });
  }
  learn(doc);
  var WATCHED = /^\/(x|community|bulletins|library|people|outposts|maps\/place)(\/|$)/;
  if (!Object.keys(was).length && WATCHED.test(location.pathname)) whole = words(doc);

  // --- Putting it in --------------------------------------------------------
  // Something that is being used is left alone until later.
  function busy(e) {
    var a = doc.activeElement;
    return !!e.querySelector("details.dots[open],details.pick[open],[aria-busy]") || a && e.contains(a) && /^(INPUT|TEXTAREA|SELECT)$/.test(a.nodeName);
  }
  function swap(from, to) {
    var a = doc.activeElement, at = from.contains(a) ? all("a,button,summary", from).indexOf(a) : -1, open = all("details[open]", from).map(function (x) { return all("details", from).indexOf(x); });
    from.parentNode.replaceChild(to, from);
    open.forEach(function (i) { var x = all("details", to)[i]; if (x) x.open = true; });
    if (at >= 0) { var x = all("a,button,summary", to)[at]; if (x) x.focus({ preventScroll: true }); }
  }
  function fits(e) { return doc.importNode(e, true); }
  // merge changes a list one thing at a time, and returns what was added.
  function merge(k, mine, theirs, more) {
    var next = {}, added = [], have = {}, wait = false, before = known[k] || {}, now = parts(theirs), last = null;
    parts(mine).forEach(function (x) { have[x.id] = x; });
    now.forEach(function (n) {
      var old = have[n.id], html = n.outerHTML;
      next[n.id] = html;
      if (old) {
        delete have[n.id];
        if (before[n.id] !== html) { if (busy(old)) { next[n.id] = before[n.id]; wait = true; } else { var x = fits(n); if (old.className.indexOf("just-in") >= 0) x.classList.add("just-in"); swap(old, x); old = x; } }
        last = old; return;
      }
      if (paged) return;
      var add = fits(n); add.classList.add("just-in");
      mine.insertBefore(add, last ? last.nextSibling : parts(mine)[0] || null); added.push(add); last = add;
    });
    // What is gone was taken down. At the end of a page it may only have moved
    // to the next one, and someone could be reading it.
    if (!paged) Object.keys(have).forEach(function (id) {
      var x = have[id], tail = more && !now.some(function (n) { var m = doc.getElementById(n.id); return m && x.compareDocumentPosition(m) & 4; });
      if (tail) next[id] = before[id]; else if (busy(x)) { next[id] = before[id]; wait = true; } else x.parentNode.removeChild(x);
    });
    known[k] = next;
    return { added: added, wait: wait };
  }
  // put changes the page and keeps what someone is reading where it is.
  function put(d) {
    var mine = regions(doc), theirs = regions(d), added = [], wait = false, changed = false;
    var hold = window.scrollY > 0 && all("[data-fresh]").reduce(function (hit, e) {
      if (hit) return hit;
      var l = listIn(e), box = l ? parts(l) : [e];
      return box.filter(function (x) { var r = x.getBoundingClientRect(); return r.bottom > 60 && r.top < innerHeight; })[0] || null;
    }, null), top = hold ? hold.getBoundingClientRect().top : 0, id = hold && hold.id;
    if (hold && !hold.id && top > 0) hold = null;
    root.style.overflowAnchor = "none";
    all("[data-carried]").forEach(function (x) { x.parentNode.removeChild(x); changed = true; }); // from a saved copy
    Object.keys(theirs).forEach(function (k) {
      var a = mine[k], b = theirs[k], html = b.innerHTML;
      if (!a || was[k] === html) return;
      var la = listIn(a), lb = listIn(b);
      if (la && lb && parts(la).length && parts(lb).length) {
        var r = merge(k, la, lb, !!d.querySelector("nav.turn a:last-child:not(:first-child),nav.turn span+a"));
        added = added.concat(r.added); changed = true;
        if (r.wait) wait = true; else was[k] = html;
        return;
      }
      if (paged && lb) return;
      if (busy(a)) { wait = true; return; }
      var before = la ? parts(la).length : 0, x = fits(b); swap(a, x); was[k] = html; changed = true;
      if (lb) { known[k] = {}; parts(listIn(x)).forEach(function (y) { known[k][y.id] = y.outerHTML; if (!before) { added.push(y); y.classList.add("just-in"); } }); }
    });
    if (hold) {
      var h = id ? doc.getElementById(id) : hold;
      if (h && h.parentNode) window.scrollBy(0, h.getBoundingClientRect().top - top);
    }
    setTimeout(function () { root.style.overflowAnchor = ""; }, 100);
    return { added: added, wait: wait, changed: changed };
  }

  // --- A word at the foot of the screen --------------------------------------
  var pill = null, gone = 0, unseen = [];
  function say(text, go, stay) {
    if (!pill) { pill = doc.createElement("div"); pill.className = "live-pill"; pill.setAttribute("role", "status"); body.appendChild(pill); }
    clearTimeout(gone); pill.textContent = "";
    if (!text) { pill.hidden = true; return; }
    var x = doc.createElement(go ? "button" : "span"); x.textContent = text; if (go) { x.type = "button"; x.onclick = go; }
    pill.appendChild(x); pill.hidden = false;
    if (!stay) gone = setTimeout(function () { say(""); count(); }, 5000);
  }
  function inView(e) { var r = e.getBoundingClientRect(); return r.bottom > 0 && r.top < innerHeight - 40; }
  function count() {
    var n = unseen.length;
    unseen = unseen.filter(function (e) { return doc.body.contains(e) && !inView(e); });
    if (!unseen.length) { if (n) say(""); return; }
    if (n === unseen.length && pill && !pill.hidden && pill.querySelector("button")) return;
    var reply = unseen[0].classList.contains("reply");
    say(many(unseen.length, reply ? "new reply" : "new post", reply ? "new replies" : "new posts"), function () {
      var to = unseen[0]; unseen = []; say("");
      to.scrollIntoView({ block: "center" }); var a = to.querySelector("a"); if (a) a.focus({ preventScroll: true });
    }, true);
  }
  var ticking = false;
  window.addEventListener("scroll", function () { if (ticking || !unseen.length) return; ticking = true; setTimeout(function () { ticking = false; count(); }, 200); }, { passive: true });

  // --- Asking -----------------------------------------------------------------
  function event(n) { var e = doc.createEvent("Event"); e.initEvent(n, false, false); window.dispatchEvent(e); }
  function asked(u, s) {
    var c = window.AbortController ? new AbortController() : null, t;
    return Promise.race([fetch(u, { cache: "no-store", headers: { "X-Live": "1" }, signal: c ? c.signal : undefined }), new Promise(function (ok, bad) { t = setTimeout(function () { bad(new Error("late")); if (c) c.abort(); }, s * 1000); })])
      .then(function (r) { clearTimeout(t); return r; }, function (e) { clearTimeout(t); throw e; });
  }
  var pulse = null, stale = false, getting = null, told = false, me = body.getAttribute("data-outpost"), good = rendered * 1000;
  function get() {
    if (getting) return getting;
    var end = function () { getting = null; };
    if (!Object.keys(was).length && whole === null) { stale = false; event("outpost-fresh"); return Promise.resolve(); }
    getting = asked(location.pathname + location.search, 20).then(function (r) {
      if (r.headers.get("X-Outpost") !== me) return;
      if (!r.ok && !(whole !== null && r.status === 404)) { if (r.status === 404 || r.status === 410) { stale = false; notice("This is no longer here."); } return; }
      return r.text().then(function (t) {
        var d = new DOMParser().parseFromString(t, "text/html"), at = Number(d.body.getAttribute("data-rendered")) || 0;
        if (at < rendered) return; // a saved copy, because the outpost was slow
        if (whole !== null) { stale = false; if (words(d) !== whole) notice("This page has changed."); event("outpost-fresh"); return; }
        if (eink) { // a screen that flickers is only drawn again when asked
          var n = regions(d); stale = false;
          if (Object.keys(n).some(function (k) { return was[k] !== n[k].innerHTML; })) notice("There is something new on this page.");
          event("outpost-fresh"); return;
        }
        var r = put(d); stale = r.wait; rendered = at; body.setAttribute("data-rendered", at);
        unseen = unseen.concat(r.added); event("outpost-fresh"); count();
      });
    });
    getting.then(end, end);
    return getting;
  }
  function notice(t) { if (told || !window.outpost || !window.outpost.tell) return; told = true; window.outpost.tell(t, location.pathname + location.search, function () { told = false; }, "Show it"); }

  var fails = 0, timer = 0, moved = Date.now(), looking = null;
  ["pointerdown", "keydown", "scroll", "touchstart"].forEach(function (n) { window.addEventListener(n, function () { moved = Date.now(); }, { passive: true }); });
  // look asks the outpost how things are. One lost answer at the edge of range
  // does not count.
  function look() {
    if (looking) return looking;
    clearTimeout(timer);
    var end = function () { looking = null; next(); };
    looking = asked("/api/v1/status", 6).then(function (r) { if (!r.ok) throw 0; return r.json().then(function (a) { return [r, a]; }); }).then(function (x) {
      fails = 0;
      var at = x[0].headers.get("X-Outpost");
      if (me && at && at !== me) { tellRange("out", x[1].name); return; }
      tellRange("in", "", x[0].headers.get("X-App"));
      if (pulse === null) stale = stale || body.getAttribute("data-pulse") !== x[1].pulse;
      else if (pulse !== x[1].pulse) stale = true;
      pulse = x[1].pulse;
      if (!stale) { good = Date.now(); return; }
      return get().then(function () { good = Date.now(); }, function () {});
    }, function () { fails++; if (fails > 1 || navigator.onLine === false || !root.getAttribute("data-range")) tellRange("out"); });
    looking.then(end, end);
    return looking;
  }
  function next() {
    clearTimeout(timer); if (doc.hidden) return;
    timer = setTimeout(look, fails === 1 ? 1500 : eink ? 60000 : Date.now() - moved > 5 * 60000 ? LATER : SOON);
  }
  function tellRange(is, elsewhere, app) { if (window.outpost && window.outpost.range) window.outpost.range(is, elsewhere, app); }
  window.outpostLive = { look: look, say: function (t) { if (!eink) say(t); }, asOf: function () { return good; } };
  doc.addEventListener("visibilitychange", function () { if (!doc.hidden) look(); else clearTimeout(timer); });
  window.addEventListener("online", look); window.addEventListener("offline", function () { fails = 1; look(); });
  window.addEventListener("pageshow", function (e) { if (e.persisted) look(); }); // back from another page
  doc.addEventListener("DOMContentLoaded", look); // once the other scripts have run
})();
