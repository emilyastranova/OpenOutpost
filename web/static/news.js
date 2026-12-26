/* What is new, and what this device has read. The outpost never learns which
   that is. Also reminders, forms that can be sent later, and greying out what
   cannot be opened out of range. Everything here is an extra. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document, root = doc.documentElement;
  if (!window.fetch || !window.Promise || !window.localStorage || !window.outpost) return;
  function $(s) { return doc.querySelector(s); }
  function all(s, on) { return Array.prototype.slice.call((on || doc).querySelectorAll(s)); }
  var outpost = window.outpost, load = outpost.load, keep = outpost.keep;
  function el(tag, text, cls) { var e = doc.createElement(tag); if (text) e.textContent = text; if (cls) e.className = cls; return e; }
  function many(n, one, more) { return n + " " + (n === 1 ? one : more); }
  var secure = window.isSecureContext && "serviceWorker" in navigator && "caches" in window;

  // tell shows a line at the top of the page until it is closed.
  function tell(text, href, closed, label) {
    var main = $("#main");
    if (!main) return;
    var box = el("div", "", "wrap told"), p = el("p", text, "notice"), b = el("button", "OK", "plain");
    p.setAttribute("role", "status"); b.type = "button";
    if (href) { p.appendChild(doc.createTextNode(" ")); var a = el("a", label || "Open"); a.href = href; p.appendChild(a); }
    b.onclick = function () { box.parentNode.removeChild(box); if (closed) closed(); };
    p.appendChild(doc.createTextNode(" ")); p.appendChild(b); box.appendChild(p); main.insertBefore(box, main.firstChild);
  }
  outpost.tell = tell;
  try { var said = sessionStorage.getItem("told"); if (said) { sessionStorage.removeItem("told"); tell(said); } } catch (e) {}

  // --- Days --------------------------------------------------------------
  // A saved page may be opened days later, so "today" is worked out here.
  function two(n) { return (n < 10 ? "0" : "") + n; }
  function iso(d) { return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()); }
  var midnight = new Date(), today = iso(midnight), tomorrow = iso(new Date(midnight.getFullYear(), midnight.getMonth(), midnight.getDate() + 1));
  all("[data-day]").forEach(function (e) {
    var d = e.getAttribute("data-day"), word = d === today ? "Today" : d === tomorrow ? "Tomorrow" : "";
    if (word) e.textContent = word + ", " + e.textContent;
  });
  all("[data-agenda] [data-until]").forEach(function (e) { e.hidden = e.getAttribute("data-until") < today; });
  all('[data-cell="' + today + '"]').forEach(function (e) { e.className += " today"; });

  // --- Read and unread ---------------------------------------------------
  var items = load("news", []), read = load("read", null), rendered = Number(doc.body.getAttribute("data-rendered")) || 0;
  function isNew(n) { return !read || read[n.key] !== n.version; }
  function saveRead() {
    keep("read", read);
    // The service worker cannot see localStorage.
    if (secure) outpost.cache("state").then(function (c) { return c.put("/local/state", new Response(JSON.stringify({ read: read, hide: doc.body.getAttribute("data-hide") || "", reminders: load("reminders", []) }))); }).catch(function () {});
  }
  // claim marks what someone wrote themselves as read. The outpost knows for
  // accounts, and this device knows what was sent from it.
  function claim(list) {
    var w = load("wrote", []), n = w.length;
    if (!read) return;
    list.forEach(function (x) {
      var sent = w.filter(function (y) { return y.id && y.id === x.key || y.url && y.url === x.url; });
      if (x.mine || sent.length && (x.changed || !read[x.key])) read[x.key] = x.version;
      // It counts once, as someone else may change the same thing later. A
      // page can be an old copy, so only the outpost's own list settles it.
      if (sent.length && x.changed) w = w.filter(function (y) { return sent.indexOf(y) < 0; });
    });
    w = w.filter(function (y) { return y.at > Date.now() - 2 * 86400000; });
    if (w.length !== n) keep("wrote", w);
  }
  function learn(list) {
    items = list; keep("news", list);
    if (!read) { // on a new device, only the last week counts as new
      read = {};
      list.forEach(function (n) { if (n.changed < list[0].changed - 7 * 86400) read[n.key] = n.version; });
    }
    var still = {}; // forget what is no longer listed
    list.forEach(function (n) { if (read[n.key]) still[n.key] = read[n.key]; });
    read = still; claim(list); saveRead();
  }
  function bare(u) { return u.split("#")[0].replace(/\/$/, ""); }
  var here = bare(location.pathname + location.search);
  // Opening a page counts as reading what is on it, unless this is an old
  // copy from before the change.
  function visit() {
    if (!read || $("[data-news-page]")) return;
    var tags = all("[data-news]").map(function (e) { return e.getAttribute("data-news"); }), changed = false;
    items.forEach(function (n) {
      if (!isNew(n) || rendered < n.changed || (bare(n.url) !== here && tags.indexOf(n.key) < 0)) return;
      var at = n.url.split("#")[1], e = at && doc.getElementById(decodeURIComponent(at));
      if (e) e.className += " just-in";
      read[n.key] = n.version; changed = true;
    });
    if (changed) saveRead();
  }
  function mark() {
    var fresh = items.filter(isNew), n = read ? fresh.length : 0, badge = $("[data-unread]"), bell = $("[data-bell]"), line = $("[data-news-line]"), at = {};
    if (badge) { badge.hidden = !n; badge.textContent = n > 99 ? "99+" : n; bell.setAttribute("aria-label", n ? "What's new, " + n + " unread" : "What's new"); }
    if (navigator.setAppBadge) (n ? navigator.setAppBadge(n) : navigator.clearAppBadge()).catch(function () {});
    if (line) {
      line.hidden = !n; line.textContent = "";
      if (n) { line.appendChild(el("strong", many(n, "new thing", "new things"))); line.appendChild(doc.createTextNode(" since you last looked. ")); var a = el("a", "See what's new"); a.href = "/new"; line.appendChild(a); }
    }
    if (!read) return;
    fresh.forEach(function (f) { at[f.url] = 1; at[bare(f.url)] = at[bare(f.url)] || (f.url.indexOf("#") < 0 || f.url.indexOf("/board/") === 0 ? 1 : 0); });
    all("#main a[href^='/']").forEach(function (a) {
      if (a.className.indexOf("button") >= 0 || a.closest && a.closest("[data-news-page]")) return;
      var on = at[a.getAttribute("href")] === 1, dot = a.querySelector(".dot");
      if (on && !dot) { dot = el("span", "", "dot"); dot.setAttribute("aria-label", "new"); dot.setAttribute("role", "img"); a.appendChild(dot); }
      else if (!on && dot) a.removeChild(dot);
    });
  }

  // --- The What's new page ------------------------------------------------
  var page = $("[data-news-page]"), draw = function () {};
  if (page) (function () {
    var rows = all(".news-item", page), start = null, only = {}, everything = false, before = null;
    var line = $("[data-digest-line]"), chips = $("[data-chips]"), undo = $("[data-undo]"), toggle = $("[data-show-all]"), done = $("[data-caught-up]"), openAll = $("[data-open-all]"), readAll = $("[data-read-all]");
    function key(r) { return r.getAttribute("data-key"); }
    function version(r) { return r.getAttribute("data-version"); }
    function kind(r) { return r.getAttribute("data-kind"); }
    function unread(r) { return read[key(r)] !== version(r); }
    function origin(r) { return r.parentNode.getAttribute("data-from") || ""; }
    function seen(r) { return only[kind(r)] || !Object.keys(only).length; }
    function setRead(r, on) { if (on) read[key(r)] = version(r); else delete read[key(r)]; saveRead(); draw(); mark(); }
    claim(rows.map(function (r) { return { key: key(r), version: version(r), url: r.getAttribute("data-url"), mine: r.hasAttribute("data-mine") }; }));
    draw = function () {
      if (!read) return;
      if (!start) { // what was new when the page opened stays in view
        start = rows.filter(unread); everything = !start.length;
        var n = {}, order = []; start.forEach(function (r) { if (!n[kind(r)]) order.push(kind(r)); n[kind(r)] = (n[kind(r)] || 0) + 1; });
        chips.textContent = "";
        if (order.length > 1) order.sort(function (a, b) { return n[b] - n[a]; }).forEach(function (k) {
          var b = el("button", k + " ", "chip"); b.type = "button"; b.appendChild(el("span", String(n[k]))); b.setAttribute("aria-pressed", "false");
          b.onclick = function () { if (only[k]) delete only[k]; else only[k] = true; b.setAttribute("aria-pressed", only[k] ? "true" : "false"); draw(); };
          chips.appendChild(b);
        });
      }
      var left = rows.filter(unread), from = {}, parts = [];
      left.forEach(function (r) { var o = origin(r); from[o] = (from[o] || 0) + 1; });
      Object.keys(from).filter(Boolean).forEach(function (o) { parts.push(from[o] + " from " + o); });
      if (parts.length && from[""]) parts.push(from[""] + " from here");
      line.textContent = left.length ? many(left.length, "new thing", "new things") + (parts.length ? ": " + parts.join(", ") : "") + "." : "You are up to date.";
      rows.forEach(function (r) {
        var u = unread(r);
        r.className = "item news-item" + (u ? " unread" : " read");
        r.hidden = !seen(r) || (!everything && start.indexOf(r) < 0);
        var b = r.querySelector("[data-keep-unread]"); b.hidden = u;
      });
      all(".news-group", page).forEach(function (g) { g.hidden = !g.querySelector(".news-item:not([hidden])"); });
      $("[data-digest]").hidden = false;
      openAll.hidden = !rows.some(function (r) { return !r.hidden && unread(r); }); readAll.hidden = !left.length; undo.hidden = !before;
      toggle.textContent = everything ? "Show only what is new" : "Show earlier things too"; toggle.hidden = !start.length;
      var t = load("newsAt", 0);
      done.hidden = !!left.length || !t; done.textContent = t ? "Last checked " + new Date(t).toLocaleString(LOC) + "." : "";
    };
    function bind(r) {
      r.addEventListener("toggle", function () { if (r.open && read && unread(r) && !r.hasAttribute("data-kept")) setRead(r, true); r.removeAttribute("data-kept"); });
      r.querySelector("[data-keep-unread]").onclick = function () { r.open = false; setRead(r, false); r.querySelector("summary").focus(); };
    }
    rows.forEach(bind);
    // The list was made anew because something arrived.
    window.addEventListener("outpost-fresh", function () {
      if (page.contains(rows[0]) || !page.querySelector(".news-item")) return;
      var had = start && start.map(key), known = rows.map(key), was = {};
      rows.forEach(function (r) { if (r.open) was[key(r)] = 1; });
      rows = all(".news-item", page); rows.forEach(bind);
      rows.forEach(function (r) { if (was[key(r)]) r.open = true; });
      if (had) { start = rows.filter(function (r) { return had.indexOf(key(r)) >= 0 || known.indexOf(key(r)) < 0 && unread(r); }); if (start.length) everything = false; }
      draw();
    });
    openAll.onclick = function () {
      var first = null;
      before = JSON.stringify(read);
      rows.forEach(function (r) { if (!r.hidden && unread(r)) { first = first || r; r.open = true; read[key(r)] = version(r); } });
      saveRead(); draw(); mark(); if (first) first.scrollIntoView();
    };
    readAll.onclick = function () { before = JSON.stringify(read); rows.forEach(function (r) { if (seen(r)) read[key(r)] = version(r); }); saveRead(); draw(); mark(); undo.focus(); };
    undo.onclick = function () { read = JSON.parse(before); before = null; rows.forEach(function (r) { r.open = false; }); saveRead(); draw(); mark(); };
    toggle.onclick = function () { everything = !everything; draw(); };
    var asked = load("rules", null);
    if (secure && !(asked && Object.keys(asked.packs).length) && !load("packs", []).length) $("[data-choose]").hidden = false;
  })();

  var checking = null;
  function check() {
    if (checking) return checking;
    checking = outpost.ask("/api/v1/news").then(function (r) { if (!r.ok) throw 0; return r.json(); }).then(function (a) {
      var had = {}; items.forEach(function (n) { had[n.key] = n.version; });
      var first = !read, more = a.items.filter(function (n) { return had[n.key] !== n.version; });
      learn(a.items); keep("newsAt", Date.now()); more = more.filter(isNew);
      visit(); mark(); draw();
      var you = more.filter(function (n) { return n.you; })[0];
      if (!first && doc.hidden && you) shout(you.title, more.length > 1 ? "And " + many(more.length - 1, "other new thing", "other new things") : "", more.length > 1 ? "/new" : you.url, "news");
      else if (!first && doc.hidden && more.length) shout(many(more.length, "new thing", "new things") + " at " + $(".brand").textContent.trim(), more.slice(0, 3).map(function (n) { return n.title; }).join("\n"), "/new", "news");
      // This page was made before the newest things arrived.
      if (page && !window.outpostLive && !first && more.length && rendered < a.items[0].changed) tell("More has arrived since this page was made.", "/new");
    });
    var end = function () { checking = null; };
    checking.then(end, end);
    return checking;
  }

  // --- Notifications and reminders ----------------------------------------
  function allowed() { return "Notification" in window && Notification.permission === "granted" && load("notify", false); }
  function shout(title, body, url, tag) {
    if (!allowed() || !secure) return;
    navigator.serviceWorker.ready.then(function (w) { return w.showNotification(title, { body: body, tag: tag, icon: "/static/icon-192.png", data: { url: url } }); }).catch(function () {});
  }
  function reminders() { return load("reminders", []); }
  function saveReminders(l) { keep("reminders", l); if (read) saveRead(); listReminders(); }
  function version(k) { return (items.filter(function (n) { return n.key === k; })[0] || {}).version; }
  function due() {
    var now = Date.now();
    var l = reminders().filter(function (r) { return r.at > now - 6 * 3600000; }), changed = false;
    l.forEach(function (r) {
      if (r.told || now < r.at - r.lead * 60000) return;
      r.told = true; changed = true;
      var t = new Date(r.at), text = r.title + (r.at > now ? " starts " : " started ") + (iso(t) === iso(new Date()) ? "today" : t.toLocaleDateString(LOC)) + " at " + two(t.getHours()) + ":" + two(t.getMinutes()) + (r.place ? ", " + r.place : "") + "." + (version(r.key) && r.version && version(r.key) !== r.version ? " It has changed since you set this reminder." : "");
      tell(text, r.url); shout(r.title, text, r.url, r.url);
    });
    if (changed || l.length !== reminders().length) saveReminders(l);
  }
  function listReminders() {
    var box = $("[data-reminders]"), l = reminders();
    if (!box) return;
    box.hidden = !l.length; var ul = $("[data-reminder-list]"); ul.textContent = "";
    l.sort(function (a, b) { return a.at - b.at; }).forEach(function (r) {
      var li = el("li", "", "item"), a = el("a", r.title), b = el("button", "Forget it", "plain"); a.href = r.url; b.type = "button"; b.setAttribute("aria-label", "Forget the reminder for " + r.title);
      b.onclick = function () { saveReminders(reminders().filter(function (x) { return x.url !== r.url; })); };
      li.appendChild(a); li.appendChild(el("p", new Date(r.at).toLocaleString(LOC, { weekday: "long", day: "numeric", month: "long", hour: "2-digit", minute: "2-digit" }), "meta")); li.appendChild(b); ul.appendChild(li);
    });
  }
  all("[data-remind]").forEach(function (e) {
    var url = e.getAttribute("data-url"), b = e.querySelector("button"), pick = e.querySelector("select"), at = new Date(e.getAttribute("data-at")).getTime();
    if (!at || at < Date.now()) return;
    function mine() { return reminders().filter(function (r) { return r.url === url; })[0]; }
    function show() { var r = mine(); b.textContent = r ? "Reminder set. Take it off" : "Remind me"; pick.hidden = !!r; }
    var old = mine();
    if (old && old.at !== at) saveReminders(reminders().map(function (r) { if (r.url === url) { r.at = at; r.told = false; } return r; })); // it was moved
    b.onclick = function () {
      if (mine()) saveReminders(reminders().filter(function (r) { return r.url !== url; }));
      else {
        saveReminders(reminders().concat([{ url: url, title: e.getAttribute("data-title"), place: e.getAttribute("data-place"), key: e.getAttribute("data-key"), version: version(e.getAttribute("data-key")), at: at, lead: Number(pick.value) }]));
        turnOn();
      }
      show(); due();
    };
    show(); e.hidden = false;
  });
  function status(t) { var s = $("[data-notify-status]"); if (s) s.textContent = t; }
  function turnOn() {
    if (!secure || !("Notification" in window)) return;
    Notification.requestPermission().then(function (p) {
      keep("notify", p === "granted"); notifyUI();
      if (p !== "granted") return;
      navigator.serviceWorker.ready.then(function (w) {
        if (w.periodicSync) return w.periodicSync.register("news", { minInterval: 6 * 3600000 });
      }).catch(function () {}); // only for installed apps, on some browsers
    });
  }
  function notifyUI() {
    var box = $("[data-notify]"), b = $("[data-notify-on]");
    if (!box || !secure || !("Notification" in window)) return;
    box.hidden = false; b.textContent = allowed() ? "Turn off notifications" : "Turn on notifications"; b.disabled = Notification.permission === "denied";
    status(Notification.permission === "denied" ? "This browser is set to block them for this site." : allowed() ? "They are on." : "");
    b.onclick = function () { if (allowed()) { keep("notify", false); notifyUI(); } else turnOn(); };
  }

  // --- Forms that can wait --------------------------------------------------
  // Out of range, answers and new events are kept and sent on the next visit.
  function encode(form) {
    var out = [];
    Array.prototype.forEach.call(form.elements, function (i) {
      if (!i.name || i.disabled || i.type === "submit" || i.type === "button" || ((i.type === "checkbox" || i.type === "radio") && !i.checked)) return;
      out.push(encodeURIComponent(i.name) + "=" + encodeURIComponent(i.value));
    });
    return out;
  }
  function post(p) {
    return outpost.ask(p.url, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: p.body }).then(function (r) {
      if (r.status === 429 || r.status >= 500) return { wait: true };
      return r.json().catch(function () { return { error: r.status === 403 ? "sign in first, because this outpost only takes contributions from people with an account" : "the outpost did not understand it" }; });
    });
  }
  function keepCode(p, a) {
    var l = load("answers", {}), had = l[p.spot] || {};
    p.answer.code = a.code || had.code || ""; l[p.spot] = p.answer; keep("answers", l);
  }
  function later() { return load("later", []); }
  function sendLater() {
    var p = later()[0];
    if (!p) return;
    post(p).then(function (a) {
      if (a.wait) return;
      keep("later", later().slice(1)); waiting();
      if (a.error) tell("Your saved " + p.what + " for " + p.title + " was refused: " + a.error + ".", p.what === "answer" ? p.url : "");
      else {
        tell("Your saved " + p.what + " was sent. " + (a.message || ""), a.url);
        if (p.spot) keepCode(p, a);
        else { if (a.url) outpost.wrote(a.url); if (a.code) tell("Write down this code. You need it to change " + a.title + ": " + a.code); }
      }
      sendLater();
    }).catch(function () {});
  }
  function waiting() {
    var e = $("[data-waiting]"), n = later().length + load("outbox", []).length;
    if (e) { e.hidden = !n; e.textContent = many(n, "thing you wrote is", "things you wrote are") + " waiting on this device, and will be sent when you are in range."; }
  }
  all("form[data-later]").forEach(function (f) {
    var spot = f.getAttribute("data-keep-code"), mine = spot && load("answers", {})[spot], btn = f.querySelector("button:not([type=button])"), out = el("p", "", "form-status"), once = Math.random().toString(36).slice(2) + Date.now().toString(36);
    out.setAttribute("role", "status"); f.appendChild(out);
    if (mine && f.elements.name) {
      Array.prototype.forEach.call(f.elements.answer, function (i) { i.checked = i.value === mine.answer; });
      f.elements.name.value = mine.name; f.elements.count.value = mine.count; f.elements.note.value = mine.note || "";
      if (mine.code) { f.elements.code.value = mine.code; $("[data-code-box]").hidden = true; }
      btn.textContent = "Change my answer"; out.textContent = later().some(function (p) { return p.spot === spot; }) ? "Your answer is waiting to be sent." : "You answered from this device before.";
    }
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var title = f.elements.title ? f.elements.title.value : $("h1").textContent;
      var p = { url: f.getAttribute("action") || location.pathname + location.search, body: encode(f).concat("later=1", "once=" + once, "written=" + Date.now()).join("&"), what: f.getAttribute("data-later"), title: title };
      if (spot) {
        var pick = f.querySelector("[name=answer]:checked"); p.spot = spot;
        p.answer = { answer: pick ? pick.value : "", name: f.elements.name ? f.elements.name.value : "", count: f.elements.count.value, note: f.elements.note.value };
      }
      btn.disabled = true; out.textContent = "Sending…";
      post(p).then(function (a) {
        btn.disabled = false;
        if (a.wait) { out.textContent = "The outpost is busy. Try again in a moment."; return; }
        if (a.error) { out.textContent = "Not sent: " + a.error + "."; return; }
        if (spot && f.elements.name) keepCode(p, a);
        else { if (a.url && !spot) outpost.wrote(a.url); if (a.code) keep("codes", load("codes", []).concat([{ title: a.title, url: a.url, code: a.code }])); }
        try { sessionStorage.setItem("told", a.message); } catch (e) {}
        if (bare(a.url) === here) { location.hash = a.url.split("#")[1] || ""; location.reload(); } else location.href = a.url;
      }).catch(function () {
        btn.disabled = false;
        var l = later().filter(function (x) { return !spot || x.spot !== spot; }).concat([p]);
        if (!keep("later", l)) { out.textContent = "The outpost is out of range, and this browser cannot store it. Try again in range."; return; }
        if (spot) keepCode(p, {}); else f.reset();
        once = Math.random().toString(36).slice(2) + Date.now().toString(36);
        out.textContent = "The outpost is out of range. This is kept here and sent the next time you open the site in range.";
      });
    });
  });
  // Parts of a form that only matter for some choices.
  all("select[data-shows]").forEach(function (s) {
    function show() { all("[data-shown-for]", s.form).forEach(function (e) { e.hidden = e.getAttribute("data-shown-for").split(" ").indexOf(s.value) < 0; }); }
    s.addEventListener("change", show); show();
  });

  // --- Out of range -----------------------------------------------------------
  // Links to pages that are not saved here are greyed out, and so are buttons
  // that need the outpost.
  var WAITS = (secure ? "form[action='/search'],[data-find]," : "") + "[data-later],[data-outbox],[data-theme-form],[data-rules]";
  function saved(u) { return secure ? outpost.match(u, { ignoreVary: true }).then(function (x) { return !!x; }, function () { return false; }) : Promise.resolve(false); }
  function leave() {
    var known = {};
    frames(false); all(".inside").forEach(function (e) { e.parentNode.removeChild(e); }); insideArchives();
    all("a[href]").forEach(function (a) {
      if (a.hasAttribute("data-was")) return;
      var u; try { u = new URL(a.href); } catch (e) { return; }
      if (u.origin !== location.origin || /^(blob|mailto|tel|data):/.test(u.protocol)) return;
      var k = u.pathname + u.search;
      if (k === location.pathname + location.search) return;
      (known[k] = known[k] || saved(k)).then(function (yes) {
        if (root.getAttribute("data-range") !== "out" || yes) return;
        a.classList.add("away"); a.setAttribute("aria-disabled", "true"); if (a.parentNode.matches("li.item")) a.parentNode.classList.add("not-here"); if (!a.title) { a.title = "Not saved on this device"; a.setAttribute("data-untitle", ""); }
      });
    });
    all("form").forEach(function (f) {
      if (f.matches(WAITS)) return;
      all("button:not([type=button]),input[type=submit]", f).forEach(function (b) { if (!b.disabled) { b.disabled = true; b.setAttribute("data-away", ""); } });
    });
    all("[data-save]:not([data-kept]),[data-file]:not([data-kept])").forEach(function (b) { if (!b.disabled) { b.disabled = true; b.setAttribute("data-away", ""); } });
  }
  // An archive is too large to keep, but pages saved from it are shown with it.
  function insideArchives() {
    if (!secure) return;
    var mine = load("saved", {}), urls = Object.keys(mine), maps = load("maps", {});
    // A map saved on this device opens on the map page.
    Object.keys(maps).forEach(function (path) {
      var u = path.split("/").map(encodeURIComponent).join("/");
      all("li.item>a[href^='/library/']").forEach(function (a) { var k = a.getAttribute("href"); if (decodeURIComponent(k) === "/library/" + path) { a.setAttribute("data-was", k); a.href = "/maps#map=" + u; } });
    });
    all("li.item>a[href^='/read/'],li.item>a[data-was]").forEach(function (a) {
      var k = a.getAttribute("data-was") || a.getAttribute("href"), li = a.parentNode, l = urls.filter(function (u) { return u.replace(/^\/zim\//, "/read/").indexOf(k) === 0 && u !== k; });
      if (!/^\/read\/[^\/]+\/$/.test(k) || !l.length) return;
      var box = el("div", "", "inside"), ul = el("ul"), more = "/offline#in=" + k.split("/")[2];
      box.appendChild(el("p", (l.some(function (u) { return mine[u].file; }) ? many(l.length, "page or file", "pages and files") : many(l.length, "page", "pages")) + " from here on this device:"));
      l.slice(0, 6).forEach(function (u) { var i = el("li"), x = el("a", mine[u].title || mine[u]); x.href = u; i.appendChild(x); ul.appendChild(i); });
      if (l.length > 6) { var i = el("li"), x = el("a", "All " + l.length); x.href = more; i.appendChild(x); ul.appendChild(i); }
      box.appendChild(ul); li.appendChild(box);
      a.setAttribute("data-was", k); a.href = more;
      saved(k).then(function (yes) { if (yes) { a.href = k; a.removeAttribute("data-was"); } });
    });
  }
  // Archive programs run in a frame that saved copies cannot reach.
  function frames(on) { all("[data-frame-note]").forEach(function (n) { n.hidden = on; }); all("iframe.original").forEach(function (f) { f.hidden = !on; }); }
  function back() {
    if ($("iframe.original[hidden]")) { frames(true); all("iframe.original").forEach(function (f) { f.src = f.getAttribute("src"); }); }
    all(".inside,.not-saved").forEach(function (e) { e.parentNode.removeChild(e); });
    all("a[data-was]").forEach(function (a) { a.href = a.getAttribute("data-was"); a.removeAttribute("data-was"); });
    all(".not-here").forEach(function (e) { e.classList.remove("not-here"); });
    all("a.away").forEach(function (a) { a.classList.remove("away"); a.removeAttribute("aria-disabled"); if (a.hasAttribute("data-untitle")) { a.removeAttribute("title"); a.removeAttribute("data-untitle"); } });
    all("[data-away]").forEach(function (b) { b.disabled = false; b.removeAttribute("data-away"); });
  }
  doc.addEventListener("click", function (ev) {
    var a = ev.target.closest && ev.target.closest("a.away");
    if (!a) return;
    ev.preventDefault();
    all(".told.missing,.not-saved").forEach(function (e) { e.parentNode.removeChild(e); });
    var li = a.closest("li.item");
    if (li) { // say so right there, and keep the place in the list
      var p = el("p", "This is not saved on this device. In range, open it and press “Save for offline”.", "not-saved"); p.setAttribute("role", "status");
      li.appendChild(p); return;
    }
    tell("“" + a.textContent.trim() + "” is not saved on this device. You can open it in range."); $(".told").className += " missing"; window.scrollTo(0, 0);
  });
  function range() {
    var now = root.getAttribute("data-range");
    if (now === "out") { leave(); return; }
    if (now !== "in") return;
    back();
    check().catch(function () {}); sendLater();
    if (outpost.flush) outpost.flush().catch(function () {});
  }
  window.addEventListener("outpost-range", function () { range(); });
  // The open page was brought up to date, so what is on it counts as seen.
  window.addEventListener("outpost-fresh", function () { rendered = Number(doc.body.getAttribute("data-rendered")) || rendered; check().catch(function () {}); });
  setInterval(due, 30000);
  setInterval(function () { if (root.getAttribute("data-range") === "in") check().catch(function () {}); }, 5 * 60000);

  if (read) { visit(); mark(); draw(); }
  listReminders(); notifyUI(); due(); waiting(); range();
})();
