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
  // Light or dark, without reloading the page. This also works out of range.
  var root = doc.documentElement, picked = /(?:^|; )theme=(light|dark)/.exec(doc.cookie), themer = $("[data-theme-form]");
  if (picked) root.setAttribute("data-theme", picked[1]);
  if (themer) themer.onclick = function (ev) {
    var b = ev.target;
    while (b && b !== themer && b.nodeName.toLowerCase() !== "button") b = b.parentNode;
    if (!b || b === themer) return;
    ev.preventDefault();
    root.setAttribute("data-theme", b.value);
    doc.cookie = "theme=" + b.value + "; path=/; max-age=157680000; samesite=lax";
    var other = themer.querySelector(b.value === "dark" ? ".to-light" : ".to-dark");
    if (other) other.focus();
  };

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
        if (r.ok && a.code) { // shown until the reader closes it, because it cannot be looked up again
          var c = load("codes", []); c.push({ title: a.title, url: a.url, code: a.code }); keep("codes", c); codes();
        }
        if (r.ok) flush();
      });
    }).catch(function () {});
  }
  // A guest's code for something just added is shown on its page.
  function fresh(a) { keep("codes", load("codes", []).concat([{ title: a.title, url: a.url, code: a.code }])); if (a.url.split("#")[0] === location.pathname) location.reload(); else location.href = a.url; }
  function codes() {
    var l = load("codes", []), old = $("[data-codes]"), main = $("#main");
    if (old) old.parentNode.removeChild(old);
    if (!l.length || !main) return;
    var box = doc.createElement("div"); box.className = "wrap"; box.setAttribute("data-codes", "");
    var in_ = doc.createElement("div"); in_.className = "receipt"; in_.setAttribute("role", "status"); box.appendChild(in_);
    var line = function (t, c) { var p = doc.createElement("p"); p.textContent = t; if (c) p.className = c; in_.appendChild(p); };
    line("Write this down. You need it to change or take down what you added, and it is shown only once.");
    l.forEach(function (x) { if (l.length > 1 || x.url.split("#")[0] !== location.pathname) line((x.title || "Reply") + ":"); line(x.code, "code"); });
    var b = doc.createElement("button"); b.type = "button"; b.textContent = "I have written it down";
    b.onclick = function () { keep("codes", []); codes(); };
    in_.appendChild(b); main.insertBefore(box, main.firstChild);
  }
  codes();
  function note(t) { var n = $("[data-saved-copy]"); n.hidden = false; n.textContent = t; }

  each("form[data-outbox]", function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var g = function (n) { var e = f.elements[n]; return e ? e.value : ""; };
      var p = { kind: f.getAttribute("data-outbox"), title: g("title"), body: g("body"), author: g("author"), category: g("category"), replaces: g("replaces"), code: g("code"), parent: f.getAttribute("data-parent") || "", lat: g("lat"), lon: g("lon"), days: g("days") };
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
          if (a.code) { fresh(a); return; }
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
  // news.js greys out what needs the outpost.
  function range(is) {
    if (root.getAttribute("data-range") === is) return;
    root.setAttribute("data-range", is);
    var e = doc.createEvent("Event"); e.initEvent("outpost-range", false, false); window.dispatchEvent(e);
  }
  var slow = setTimeout(function () { range("out"); }, 8000);
  fetch("/api/v1/status", { cache: "no-store" }).then(function (r) {
    if (!r.ok) throw 0;
    clearTimeout(slow); range("in");
    flush();
    autoSync();
    return r.json().then(function (a) { handIn(a.key); });
  }).catch(function () {
    clearTimeout(slow); range("out");
    if (doc.querySelector("[data-packs]") && location.pathname !== "/offline") {
      note(location.pathname === "/search" ? "The outpost is out of range, so this searches only what is saved on this device." : "The outpost is out of range, and that page is not saved on this device. Here is what is.");
      return;
    }
    if (location.pathname === "/offline") { note("The outpost is out of range. You can still open everything listed here."); return; }
    var t = new Date(Number(doc.body.getAttribute("data-rendered")) * 1000);
    note("Out of range. This copy is from " + t.toLocaleString([], { dateStyle: "medium", timeStyle: "short" }) + ". Greyed-out links are not on this device. ");
    if (can) { var all = doc.createElement("a"); all.href = "/offline"; all.textContent = "See what is saved"; $("[data-saved-copy]").appendChild(all); }
  });

  // --- Saving for offline ----------------------------------------------
  var can = window.isSecureContext && "serviceWorker" in navigator && "caches" in window;
  if (!can) { each("[data-insecure]", function (e) { e.hidden = false; }); return; }
  // Saved pages are useless without the worker that serves them, so saving
  // waits for it and fails out loud if it could not be installed.
  var worker = navigator.serviceWorker.register("/sw.js").then(function (reg) {
    // Registered is not yet working: wait until it is ready to answer.
    return reg.active || Promise.race([navigator.serviceWorker.ready, new Promise(function (ok, no) { setTimeout(no, 20000); })]);
  });
  worker.catch(function () {});

  // The video and sound of a page: the first version this browser can play,
  // with its subtitles and still picture.
  function mediaOf(d) {
    var out = [];
    function add(a) { var u = a && new URL(a, location.origin); if (u && u.origin === location.origin && out.indexOf(u.pathname + u.search) < 0) out.push(u.pathname + u.search); }
    Array.prototype.forEach.call(d.querySelectorAll("video,audio"), function (m) {
      var probe = doc.createElement(m.tagName), all = Array.prototype.slice.call(m.querySelectorAll("source[src]"));
      var one = all.filter(function (s) { var t = s.getAttribute("type"); return !t || probe.canPlayType(t); })[0] || all[0];
      add(m.getAttribute("src") || (one && one.getAttribute("src"))); add(m.getAttribute("poster"));
      Array.prototype.forEach.call(m.querySelectorAll("track[src]"), function (t) { add(t.getAttribute("src")); });
    });
    return out;
  }
  function sizeOf(u) { return fetch(u, { method: "HEAD" }).then(function (r) { return r.ok ? Number(r.headers.get("Content-Length")) || 0 : 0; }); }
  // saveMedia stores the files, or fails: a page without its video is not saved.
  function saveMedia(cache, urls, report) {
    var got = 0;
    return urls.reduce(function (p, u) {
      return p.then(function () { return cache.match(u); }).then(function (hit) {
        if (hit) return hit.blob().then(function (b) { got += b.size; });
        return fetch(u).then(function (r) {
          if (r.status !== 200) throw new Error(u);
          var c = r.body && r.clone(), put = cache.put(u, r);
          if (!c) return put.then(function () { return cache.match(u); }).then(function (x) { return x.blob(); }).then(function (b) { got += b.size; });
          var from = c.body.getReader();
          return Promise.all([put, (function next() { return from.read().then(function (x) { if (x.done) return; got += x.value.length; report(got); return next(); }); })()]);
        });
      });
    }, Promise.resolve()).then(function () { return got; });
  }

  function savePage(cache, url) {
    // Without cookies, so an operator's tools never end up in a saved copy.
    return fetch(url, { credentials: "omit", cache: "no-cache" }).then(function (r) {
      if (!r.ok) throw new Error(url);
      return r.clone().text().then(function (html) {
        var d = new DOMParser().parseFromString(html, "text/html"), more = [], h = d.querySelector("h1");
        Array.prototype.forEach.call(d.querySelectorAll("img[src],script[src],link[rel=stylesheet]"), function (i) {
          var u = new URL(i.getAttribute("src") || i.getAttribute("href"), location.origin);
          if (u.origin === location.origin && (u.pathname.indexOf("/static/") || i.hasAttribute("data-brand"))) more.push(u.pathname + u.search);
        });
        return cache.put(url, r).then(function () {
          return Promise.all(more.map(function (u) {
            // Pictures never change under the same address, so one copy will do.
            return cache.match(u).then(function (hit) { return hit && u.indexOf("/images/") === 0 ? hit : cache.add(u).then(function () { return cache.match(u); }); })
              .then(function (x) { return x ? x.clone().blob() : null; }).then(function (b) { return b ? b.size : 0; }).catch(function () { return 0; });
          }));
        }).then(function (sizes) {
          return { title: h ? h.textContent : url, bytes: sizes.reduce(function (a, b) { return a + b; }, html.length), more: more };
        });
      });
    });
  }

  // "saved" lists every page kept here. "by" is the collection that asked for
  // it, or empty for pages someone saved by hand, which are never cleared out.
  function savedList() {
    var l = load("saved", {});
    Object.keys(l).forEach(function (u) { if (typeof l[u] === "string") l[u] = { title: l[u] }; }); // from version 0.1
    return l;
  }
  function drop(cache, url) {
    var i = savedList(), more = (i[url] || {}).more || []; delete i[url]; keep("saved", i);
    var used = {}, menu = load("menu", {}); Object.keys(i).forEach(function (u) { (i[u].more || []).forEach(function (m) { used[m] = 1; }); });
    Object.keys(menu).forEach(function (u) { menu[u].forEach(function (m) { used[m] = 1; }); });
    return Promise.all([menu[url] ? null : cache["delete"](url)].concat(more.filter(function (m) { return !used[m]; }).map(function (m) { return cache["delete"](m); })));
  }

  // What to keep, by the rules set on the Offline page.
  function wanted(packs, rules) {
    var now = Date.now() / 1000, out = {};
    packs.forEach(function (p) {
      var days = rules.packs[p.id];
      if (days === undefined) return;
      (p.pages || p.urls.map(function (u) { return { url: u }; })).forEach(function (x) {
        var safe = (x.keep && rules.official) || (x.category && rules.categories.indexOf(x.category) >= 0) || !x.time;
        if (!days || safe || now - x.time < days * 86400) out[x.url] = { version: x.version, time: x.time || 0, safe: !!safe, by: p.id };
      });
    });
    return out;
  }
  function rulesNow() {
    var r = load("rules", null);
    if (!r) { r = { packs: {}, categories: [], official: true, limit: 0 }; load("packs", []).forEach(function (p) { r.packs[p] = 0; }); }
    return r;
  }
  var syncing = null;
  function sync(report) {
    if (syncing) return syncing;
    var rules = rulesNow();
    syncing = worker.then(function () { return Promise.all([caches.open("saved"), fetch("/api/v1/packs", { cache: "no-store" }).then(function (r) { if (!r.ok) throw 0; return r.json(); })]); }).then(function (x) {
      var cache = x[0], want = wanted(x[1].packs, rules), had = savedList(), fresh = load("layout", "") !== x[1].layout;
      var gone = Object.keys(had).filter(function (u) { return had[u].by && !want[u]; });
      var todo = Object.keys(want).filter(function (u) { return fresh || !had[u] || !want[u].version || want[u].version !== had[u].version; });
      // Newest first, so a visit cut short still brings what matters.
      todo.sort(function (a, b) { return (want[b].safe - want[a].safe) || want[b].time - want[a].time; });
      var total = todo.length, done = 0, failed = 0;
      // Pages without a version are fetched to be safe, but are not news.
      var news = todo.filter(function (u) { return fresh || !had[u] || want[u].version; }).length;
      function next() {
        var u = todo.shift();
        if (!u) return Promise.resolve();
        return savePage(cache, u).then(function (s) {
          var l = savedList(), w = want[u];
          var media = (had[u] || {}).media || [];
          if (had[u] && !had[u].by) w.by = "";
          l[u] = { title: s.title, bytes: s.bytes + (media.length ? had[u].mediaBytes || 0 : 0), more: s.more.concat(media), media: media, mediaBytes: (had[u] || {}).mediaBytes, version: w.version, time: w.time, safe: w.safe, by: w.by }; keep("saved", l);
        }).catch(function () { failed++; }).then(function () { done++; report("Saved " + done + " of " + total); return next(); });
      }
      return gone.reduce(function (p, u) { return p.then(function () { return drop(cache, u); }); }, Promise.resolve()).then(function () {
        return Promise.all([next(), next(), next(), next()]);
      }).then(function () {
        // Over the limit, the oldest pages go first. Exceptions stay.
        var l = savedList(), sum = 0, cut = 0, urls = Object.keys(l);
        urls.forEach(function (u) { sum += l[u].bytes || 0; });
        if (!rules.limit || sum <= rules.limit * 1e6) return 0;
        urls = urls.filter(function (u) { return l[u].by && !l[u].safe; }).sort(function (a, b) { return l[a].time - l[b].time; });
        return urls.reduce(function (p, u) {
          return p.then(function () { if (sum <= rules.limit * 1e6) return; sum -= l[u].bytes || 0; cut++; return drop(cache, u); });
        }, Promise.resolve()).then(function () { return cut; });
      }).then(function (cut) {
        // These keep the app usable out of range, whatever the rules say.
        basics(cache);
        if (!failed) keep("layout", x[1].layout);
        keep("synced", Date.now());
        report(failed ? total - failed + " pages saved, " + failed + " could not be saved. Try again in better range."
          : "Up to date. " + (news ? news + (news === 1 ? " page was" : " pages were") + " new or changed" : "Nothing had changed") + (gone.length + cut ? ", " + (gone.length + cut) + " cleared out" : "") + ".");
      });
    });
    var end = function () { syncing = null; };
    syncing.then(end, end);
    return syncing;
  }
  // basics keeps every page of the menu, so that out of range the way to a
  // saved page is the same as ever. "menu" lists them, with their pictures.
  function basics(cache) {
    var l = ["/", "/new", "/offline"];
    if (Date.now() - load("menued", 0) > 10 * 60 * 1000) {
      keep("menued", Date.now()); l.push("/library", "/carry");
      each(".top nav a,footer nav a", function (a) { var u = a.pathname + a.search; if (a.origin === location.origin && !/^\/(operator|account|kit)/.test(u) && l.indexOf(u) < 0) l.push(u); });
    }
    return l.reduce(function (p, u) {
      return p.then(function () { return savePage(cache, u); }).then(function (s) {
        var menu = load("menu", {}), old = menu[u] || [], used = {}, idx = savedList(); menu[u] = s.more; keep("menu", menu);
        [menu, idx].forEach(function (o) { Object.keys(o).forEach(function (k) { (o === menu ? o[k] : o[k].more || []).forEach(function (m) { used[m] = 1; }); }); });
        return Promise.all(old.filter(function (m) { return !used[m]; }).map(function (m) { return cache["delete"](m); }));
      }).catch(function () {});
    }, Promise.resolve());
  }
  function autoSync() {
    // What's new is kept even if nothing else was chosen.
    if (can && !Object.keys(rulesNow().packs).length && Date.now() - load("basics", 0) > 2 * 60 * 1000) {
      keep("basics", Date.now()); worker.then(function () { return caches.open("saved"); }).then(basics).catch(function () {});
    }
    if (can && Object.keys(rulesNow().packs).length && Date.now() - load("synced", 0) > 2 * 60 * 1000) sync(function () {}).catch(function () {});
  }

  // Parcels brought back from other outposts are handed in without asking.
  function handIn(key) {
    if (!can) return;
    var held = load("carrying", []).filter(function (p) { return p.key && p.key !== key; });
    held.reduce(function (done, p) {
      return done.then(function () { return caches.match("/carry/held/" + p.id); }).then(function (r) { return r ? r.blob() : null; }).then(function (b) {
        if (b) return fetch("/api/v1/parcels?runner=" + encodeURIComponent(load("field.author", "")), { method: "POST", body: b }).then(function (r) { return r.status === 429 || r.status >= 500 ? null : r.json(); });
        return {};
      }).then(function (a) {
        if (!a) return;
        keep("carrying", load("carrying", []).filter(function (x) { return x.id !== p.id; }));
        note(a.error ? "The parcel from " + p.name + " was refused: " + a.error + "." : "Handed in your parcel from " + p.name + ". " + (a.held ? "It is waiting for the operator." : (a.added || 0) + " new, " + (a.updated || 0) + " updated."));
        return caches.open("carry").then(function (c) { return c["delete"]("/carry/held/" + p.id); });
      });
    }, Promise.resolve()).catch(function () {});
  }

  function amount(n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; }
  var btn = $("[data-save]"), at = location.pathname + location.search;
  // Copies of pages that cannot work offline were kept by earlier versions.
  if ($("[data-no-save]") && savedList()[at]) caches.open("saved").then(function (c) { return drop(c, at); }).catch(function () {});
  if (btn) {
    var media = mediaOf(doc), total = 0, say = function (t) { status("[data-save-status]", t); };
    var kept = function () { var s = savedList()[at]; return s && !s.by && media.every(function (u) { return (s.media || []).indexOf(u) >= 0; }) ? s : null; };
    var face = function () {
      var s = kept(); btn.hidden = false;
      if (s) btn.setAttribute("data-kept", ""); else btn.removeAttribute("data-kept");
      btn.textContent = s ? "Remove from this device" : media.length ? "Save with video or sound" + (total ? ", " + amount(total) : "") : "Save for offline";
    };
    var refresh = function (c, more, bytes) {
      return savePage(c, at).then(function (s) {
        var l = savedList(); l[at] = { title: s.title, bytes: s.bytes + bytes, more: s.more.concat(more), media: more, mediaBytes: bytes, by: "" };
        if (!keep("saved", l)) throw 0;
      });
    };
    face();
    if (kept()) {
      // Browsers may clear their storage, so look before saying it is here.
      Promise.all([at].concat(media).map(function (u) { return caches.match(u, { ignoreVary: true }); })).then(function (x) {
        if (!x.every(Boolean)) { var l = savedList(); delete l[at]; keep("saved", l); face(); return; }
        say("Saved on this device.");
        // In range, bring the copy up to date.
        var s = kept(); worker.then(function () { return caches.open("saved"); }).then(function (c) { if (kept()) return refresh(c, s.media || [], s.mediaBytes || 0); }).catch(function () {});
      });
    } else if (media.length) Promise.all(media.map(sizeOf)).then(function (n) { total = n.reduce(function (a, b) { return a + b; }, 0); face(); }).catch(function () {});
    btn.onclick = function () {
      btn.disabled = true;
      var work;
      if (kept()) work = caches.open("saved").then(function (c) { return drop(c, at); }).then(function () { say("Removed."); });
      else {
        say("Saving…");
        work = worker.then(function () {
          // Ask the browser not to clear this out when space runs low.
          if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(function () {});
          return navigator.storage && navigator.storage.estimate ? navigator.storage.estimate() : null;
        }, function () { throw new Error("worker"); }).then(function (e) {
          if (e && total && e.quota - e.usage < total * 1.1) throw new Error("space");
          return caches.open("saved");
        }).then(function (c) {
          return saveMedia(c, media, function (n) { say("Saving… " + (total ? Math.min(99, Math.floor(100 * n / total)) + "%" : amount(n))); }).then(function (n) { return refresh(c, media, n); });
        }).then(function () { say(/^\/(read|library|community)\//.test(at) ? "Saved on this device. Out of range, you will find it in the Library and under Offline." : "Saved on this device. Out of range, you will find it under Offline."); }, function (e) {
          // Do not leave half of it behind.
          caches.open("saved").then(function (c) {
            var used = {}, l = savedList(); Object.keys(l).forEach(function (u) { (l[u].more || []).forEach(function (m) { used[m] = 1; }); });
            media.forEach(function (u) { if (!used[u]) c["delete"](u); });
          }).catch(function () {});
          say(e && e.message === "worker" ? "Not saved. This browser has not accepted the outpost's certificate. The Offline page explains how."
            : e && (e.message === "space" || e.name === "QuotaExceededError") ? "Not saved. There is not enough room on this device."
            : "Not saved. The outpost may be out of range. Try again closer to it.");
        });
      }
      work.catch(function () { say("That did not work. Try again."); }).then(function () { btn.disabled = false; face(); });
    };
  }
  // With an unaccepted certificate nothing can be kept, so show how to accept it.
  worker.catch(function () { if (!navigator.serviceWorker.controller) each("[data-insecure]", function (e) { e.hidden = false; }); });

  if ($("[data-app]")) {
    each("[data-app]", function (e) { e.hidden = false; });
    var el = function (tag, text, props) { var e = doc.createElement(tag); if (text) e.textContent = text; for (var k in props || {}) e[k] = props[k]; return e; };
    var size = function (n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; };
    // The saved copy of the library knows the names of archives and shelves.
    var shelf = caches.match("/library").then(function (r) { return r ? r.text() : ""; }).then(function (t) {
      var names = {}, d = new DOMParser().parseFromString(t, "text/html");
      Array.prototype.forEach.call(d.querySelectorAll("main section"), function (s) {
        var h = s.querySelector("h2");
        Array.prototype.forEach.call(s.querySelectorAll(".item>a[href]"), function (a) { var u = a.getAttribute("href"); names[u] = /^\/read\//.test(u) ? a.textContent : h ? h.textContent : ""; });
      });
      each(".top nav a", function (a) { var u = a.getAttribute("href"); if (!names[u]) names[u] = a.textContent; });
      return names;
    }).catch(function () { return {}; });
    var groupOf = function (u, names) {
      var p = u.split("/"), top = "/" + p[1] + "/" + p[2];
      if (p[1] === "read") return { id: p[2], name: names[top + "/"] || decodeURIComponent(p[2]).replace(/_/g, " "), rank: 1 };
      if (p[1] === "library") return { id: "library-" + p[2], name: names[u] || "Library", rank: 2 };
      if (p[1] === "community") return { id: "community", name: "Community pages", rank: 3 };
      if (p[1].split("?")[0] === "board") return { id: "board", name: "Board", rank: 4 };
      if (p[1] === "maps") return { id: "maps", name: "Places on the map", rank: 5 };
      if (p[1] === "x") return { id: "x-" + p[2], name: names[top] || names[top + "/"] || p[2], rank: 6 };
      return { id: "other", name: "Other pages", rank: 7 };
    };
    var editing = false, row = function (u, e, group, snippet) {
      var li = el("li", "", { className: "item" }), a = el("a", "", { href: u }), info = [];
      a.appendChild(el("strong", e.title)); li.appendChild(a);
      if (snippet) li.appendChild(el("p", snippet));
      if (group) info.push(group);
      if ((e.media || []).length) info.push("with video or sound");
      if (editing) info.push(size(e.bytes || 0), e.by ? "synced" : "saved by you");
      if (info.length) li.appendChild(el("p", info.join(", "), { className: "meta" }));
      if (editing) {
        var b = el("button", "Delete", { type: "button" });
        b.setAttribute("aria-label", "Delete " + e.title);
        b.onclick = function () { caches.open("saved").then(function (c) { return drop(c, u); }).then(list); };
        li.appendChild(b);
      }
      return li;
    };
    var list = function () {
      return shelf.then(function (names) {
        var out = $("[data-saved]"), idx = savedList(), urls = Object.keys(idx), sum = 0, when = load("synced", 0), groups = {}, mine = [], opened = {};
        each("[data-saved] details[open]", function (d) { opened[d.id] = 1; });
        out.textContent = "";
        urls.forEach(function (u) {
          var g = groupOf(u, names); sum += idx[u].bytes || 0;
          (groups[g.id] = groups[g.id] || { name: g.name, rank: g.rank, urls: [] }).urls.push(u);
          if (!idx[u].by) mine.push(u);
        });
        function put(id, name, l) {
          var d = el("details", "", { id: "in-" + id, className: "saved-group", open: !!opened["in-" + id] || urls.length <= 30 || id === "you" }), s = el("summary", name + " "), ul = el("ul", "", { className: "list" });
          s.appendChild(el("span", String(l.length), { className: "hint" })); d.appendChild(s);
          l.sort(function (a, b) { return idx[a].title.localeCompare(idx[b].title); }).forEach(function (u) { ul.appendChild(row(u, idx[u], id === "you" ? groupOf(u, names).name : "")); });
          d.appendChild(ul); out.appendChild(d);
        }
        // What was picked by hand is easily lost among what was synced.
        if (mine.length && mine.length < urls.length) put("you", "Saved by you", mine);
        Object.keys(groups).sort(function (a, b) { return groups[a].rank - groups[b].rank || groups[a].name.localeCompare(groups[b].name); }).forEach(function (g) { put(g, groups[g].name, groups[g].urls); });
        status("[data-saved-total]", urls.length ? urls.length + (urls.length === 1 ? " page, " : " pages, ") + size(sum) + (when ? ". Last synced " + new Date(when).toLocaleString() + "." : ".") : "Nothing saved yet. Press “Save for offline” at the bottom of a page, or choose collections to keep below.");
        $("[data-find]").hidden = $("[data-edit]").hidden = !urls.length;
      });
    };
    // find looks through titles first, then the text of each saved page.
    var turn = 0, find = function (q) {
      var words = q.toLowerCase().split(/\s+/).filter(Boolean), hits = $("[data-found]"), mineTurn = ++turn, idx = savedList(), n = 0;
      hits.textContent = ""; $("[data-saved]").hidden = !!words.length; $("[data-found-box]").hidden = !words.length;
      if (!words.length) return;
      function all(t) { t = t.toLowerCase(); return words.every(function (w) { return t.indexOf(w) >= 0; }); }
      shelf.then(function (names) {
        if (mineTurn !== turn) return;
        var urls = Object.keys(idx), rest = [];
        function add(u, snippet) { n++; hits.appendChild(row(u, idx[u], groupOf(u, names).name, snippet)); }
        function told(done) { status("[data-found-status]", (n ? n + (n === 1 ? " page" : " pages") + " found" : done ? "Nothing on this device matches" : "Looking") + (done ? "." : "…")); }
        urls.forEach(function (u) { if (all(idx[u].title)) add(u); else rest.push(u); });
        told(false);
        function next() {
          var u = rest.shift();
          if (!u || mineTurn !== turn) return Promise.resolve();
          return caches.match(u, { ignoreVary: true }).then(function (r) { return r ? r.text() : ""; }).then(function (h) {
            if (mineTurn !== turn || !all(h)) return;
            var m = new DOMParser().parseFromString(h.replace(/</g, " <"), "text/html"), body = m.querySelector(".prose") || m.querySelector("main"); if (!body) return;
            Array.prototype.forEach.call(body.querySelectorAll("form,select,button,script,style"), function (e) { e.parentNode.removeChild(e); });
            var t = body.textContent.replace(/\s+/g, " "), at = t.toLowerCase().indexOf(words[0]);
            if (all(t)) { add(u, (at > 60 ? "…" : "") + t.slice(Math.max(0, at - 60), at + 110).trim() + "…"); told(false); }
          }).catch(function () {}).then(next);
        }
        return Promise.all([next(), next(), next()]).then(function () { if (mineTurn === turn) told(true); });
      });
    };
    var seek = $("[data-find]"), wait = 0;
    seek.addEventListener("submit", function (e) { e.preventDefault(); find(seek.elements.q.value); });
    seek.addEventListener("input", function () { clearTimeout(wait); wait = setTimeout(function () { find(seek.elements.q.value); }, 250); });
    $("[data-edit]").onclick = function () { editing = !editing; this.textContent = editing ? "Done" : "Delete some"; list().then(function () { find(seek.elements.q.value); }); };
    // This page also stands in for pages that are not here: open what is
    // closest to what was asked for.
    var aim = function () {
      var m = /^\/(?:read|browse)\/([^\/]+)/.exec(location.pathname) || /^#in=(.+)$/.exec(location.hash), d = m && doc.getElementById("in-" + m[1]);
      if (d) { d.open = true; d.scrollIntoView(); }
    };
    window.addEventListener("hashchange", aim);
    var asked = location.pathname === "/search" && /[?&]q=([^&]*)/.exec(location.search);
    if (asked) { seek.elements.q.value = decodeURIComponent(asked[1].replace(/\+/g, " ")); find(seek.elements.q.value); }
    list().then(aim);
    var rules = rulesNow(), box = $("[data-rules]");
    var store = function () {
      rules.packs = {}; rules.categories = [];
      each("[data-packs] [type=checkbox]", function (i) { if (i.checked) rules.packs[i.value] = Number(i.parentNode.parentNode.querySelector("select").value); });
      each("[data-rules] [name=category]", function (i) { if (i.checked) rules.categories.push(i.value); });
      rules.official = box.querySelector("[name=official]").checked;
      rules.limit = Math.max(0, Number(box.querySelector("[name=limit]").value) || 0);
      keep("rules", rules);
    };
    each("[data-rules] [name=category]", function (i) { i.checked = rules.categories.indexOf(i.value) >= 0; });
    box.querySelector("[name=official]").checked = rules.official;
    if (rules.limit) box.querySelector("[name=limit]").value = rules.limit;
    fetch("/api/v1/packs").then(function (r) { return r.json(); }).then(function (d) {
      d.packs.forEach(function (p) {
        var row = el("div", "", { className: "packrow" }), l = el("label", "", { className: "radio" }), age = el("select");
        l.appendChild(el("input", "", { type: "checkbox", value: p.id, checked: rules.packs[p.id] !== undefined }));
        l.appendChild(el("span", p.title + " (" + p.urls.length + (p.urls.length === 1 ? " page, " : " pages, ") + size(p.bytes) + " plus pictures)"));
        age.setAttribute("aria-label", "How long to keep " + p.title);
        [[0, "Keep all of it"], [7, "Keep 1 week"], [30, "Keep 1 month"], [90, "Keep 3 months"], [365, "Keep 1 year"]].forEach(function (o) { age.appendChild(el("option", o[1], { value: o[0], selected: rules.packs[p.id] === o[0] })); });
        age.hidden = !p.pages.some(function (x) { return x.time; });
        row.appendChild(l); row.appendChild(age); $("[data-packs]").appendChild(row);
      });
      box.addEventListener("change", store);
    }).catch(function () { $("[data-packs]").textContent = "This cannot be changed or synced out of range."; $("[data-sync]").disabled = true; });
    $("[data-sync]").onclick = function () {
      store();
      if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
      sync(function (t) { status("[data-sync-status]", t); }).then(list)
        .catch(function () { status("[data-sync-status]", "Could not sync. The outpost may be out of range, or this browser may not allow it. The downloads still work."); });
    };
  }
})();

/* The top bar keeps to one row. Links that do not fit go under "More". */
(function () {
  "use strict";
  var nav = document.querySelector(".top nav");
  if (!nav || !document.querySelector(".menu-button") || !window.matchMedia) return;
  var links = Array.prototype.slice.call(nav.querySelectorAll("a")), wide = window.matchMedia("(min-width:60.01rem)");
  var more = document.createElement("div"), button = document.createElement("button"), list = document.createElement("div"), last = -1;
  more.className = "more"; button.type = "button"; button.textContent = "More"; list.id = "more-links";
  button.setAttribute("aria-controls", list.id);
  more.appendChild(button); more.appendChild(list);
  function open(on) { list.hidden = !on; button.setAttribute("aria-expanded", on ? "true" : "false"); }
  function size(e) { return e.getBoundingClientRect().width; }
  function fit() {
    if (nav.contains(document.activeElement) && list.contains(document.activeElement)) button.focus();
    links.forEach(function (a) { nav.appendChild(a); });
    nav.appendChild(more); open(false); more.hidden = !wide.matches;
    if (wide.matches) {
      var gap = parseFloat(getComputedStyle(nav).columnGap) || 0, room = size(nav) + 0.5, keep = links.length;
      var widths = links.map(size), used = widths.reduce(function (n, w) { return n + w + gap; }, -gap);
      if (used <= room) more.hidden = true;
      else {
        used += gap + size(more);
        while (keep > 0 && used > room) used -= widths[--keep] + gap;
        links.slice(keep).forEach(function (a) { list.appendChild(a); });
        more.className = list.querySelector(".on") ? "more on" : "more";
      }
    }
    nav.classList.add("fitted"); last = size(nav);
  }
  button.addEventListener("click", function () { open(list.hidden); });
  document.addEventListener("click", function (e) { if (!more.contains(e.target)) open(false); });
  more.addEventListener("focusout", function (e) { if (e.relatedTarget && !more.contains(e.relatedTarget)) open(false); });
  more.addEventListener("keydown", function (e) { if (e.key === "Escape" && !list.hidden) { open(false); button.focus(); } });
  fit();
  function again() { if (Math.abs(size(nav) - last) > 0.5) fit(); }
  if (window.ResizeObserver) new ResizeObserver(again).observe(nav);
  else window.addEventListener("resize", again);
  if (document.fonts && document.fonts.ready) document.fonts.ready.then(fit);
})();
