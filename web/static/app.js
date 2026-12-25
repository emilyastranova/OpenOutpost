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
  // --- Pictures ---------------------------------------------------------
  // Photos are made smaller here, before sending, so they cross a weak signal
  // quickly. The outpost does the same for browsers that cannot.
  var FORMATS = /^image\/(jpeg|png|gif)$/;
  function turned() { return window.CSS && CSS.supports && CSS.supports("image-orientation", "from-image"); }
  function draw(file, side, quality) {
    return new Promise(function (ok, bad) {
      var i = new Image(), u = URL.createObjectURL(file);
      i.onerror = function () { URL.revokeObjectURL(u); bad(new Error("this browser cannot read " + file.name + ". Save it as a JPEG and try again")); };
      i.onload = function () {
        var k = Math.min(1, side / Math.max(i.naturalWidth, i.naturalHeight)), c = doc.createElement("canvas");
        c.width = Math.max(1, Math.round(i.naturalWidth * k)); c.height = Math.max(1, Math.round(i.naturalHeight * k));
        var g = c.getContext("2d");
        g.fillStyle = "#fff"; g.fillRect(0, 0, c.width, c.height); g.imageSmoothingQuality = "high";
        g.drawImage(i, 0, 0, c.width, c.height); URL.revokeObjectURL(u);
        c.toBlob(function (b) { if (b) ok(b); else bad(new Error("this browser could not shrink " + file.name)); }, "image/jpeg", quality);
      };
      i.src = u;
    });
  }
  function shrink(file) {
    if (FORMATS.test(file.type) && (file.size < 150000 || (file.type === "image/jpeg" && !turned()))) return Promise.resolve(file);
    return draw(file, 1600, 0.78).then(function (b) { return FORMATS.test(file.type) && file.size < b.size ? file : b; });
  }
  function original(file) { return FORMATS.test(file.type) ? Promise.resolve(file) : draw(file, 1e9, 0.92); }
  function all(files, f) { return Promise.all(Array.prototype.map.call(files, f)); }
  function mb(list) {
    var n = 0; Array.prototype.forEach.call(list, function (b) { n += b.size; });
    return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB";
  }
  function dataURL(b) { return new Promise(function (ok, bad) { var r = new FileReader(); r.onload = function () { ok(r.result); }; r.onerror = bad; r.readAsDataURL(b); }); }
  function fromDataURL(s) {
    var raw = atob(s.split(",")[1]), a = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) a[i] = raw.charCodeAt(i);
    return new Blob([a], { type: s.slice(5, s.indexOf(";")) });
  }
  function Refused(m) { this.message = m; }
  // Sends pictures one after another, then calls back with their IDs.
  function upload(blobs, full, caption, tell) {
    var out = [];
    function next(n) {
      if (n === blobs.length) return Promise.resolve(out);
      if (tell) tell("Sending picture " + (n + 1) + " of " + blobs.length + "…");
      return fetch("/api/v1/images" + (full ? "?quality=full" : ""), { method: "POST", body: blobs[n] }).then(function (r) {
        return r.json().then(function (a) {
          if (r.status === 429 || r.status >= 500) throw new Error("busy");
          if (!r.ok) throw new Refused(a.error);
          out.push({ id: a.id, caption: caption }); return next(n + 1);
        });
      });
    }
    return next(0);
  }
  each("[data-pictures]", function (box) {
    var pick = box.querySelector("[type=file]"), more = box.querySelector("[data-picture-options]");
    function label(k, t) { box.querySelector('[data-size="' + k + '"]').textContent = t; }
    function change() {
      var files = pick.files;
      more.hidden = !files.length;
      label("small", ""); label("full", files.length ? "(" + mb(files) + ")" : "");
      if (files.length) all(files, shrink).then(function (l) { if (files === pick.files) label("small", "(about " + mb(l) + ")"); }).catch(function () {});
    }
    pick.addEventListener("change", change); change();
  });

  function flush() {
    var box = load("outbox", []);
    if (!box.length) return;
    // Take the first item, and only drop it once the outpost has answered.
    var p = box[0], later = p.pictures || [];
    upload(later.map(fromDataURL), false, p.caption || "").then(function (ids) {
      var q = {}; for (var k in p) if (k !== "pictures" && k !== "caption") q[k] = p[k];
      q.images = (p.images || []).concat(ids);
      return send(q);
    }, function (e) {
      if (e instanceof Refused) return { ok: false, status: 400, json: function () { return Promise.resolve({ error: e.message }); } };
      throw e;
    }).then(function (r) {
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
      var pick = f.querySelector("[type=file]"), files = pick ? pick.files : [], full = !!f.querySelector("[name=quality][value=full]:checked");
      p.images = [];
      Array.prototype.forEach.call(f.querySelectorAll("[name=keep]:checked"), function (k) { p.images.push({ id: k.value, caption: g("caption-" + k.value) }); });
      if (p.images.length + files.length > 6) { out.textContent = "Not posted: you can add up to 6 pictures."; return; }
      btn.disabled = true; out.textContent = files.length ? "Preparing pictures…" : "Sending…";
      all(files, full ? original : shrink).catch(function (e) { throw new Refused(e.message); })
        .then(function (blobs) { return upload(blobs, full, g("caption"), function (t) { out.textContent = t; }); })
        .then(function (ids) { out.textContent = "Sending…"; var q = JSON.parse(JSON.stringify(p)); q.images = q.images.concat(ids); return send(q); })
        .then(function (r) {
        return r.json().then(function (a) {
          btn.disabled = false;
          if (!r.ok) { out.textContent = "Not posted: " + a.error + "."; return; }
          f.reset();
          if (a.url.split("#")[0] === location.pathname) { location.hash = a.id; location.reload(); } else location.href = a.url;
        });
      }).catch(function (e) {
        btn.disabled = false;
        if (e instanceof Refused) { out.textContent = "Not posted: " + e.message + "."; return; }
        // Only the smaller pictures fit in the browser's storage.
        return all(files, shrink).then(function (l) { return all(l, dataURL); }).then(function (l) {
          p.pictures = l; p.caption = g("caption");
          var box = load("outbox", []); box.push(p);
          if (keep("outbox", box)) {
            f.reset(); out.textContent = "The outpost is out of range. This will be sent the next time you open the site in range." + (full && l.length ? " The smaller pictures will be sent, not the originals." : "");
          } else if (l.length) out.textContent = "The outpost is out of range, and the pictures are too large for this browser to keep. Remove some and try again, or keep this page open.";
          else out.textContent = "The outpost is out of range, and this browser cannot store your text. Copy it somewhere safe.";
        });
      });
    });
  });

  // --- Pages that are still working -------------------------------------
  // Only the changing parts are replaced, so nothing being filled in is lost.
  // E-ink screens flash when they change, so there it is left to a link.
  var live = $("[data-refresh]");
  if (live && !eink) {
    var again = function () {
      fetch(live.getAttribute("data-refresh"), { cache: "no-store" }).then(function (r) { return r.text(); }).then(function (t) {
        var d = new DOMParser().parseFromString(t, "text/html");
        each("[data-live]", function (e) {
          var n = d.querySelector('[data-live="' + e.getAttribute("data-live") + '"]');
          if (n && n.innerHTML !== e.innerHTML && !e.contains(doc.activeElement)) e.innerHTML = n.innerHTML;
        });
        if (d.querySelector("[data-refresh]")) setTimeout(again, 3000);
      }).catch(function () { setTimeout(again, 15000); });
    };
    setTimeout(again, 2000);
  }

  var totals = $("[data-totals]");
  if (totals) {
    $("[data-estimate]").hidden = true;
    var count = function () {
      var n = 0, x = 0, free = totals.getAttribute("data-free");
      each("[data-totals] [name=item]:checked", function (i) { n += Number(i.getAttribute("data-bytes")); x += Number(i.getAttribute("data-index")); });
      var show = function (b) { return b < 1e9 ? Math.round(b / 1e6) + " MB" : (b / 1e9).toFixed(1) + " GB"; };
      status("[data-total]", show(n)); status("[data-index-total]", show(x));
      $("[data-tight]").hidden = !free || n + (totals.elements.index.checked ? x : 0) <= Number(free);
    };
    totals.addEventListener("change", count); count();
  }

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
        var brand = d.querySelector("link[data-brand]");
        if (brand) imgs.push(brand.getAttribute("href"));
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
