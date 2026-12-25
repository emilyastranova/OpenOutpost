/* Everything on the site works without this file. It adds saving pages for
   offline use, sending posts later when out of range, and page turning on
   e-ink screens. Written in old-style JavaScript for old devices. */
(function () {
  "use strict";
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  function each(s, f) { Array.prototype.forEach.call(doc.querySelectorAll(s), f); }
  function load(k, d) { try { return JSON.parse(localStorage.getItem(k)) || d; } catch (e) { return d; } }
  function keep(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); return true; } catch (e) { return false; } }

  // Saved pages may have been stored with the other stylesheet.
  var eink = /(^|; )view=eink/.test(doc.cookie), css = $("link[data-v]");
  if (css && /(^|; )view=/.test(doc.cookie) && eink !== /eink\.css/.test(css.href)) {
    css.href = "/static/" + (eink ? "eink" : "style") + ".css?v=" + css.getAttribute("data-v");
  }

  // Whole-screen page turns avoid the smearing that scrolling causes on e-ink.
  var pager = $("[data-pager]");
  if (pager) {
    pager.hidden = false;
    each("[data-turn]", function (b) {
      b.onclick = function () { window.scrollBy(0, Number(b.getAttribute("data-turn")) * (window.innerHeight - pager.offsetHeight - 40)); };
    });
  }

  each("[data-remember]", function (i) {
    var k = "field." + i.getAttribute("data-remember");
    if (!i.value) i.value = load(k, "");
    i.addEventListener("change", function () { keep(k, i.value); });
  });

  if (!window.fetch || !window.Promise) return;

  function status(s, t) { var e = $(s); if (e) e.textContent = t; }

  // --- Sending later ---------------------------------------------------
  function send(p) {
    return fetch("/api/v1/posts", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(p) });
  }
  function flush() {
    var box = load("outbox", []);
    if (!box.length) return;
    // Take the first item, and only drop it once the outpost has answered.
    send(box[0]).then(function (r) {
      if (r.status === 429 || r.status >= 500) return;
      return r.json().then(function (a) {
        var rest = load("outbox", []); rest.shift(); keep("outbox", rest);
        note(r.ok ? "Your saved " + (box[0].kind || "post") + " was sent." : "Your saved " + (box[0].kind || "post") + " was refused: " + a.error + ". Its text: " + (box[0].title || "") + " " + box[0].body);
        if (r.ok) flush();
      });
    }).catch(function () {});
  }
  function note(t) { var n = $("[data-saved-copy]"); n.hidden = false; n.textContent = t; }

  each("form[data-outbox]", function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var g = function (n) { var e = f.elements[n]; return e ? e.value : ""; };
      var p = { kind: f.getAttribute("data-outbox"), title: g("title"), body: g("body"), author: g("author"), category: g("category"), replaces: g("replaces"), parent: f.getAttribute("data-parent") || "" };
      var out = f.querySelector("[data-outbox-status]"), btn = f.querySelector("button");
      btn.disabled = true; out.textContent = "Sending…";
      send(p).then(function (r) {
        return r.json().then(function (a) {
          btn.disabled = false;
          if (!r.ok) { out.textContent = "Not posted: " + a.error + "."; return; }
          f.reset();
          if (a.url.split("#")[0] === location.pathname) { location.hash = a.id; location.reload(); } else location.href = a.url;
        });
      }).catch(function () {
        btn.disabled = false;
        var box = load("outbox", []); box.push(p);
        if (keep("outbox", box)) { f.reset(); out.textContent = "The outpost is out of range. This will be sent the next time you open the site in range."; }
        else out.textContent = "The outpost is out of range, and this browser cannot store your text. Copy it somewhere safe.";
      });
    });
  });

  // --- Am I looking at a saved copy? -----------------------------------
  fetch("/api/v1/status", { cache: "no-store" }).then(function (r) {
    if (!r.ok) throw 0;
    flush();
    autoSync();
  }).catch(function () {
    if (doc.querySelector("[data-packs]") && location.pathname !== "/offline") {
      note("The outpost is out of range, and that page is not saved on this device. Here is what is.");
      return;
    }
    var t = new Date(Number(doc.body.getAttribute("data-rendered")) * 1000);
    note("The outpost is out of range. This copy was saved " + t.toLocaleString() + ".");
  });

  // --- Saving for offline ----------------------------------------------
  var can = window.isSecureContext && "serviceWorker" in navigator && "caches" in window;
  if (!can) { each("[data-insecure]", function (e) { e.hidden = false; }); return; }
  // Saved pages are useless without the worker that serves them, so saving
  // waits for it and fails out loud if it could not be installed.
  var worker = navigator.serviceWorker.register("/sw.js");
  worker.catch(function () {});

  function savePage(cache, url) {
    // Without cookies, so an operator's tools never end up in a saved copy.
    return fetch(url, { credentials: "omit", cache: "no-cache" }).then(function (r) {
      if (!r.ok) throw new Error(url);
      return r.clone().text().then(function (html) {
        var d = new DOMParser().parseFromString(html, "text/html"), imgs = [];
        Array.prototype.forEach.call(d.querySelectorAll("img[src]"), function (i) {
          var u = new URL(i.getAttribute("src"), location.origin);
          if (u.origin === location.origin) imgs.push(u.pathname + u.search);
        });
        return cache.put(url, r).then(function () {
          return Promise.all(imgs.map(function (u) { return cache.add(u).catch(function () {}); }));
        }).then(function () {
          var h = d.querySelector("h1"), idx = load("saved", {});
          idx[url] = h ? h.textContent : url; keep("saved", idx);
        });
      });
    });
  }
  function drop(cache, url) { var i = load("saved", {}); delete i[url]; keep("saved", i); return cache.delete(url); }

  function sync(chosen, report) {
    return worker.then(function () { return Promise.all([caches.open("saved"), fetch("/api/v1/packs").then(function (r) { return r.json(); })]); }).then(function (x) {
      var cache = x[0], had = load("packurls", {}), now = {}, todo = [], done = 0, failed = 0;
      x[1].packs.forEach(function (p) {
        if (chosen.indexOf(p.id) >= 0) { now[p.id] = p.urls; todo = todo.concat(p.urls); }
      });
      // Pages the operator has removed, or that are no longer wanted.
      var gone = [];
      Object.keys(had).forEach(function (k) { had[k].forEach(function (u) { if (todo.indexOf(u) < 0) gone.push(u); }); });
      function next() {
        if (!todo.length) return Promise.resolve();
        var u = todo.shift();
        return savePage(cache, u).catch(function () { failed++; }).then(function () { done++; report("Saved " + done + " of " + (done + todo.length)); return next(); });
      }
      return Promise.all(gone.map(function (u) { return drop(cache, u); })).then(next).then(function () {
        keep("packurls", now); keep("synced", Date.now());
        report(failed ? done - failed + " pages saved, " + failed + " could not be saved. Try again in better range." : "Up to date. " + done + " pages saved.");
      });
    });
  }
  function autoSync() {
    var c = load("packs", []);
    if (can && c.length && Date.now() - load("synced", 0) > 10 * 60 * 1000) sync(c, function () {}).catch(function () {});
  }

  var btn = $("[data-save]");
  if (btn) {
    btn.hidden = false;
    btn.onclick = function () {
      status("[data-save-status]", "Saving…");
      worker.then(function () { return caches.open("saved"); }).then(function (c) { return savePage(c, location.pathname + location.search); })
        .then(function () { status("[data-save-status]", "Saved. Find it under Take it with you."); })
        .catch(function () { status("[data-save-status]", "Could not save. The outpost may be out of range, or this browser may not allow it. Use a download instead."); });
    };
  }

  var app = $("[data-app]");
  if (app) {
    app.hidden = false;
    var list = function () {
      var ul = $("[data-saved]"), idx = load("saved", {}), urls = Object.keys(idx);
      ul.textContent = urls.length ? "" : "Nothing saved yet.";
      urls.forEach(function (u) {
        var li = doc.createElement("li"), a = doc.createElement("a"), b = doc.createElement("button");
        li.className = "item"; a.href = u; a.textContent = idx[u]; b.textContent = "Delete"; b.type = "button";
        b.setAttribute("aria-label", "Delete " + idx[u]);
        b.onclick = function () { caches.open("saved").then(function (c) { return drop(c, u); }).then(list); };
        li.appendChild(a); li.appendChild(doc.createTextNode(" ")); li.appendChild(b); ul.appendChild(li);
      });
    };
    list();
    fetch("/api/v1/packs").then(function (r) { return r.json(); }).then(function (d) {
      var c = load("packs", []);
      d.packs.forEach(function (p) {
        var l = doc.createElement("label"), i = doc.createElement("input");
        l.className = "radio"; i.type = "checkbox"; i.value = p.id; i.checked = c.indexOf(p.id) >= 0;
        l.appendChild(i); l.appendChild(doc.createTextNode(" " + p.title + " (" + p.urls.length + (p.urls.length === 1 ? " page, " : " pages, ") + Math.max(1, Math.round(p.bytes / 1000)) + " KB plus pictures)"));
        $("[data-packs]").appendChild(l);
      });
    }).catch(function () { $("[data-packs]").textContent = "The outpost is out of range, so nothing can be updated now."; });
    $("[data-sync]").onclick = function () {
      var c = []; each("[data-packs] input", function (i) { if (i.checked) c.push(i.value); });
      keep("packs", c);
      if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
      sync(c, function (t) { status("[data-sync-status]", t); }).then(list)
        .catch(function () { status("[data-sync-status]", "Could not save. The outpost may be out of range, or this browser may not allow it. The downloads above still work."); });
    };
  }
})();
