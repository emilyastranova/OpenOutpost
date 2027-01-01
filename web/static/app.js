/* Everything on the site works without this file. It adds saving pages for
   offline use, sending posts later when out of range, and page turning on
   e-ink screens. Written in old-style JavaScript for old devices. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  function each(s, f) { Array.prototype.forEach.call(doc.querySelectorAll(s), f); }

  // --- Which outpost is this? -------------------------------------------
  // Two outposts can have the same address, and a browser takes them for one
  // site. So everything kept here is filed under the outpost it belongs to.
  // Only what is about the person or the device is shared.
  var me = doc.body.getAttribute("data-outpost") || "", hide = doc.body.getAttribute("data-hide") || "";
  var SHARED = /^(mapstyle|runner|field\.author|outposts|here|moved|first)$/;
  function named(k, id) { return SHARED.test(k) || !me ? k : (id || me) + ":" + k; }
  function load(k, d, id) { try { var v = JSON.parse(localStorage.getItem(named(k, id))); return v === null ? d : v; } catch (e) { return d; } }
  // An earlier version carried parcels in the app. The worker drops their files.
  ["carrying", "lastoutpost"].forEach(function (k) { try { localStorage.removeItem(k); } catch (e) {} });
  function keep(k, v) { try { localStorage.setItem(named(k), JSON.stringify(v)); return true; } catch (e) { return false; } }
  // Versions before this one did not file anything. What they left belongs to
  // the first outpost seen since.
  if (me && load("first", null) === null) {
    var old = ["news", "read", "newsAt", "notify", "reminders", "answers", "later", "outbox", "codes", "saved", "rules", "packs", "menu", "menued", "basics", "synced", "layout", "maps", "mapview", "mapprint"], had = false;
    try {
      old.forEach(function (k) { var v = localStorage.getItem(k); if (v === null) return; had = true; localStorage.setItem(named(k), v); localStorage.removeItem(k); });
    } catch (e) {}
    keep("first", had ? me : "-");
    if (had) { // copies made by that version still run its scripts, so make them anew
      var l0 = load("saved", {});
      keep("stale", Object.keys(l0).filter(function (u) { return typeof l0[u] === "string" || !l0[u].by; }));
      ["menued", "basics", "synced", "layout"].forEach(function (k) { localStorage.removeItem(named(k)); });
    }
  }
  // Such a copy may still have been written on. That is for its own outpost.
  if (me && load("first", "-") !== "-") ["outbox", "later"].forEach(function (k) {
    try {
      var left = JSON.parse(localStorage.getItem(k)), id = load("first");
      if (!left || !left.length) return;
      localStorage.setItem(named(k, id), JSON.stringify(load(k, [], id).concat(left))); localStorage.removeItem(k);
    } catch (e) {}
  });
  function shelfOf(kind, id) { return !me || load("first", "-") === (id || me) ? kind : kind + "-" + (id || me); }
  function ours(r) { var at = r.headers.get("X-Outpost"); if (me && at && at !== me) { var e = new Error("this is another outpost"); e.other = true; throw e; } appIs(r.headers.get("X-App")); return r; }
  window.outpost = {
    id: me, load: load, keep: keep,
    cache: function (kind) { return caches.open(shelfOf(kind)); },
    match: function (u, o) { return caches.open(shelfOf("saved")).then(function (c) { return c.match(u, o); }); },
    // ask is fetch, but only ever talks to the outpost this page is from.
    ask: function (u, o) {
      o = o || {}; o.headers = o.headers || {};
      if (me) o.headers["X-Outpost"] = me;
      if (o.credentials === "omit") { o.headers["X-Lang"] = doc.documentElement.lang; if (hide) o.headers["X-Hide"] = hide; }
      return fetch(u, o).then(ours);
    }
  };
  var ask = window.outpost.ask, store = window.outpost;

  // Saved pages may have been stored with the other stylesheet.
  var eink = /(^|; )view=eink/.test(doc.cookie), css = $("link[data-v]");
  if (css && /(^|; )view=/.test(doc.cookie) && eink !== /eink\.css/.test(css.href)) {
    css.href = "/static/" + (eink ? "eink" : "style") + ".css?v=" + css.getAttribute("data-v");
  }
  // --- Is the app up to date? ---------------------------------------------
  // Each answer says which version the outpost has. A page that stays open, as
  // an installed app does, would otherwise go on with the old one for days.
  function appIs(v) {
    var l = $("link[data-v]"), bar = $("[data-update]"), line = $("[data-app-version]"), old = l && v && v !== l.getAttribute("data-v");
    if (!l || !v) return;
    keep("appAt", Date.now()); if (line) version(old);
    if (!bar || bar.hidden !== !!old) return;
    bar.hidden = !old; bar.textContent = "";
    if (!old) return;
    var b = doc.createElement("button"); b.type = "button"; b.textContent = "Refresh"; b.onclick = function () { b.disabled = true; b.textContent = "Refreshing\u2026"; refreshApp(); };
    bar.textContent = "This app is out of date. " + doc.body.getAttribute("data-name") + " has a newer version."; bar.appendChild(b);
  }
  function version(old) {
    var line = $("[data-app-version]"), at = load("appAt", 0);
    line.textContent = old ? "The app on this device is out of date." : (at ? "The app is up to date, as of " + new Date(at).toLocaleString(LOC, { dateStyle: "medium", timeStyle: "short" }) : "The app has not checked for a new version yet") + ". It checks by itself in range.";
  }
  function refreshApp() {
    var again = function () { location.reload(); };
    if (!("serviceWorker" in navigator)) { again(); return; }
    // The new worker brings all new files, also for out of range.
    var ready = navigator.serviceWorker.getRegistration().then(function (g) {
      return g && g.update().then(function () {
        var w = g.installing || g.waiting;
        return w && new Promise(function (ok) { w.addEventListener("statechange", function () { if (w.state === "activated" || w.state === "redundant") ok(); }); });
      });
    });
    Promise.race([ready, new Promise(function (ok) { setTimeout(ok, 10000); })]).then(again, again);
  }
  if ($("[data-app-version]")) version();
  // Light or dark, without reloading the page. This also works out of range.
  var root = doc.documentElement, picked = /(?:^|; )theme=(light|dark)/.exec(doc.cookie);
  if (picked) root.setAttribute("data-theme", picked[1]);
  each("[data-theme-form]", function (themer) {
    themer.onclick = function (ev) {
      var b = ev.target;
      while (b && b !== themer && b.nodeName.toLowerCase() !== "button") b = b.parentNode;
      if (!b || b === themer) return;
      ev.preventDefault();
      root.setAttribute("data-theme", b.value);
      doc.cookie = "theme=" + b.value + "; path=/; max-age=157680000; samesite=lax";
      var other = themer.querySelector(b.value === "dark" ? ".to-light" : ".to-dark");
      if (other) other.focus();
    };
  });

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
    return ask("/api/v1/posts", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(p) });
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
      return ask("/api/v1/images" + (full ? "?quality=full" : ""), { method: "POST", body: blobs[n] }).then(function (r) {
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
    // Where the browser lets a script put files together, they can come one by
    // one, and be pasted, dropped and taken out again.
    var many = false; try { many = !!new DataTransfer().items.add; } catch (e) {}
    if (many && !eink) (function () {
      var strip = doc.createElement("div"), said = doc.createElement("p"), have = [];
      strip.className = "thumbs"; said.className = "hint"; said.setAttribute("role", "status"); box.insertBefore(strip, more); box.insertBefore(said, more);
      function set(l) {
        var d = new DataTransfer(); l.slice(0, 6).forEach(function (f) { d.items.add(f); });
        pick.files = d.files; have = l.slice(0, 6); said.textContent = l.length > 6 ? "Only the first 6 pictures were added." : ""; show(); change();
      }
      function show() {
        strip.textContent = "";
        have.forEach(function (f, i) {
          var s = doc.createElement("span"), im = doc.createElement("img"), b = doc.createElement("button"), u = URL.createObjectURL(f);
          im.onload = function () { URL.revokeObjectURL(u); }; im.src = u; im.alt = f.name; b.type = "button"; b.className = "quiet"; b.textContent = "\u00d7"; b.title = "Take out"; b.setAttribute("aria-label", "Take out " + f.name);
          b.onclick = function () { set(have.filter(function (x, n) { return n !== i; })); };
          s.appendChild(im); s.appendChild(b); strip.appendChild(s);
        });
      }
      box.add = function (l) { set(have.concat(l)); };
      pick.addEventListener("change", function () { var l = Array.prototype.slice.call(pick.files); if (l.length) set(have.concat(l)); else { have = []; show(); } });
      if (pick.form) pick.form.addEventListener("reset", function () { have = []; said.textContent = ""; show(); more.hidden = true; });
    })();
    pick.addEventListener("change", change); change();
  });

  // What cannot be sent now is kept with what someone carries, in carry.js, so
  // that it can also be read, changed and handed to someone else.
  var loading = null;
  function ready() {
    if (window.Carry) return Promise.resolve(window.Carry);
    if (!window.indexedDB || !window.crypto || !crypto.getRandomValues || !window.TextEncoder) return Promise.reject(new Error("this browser cannot keep it"));
    return loading || (loading = script("carry.js").then(function () { if (!window.Carry) throw 0; return window.Carry; }));
  }
  if ($("form[data-outbox]")) ready().catch(function () { loading = null; });
  function count(C) { return C.notes().then(function (l) { keep("waiting", l.filter(function (n) { return n.mine && !n.draft && n.at === me; }).length); return l; }); }
  function noteFrom(p, pics, C) {
    var n = C.mark(p); n.mine = true; n.at = me; n.changed = Math.floor(Date.now() / 1000);
    return C.putNote(n, pics).then(function () { return count(C); }).then(function () { return n; });
  }
  // Earlier versions, and browsers in private windows, have a simple list.
  function adopt(C) {
    var box = load("outbox", []);
    if (!box.length) return Promise.resolve();
    var p = box[0], pics = (p.pictures || []).map(function (s) { return { blob: fromDataURL(s), caption: p.caption || "" }; });
    return all(pics, function (x) { return new Response(x.blob).arrayBuffer().then(function (b) { return { b: b, caption: x.caption }; }); }).then(function (l) {
      p.pictures = []; p.use = p.code; delete p.code; delete p.caption;
      return noteFrom(p, l, C);
    }).then(function () { var rest = load("outbox", []); rest.shift(); keep("outbox", rest); return adopt(C); });
  }
  var sending = null, WAIT = 6 * 3600000;
  function called(n) { return n.title || (n.body || "").slice(0, 40) || n.kind; }
  // flush sends what waits, one after another. Everything has an ID already, so
  // sending something twice does no harm.
  function flush(now) {
    if (sending) return sending;
    var sent = 0, first = null, bad = [], own = [];
    function one(n, C) {
      var q = { ref: n.ref, proof: n.proof, written: n.written };
      ["kind", "title", "body", "author", "category", "parent", "replaces", "adding", "lat", "lon", "line", "days"].forEach(function (k) { q[k] = n[k] || ""; });
      if (n.mine) q.code = n.use || load("made", {})[n.parent] || ""; else q.brought = true;
      return all(n.pictures || [], function (p) { return C.picture("pictures/" + p.id + ".jpg").then(function (b) { if (!b) throw new Refused("a picture of it is no longer on this device"); return new Blob([b]); }); }).then(function (l) {
        return upload(l, false, "").then(function (ids) { ids.forEach(function (x, i) { x.caption = n.pictures[i].caption; }); q.images = (n.images || []).concat(ids); return send(q); });
      }).then(function (r) {
        if (r.status === 429 || r.status >= 500) { setTimeout(function () { flush().catch(function () {}); }, 30000); return true; }
        return r.json().then(function (a) {
          if (!r.ok) throw new Refused(a.error);
          sent++; first = first || a; if (n.mine) wrote(a.url, a.id);
          if (n.mine && a.differs) bad.push("“" + called(n) + "”: someone brought an earlier copy of it first, so your later changes are not in it");
          if (n.mine && a.owned) own.push({ id: a.id, title: a.title, url: a.url, code: n.mycode });
          else if (n.mine && a.code) own.push({ id: a.id, title: a.title, url: a.url, code: a.code });
          return C.dropNotes([n.ref]);
        }).then(function () { return false; });
      }).catch(function (e) {
        if (!(e instanceof Refused)) throw e;
        if (n.error !== e.message) bad.push("“" + called(n) + "” was refused: " + e.message);
        n.error = e.message; n.tried = Date.now();
        return C.putNote(n).then(function () { return false; });
      });
    }
    sending = ready().then(function (C) {
      return adopt(C).then(C.notes).then(function (l) {
        l = l.filter(function (n) { return !n.draft && (!n.mine || n.at === me) && (now || !n.error || Date.now() - n.tried > WAIT); });
        return l.reduce(function (p, n) { return p.then(function (stop) { return stop || one(n, C); }); }, Promise.resolve(false));
      }).then(function () { return count(C); });
    });
    function done() {
      sending = null;
      if (own.length) {
        var c = load("codes", []), made = load("made", {}); own.forEach(function (x) { c.push(x); made[x.id] = x.code; }); keep("codes", c); keep("made", made); codes();
      }
      if (!sent && !bad.length) return;
      note((sent ? (sent === 1 ? "What was waiting on this device was sent. " : sent + " things that were waiting on this device were sent. ") : "") + (bad.length ? bad.join(". ") + ". " : ""));
      var a = doc.createElement("a"); a.href = sent === 1 && first && !bad.length ? first.url : bad.length ? "/write" : "/new"; a.textContent = sent === 1 && !bad.length ? "Open it" : bad.length ? "See what waits" : "See what's new"; $("[data-saved-copy]").appendChild(a);
      if (store.onsent) store.onsent();
    }
    sending.then(done, done);
    return sending;
  }
  store.flush = flush;
  // wrote remembers what this device sent, until What's new has seen it, so
  // that people are not told about their own posts.
  function wrote(url, id) { keep("wrote", load("wrote", []).slice(-99).concat([{ url: url, id: id || "", at: Date.now() }])); }
  store.wrote = wrote;
  // Something written here may have come home in a parcel, by way of others.
  function arrived() {
    var l = [], mine = [];
    try { l = JSON.parse(localStorage.getItem("arrived")) || []; localStorage.removeItem("arrived"); } catch (e) {}
    if (!l.length) return;
    note(l.map(function (x) { return "“" + (x.title || "Your " + x.kind) + "” has reached " + x.outpost + "."; }).join(" "));
    l.forEach(function (x) { wrote("", x.id); if (x.code && x.kind !== "reply") mine.push({ title: x.title, url: (x.kind === "post" ? "/board/" : x.kind === "place" ? "/maps/place/" : "/community/") + x.id, code: x.code }); });
    if (mine.length) { keep("codes", load("codes", []).concat(mine)); codes(); }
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
  codes(); arrived(); store.arrived = arrived;
  function note(t) { var n = $("[data-saved-copy]"); n.hidden = false; n.textContent = t; }

  // soon gives up on an outpost at the edge of range. Whatever was sent has an
  // ID, so sending it again later is safe.
  function soonOr(p, s) {
    return Promise.race([p, new Promise(function (ok, bad) { setTimeout(function () { bad(new Error("late")); }, s * 1000); })]);
  }
  each("form[data-outbox]", function (f) {
    // What is typed stays if the page is closed before it is sent.
    var spot = "draft:" + f.getAttribute("data-outbox") + ":" + location.pathname + location.search, TYPED = ["title", "body", "lat", "lon", "line"], was = load(spot, null);
    function typed() { var o = {}, any = false; TYPED.forEach(function (n) { var e = f.elements[n]; if (e && e.value !== e.defaultValue) { o[n] = e.value; any = any || !!e.value.trim(); } }); keep(spot, any ? o : null); }
    if (was && !doc.querySelector(".error[role=alert]")) {
      TYPED.forEach(function (n) { if (was[n] && f.elements[n]) f.elements[n].value = was[n]; });
      var told = doc.createElement("p"), clear = doc.createElement("button"); told.className = "notice"; told.textContent = "Here is what you had typed before. ";
      clear.type = "button"; clear.className = "quiet"; clear.textContent = "Start afresh"; clear.onclick = function () { f.reset(); keep(spot, null); told.hidden = true; };
      told.appendChild(clear); f.insertBefore(told, f.firstChild); if (f.parentNode.nodeName === "DETAILS") f.parentNode.open = true;
    }
    var later = 0;
    f.addEventListener("input", function () { clearTimeout(later); later = setTimeout(typed, 400); });
    window.addEventListener("pagehide", function () { if (later) typed(); });
    f.addEventListener("reset", function () { clearTimeout(later); later = 0; keep(spot, null); });
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var g = function (n) { var e = f.elements[n]; return e ? e.value : ""; };
      var p = { kind: f.getAttribute("data-outbox"), title: g("title"), body: g("body"), author: g("author"), category: g("category"), replaces: g("replaces"), code: g("code"), parent: g("parent") || f.getAttribute("data-parent") || "", adding: g("adding"), lat: g("lat"), lon: g("lon"), line: g("line"), days: g("days") };
      var out = f.querySelector("[data-outbox-status]"), btn = f.querySelector("button:not([type=button]):not(.quiet)");
      var pick = f.querySelector("[type=file]"), files = pick ? pick.files : [], full = !!f.querySelector("[name=quality][value=full]:checked");
      p.images = [];
      Array.prototype.forEach.call(f.querySelectorAll("[name=keep]:checked"), function (k) { p.images.push({ id: k.value, caption: g("caption-" + k.value) }); });
      if (p.images.length + files.length > 6) { out.textContent = "Not posted: you can add up to 6 pictures."; return; }
      btn.disabled = true; out.textContent = files.length ? "Preparing pictures…" : "Sending…";
      if (!p.code) p.code = load("made", {})[p.parent] || "";
      ready().then(function (C) { C.mark(p); }, function () {}).then(function () { return all(files, full ? original : shrink).catch(function (e) { throw new Refused(e.message); }); })
        .then(function (blobs) { if (root.getAttribute("data-range") === "out") throw new Error("out of range"); return blobs.length ? soonOr(upload(blobs, full, g("caption"), function (t) { out.textContent = t; }), 60 + 60 * blobs.length) : []; })
        .then(function (ids) { out.textContent = "Sending…"; var q = JSON.parse(JSON.stringify(p)); delete q.mycode; q.images = q.images.concat(ids); return soonOr(send(q), 25); })
        .then(function (r) {
        return r.json().then(function (a) {
          btn.disabled = false;
          if (!r.ok) { out.textContent = "Not posted: " + a.error + "."; return; }
          f.reset(); wrote(a.url, a.id);
          if (a.owned) a.code = p.mycode;
          if (a.code) { var made = load("made", {}); made[a.id] = a.code; keep("made", made); fresh(a); return; }
          if (a.url.split("#")[0] === location.pathname) { location.hash = a.id; location.reload(); } else location.href = a.url;
        });
      }).catch(function (e) {
        btn.disabled = false;
        if (e instanceof Refused) { out.textContent = "Not posted: " + e.message + "."; return; }
        // Only the smaller pictures fit in the browser's storage.
        return all(files, shrink).then(function (l) {
          return ready().then(function (C) {
            return all(l, function (b) { return new Response(b).arrayBuffer().then(function (x) { return { b: x, caption: g("caption") }; }); }).then(function (pics) { var n = JSON.parse(JSON.stringify(p)); n.use = n.code; delete n.code; return noteFrom(n, pics, C); });
          }).then(function () {
            f.reset(); out.textContent = "Kept on this device, and sent the next time you open the app in range. ";
            var a = doc.createElement("a"); a.href = "/write"; a.textContent = "Read it, change it or give it to someone"; out.appendChild(a); shelve(true).catch(function () {});
          }, function () { return all(l, dataURL).then(keepSimply); });
        });
        function keepSimply(l) {
          p.pictures = l; p.caption = g("caption");
          var box = load("outbox", []); box.push(p);
          if (keep("outbox", box)) {
            f.reset(); out.textContent = "The outpost is out of range. This will be sent the next time you open the site in range." + (full && l.length ? " The smaller pictures will be sent, not the originals." : "");
          } else if (l.length) out.textContent = "The outpost is out of range, and the pictures are too large for this browser to keep. Remove some and try again, or keep this page open.";
          else out.textContent = "The outpost is out of range, and this browser cannot store your text. Copy it somewhere safe.";
        }
      });
    });
  });

  // --- Formatting --------------------------------------------------------
  // Buttons type the Markdown, so what is sent is the same without them.
  // Each has its label on e-ink, its name, what it types, a key, and an icon.
  var MARKS = [["B", "Bold", "**", "b", "M7 5h6a3.5 3.5 0 010 7H7zM7 12h7a3.5 3.5 0 010 7H7z"], ["I", "Italic", "*", "i", "M10 5h7M7 19h7M14 5l-4 14"], ["Heading", "Heading", "# ", "", "M6 5v14M18 5v14M6 12h12"], ["List", "List", "- ", "", "M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01"], ["1. 2. 3.", "Numbered list", "1. ", "", "M10 6h10M10 12h10M10 18h10M4 4l1-.5V9M3.5 14.5q2.5-1.5 2.5.5L3.5 19H6.5"], ["Checklist", "Checklist", "- [ ] ", "", "M4 5h14v14H4zM8 12l3 3 9-10"], ["Quote", "Quote", "> ", "", "M5 5v14M10 7h10M10 12h10M10 17h6"], ["Link", "Link", "[", "k", "M10 14a4 4 0 006 0l3-3a4 4 0 00-6-6l-1 1M14 10a4 4 0 00-6 0l-3 3a4 4 0 006 6l1-1"]];
  var AT = "M12 8a4 4 0 100 8 4 4 0 000-8zM16 8v5a2.5 2.5 0 005 0v-1a9 9 0 10-4 7.5", PHOTO = "M4 5h16v14H4zM4 16l5-5 4 4 3-3 4 4M15 9h.01";
  function icon(path) {
    var ns = "http://www.w3.org/2000/svg", s = doc.createElementNS(ns, "svg"), p = doc.createElementNS(ns, "path");
    s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("aria-hidden", "true"); p.setAttribute("d", path); s.appendChild(p); return s;
  }
  var LINE = /^(#{1,6} |- \[[ xX]\] |[-*] |\d+\. |> )/;
  function type(t, from, to, text, a, b) {
    t.focus(); t.setSelectionRange(from, to);
    var want = t.value.slice(0, from) + text + t.value.slice(to);
    try { doc.execCommand(text ? "insertText" : "delete", false, text); } catch (e) {} // this way it can be undone
    if (t.value !== want) t.value = want;
    t.setSelectionRange(a, b); t.dispatchEvent(new Event("input", { bubbles: true }));
  }
  function mark(t, m) {
    var v = t.value, a = t.selectionStart, b = t.selectionEnd, s = v.slice(a, b), n = m.length;
    if (/^\*+$/.test(m)) {
      var gap = /^\s*/.exec(s)[0].length, end = /\s*$/.exec(s)[0].length;
      if (s.trim()) { a += gap; b -= end; s = v.slice(a, b); }
      var stars = /\**$/.exec(v.slice(0, a))[0].length, after = /^\**/.exec(v.slice(b))[0].length;
      if (stars >= n && after >= n && (n === 2 || stars !== 2)) type(t, a - n, b + n, s, a - n, b - n);
      else type(t, a, b, m + s + m, a + n, b + n);
    } else if (m === "[") {
      if (/^(https?:\/\/|\/)\S+$/.test(s)) type(t, a, b, "[link text](" + s + ")", a + 1, a + 10);
      else { s = s || "link text"; type(t, a, b, "[" + s + "](https://)", a + s.length + 3, a + s.length + 11); }
    } else {
      var from = v.lastIndexOf("\n", a - 1) + 1, to = v.indexOf("\n", b > a && v.charAt(b - 1) === "\n" ? b - 1 : b); if (to < 0) to = v.length;
      var lines = v.slice(from, to).split("\n"), i = 0, num = /^\d/.test(m);
      var on = lines.every(function (l) { return !l.trim() && lines.length > 1 || (num ? /^\d+\. /.test(l) : l.indexOf(m) === 0 && (LINE.exec(l) || [])[0] === m); });
      var out = lines.map(function (l) { if (!l.trim() && lines.length > 1) return l; var bare = l.replace(LINE, ""); return on ? bare : (num ? ++i + ". " : m) + bare; }).join("\n");
      // A list or quote right below a paragraph needs a line between them.
      var lead = !on && from && v.slice(0, from - 1).split("\n").pop().trim() && !LINE.test(v.slice(0, from - 1).split("\n").pop()) ? "\n" : "";
      var close = from + lead.length + out.length;
      type(t, from, to, lead + out, lines.length > 1 ? from + lead.length : close, close);
    }
  }
  each("textarea[data-md]", function (t, i) {
    var label = t.parentNode, div = function (c) { var d = doc.createElement("div"); d.className = c; return d; }, box = div("md"), top = div("md-top"), card = div("md-card"), bar = div("md-bar"), look = div("md-look prose"), see, people = mentions(t, card);
    function button(m, f) {
      var b = doc.createElement("button"); b.type = "button"; b.className = "quiet";
      if (eink || !m[4]) b.textContent = m[0]; else b.appendChild(icon(m[4]));
      if (m[1] !== m[0] || !eink) { b.title = m[1] + (m[3] ? " (" + (/Mac|iP/.test(navigator.platform) ? "\u2318" : "Ctrl+") + m[3].toUpperCase() + ")" : ""); b.setAttribute("aria-label", m[1]); }
      if (eink && m[0].length === 1) b.className += " md-" + m[3];
      // The keyboard of a phone stays up, and what is selected stays selected.
      b.onmousedown = function (e) { e.preventDefault(); };
      b.onclick = f; return b;
    }
    function write() { look.hidden = true; t.hidden = bar.hidden = false; see.textContent = "Preview"; }
    // The box grows with the text, where the style sheet cannot do it.
    var rows = Number(t.getAttribute("rows")) || 4, grows = window.CSS && CSS.supports && CSS.supports("field-sizing", "content");
    t.style.minHeight = rows * 1.5 + 1.4 + "em";
    function fit() { if (eink || grows || t.hidden || !t.offsetParent) return; var y = window.pageYOffset; t.style.height = "auto"; t.style.height = t.scrollHeight + 2 + "px"; if (window.pageYOffset !== y) window.scrollTo(0, y); }
    t.addEventListener("input", fit); t.addEventListener("focus", fit);
    look.hidden = true; bar.setAttribute("role", "toolbar"); bar.setAttribute("aria-label", "Formatting"); look.setAttribute("aria-live", "polite");
    t.id = t.id || "md-" + i; label.htmlFor = t.id;
    label.parentNode.insertBefore(box, label);
    MARKS.forEach(function (m) { bar.appendChild(button(m, function () { mark(t, m[2]); })); });
    bar.appendChild(button(["@", "Mention someone", "", "", AT], function () {
      var at = t.selectionEnd, gap = /[^\s(]$/.test(t.value.slice(0, at)) ? " @" : "@";
      type(t, at, at, gap, at + gap.length, at + gap.length);
    }));
    var pick = t.form && t.form.querySelector("[data-pictures]");
    if (pick && pick.add) {
      var file = pick.querySelector("[type=file]"); file.parentNode.hidden = true;
      bar.appendChild(button(["Picture", "Add pictures", "", "", PHOTO], function () { file.click(); }));
    }
    see = button(["Preview", "Preview"], function () {
      if (!look.hidden) { write(); t.focus(); return; }
      see.disabled = true;
      ask("/api/v1/preview", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ body: t.value }) })
        .then(function (r) { if (!r.ok) throw r; return r.json(); }).then(function (a) { look.innerHTML = a.html || "<p>Nothing written yet.</p>"; })
        .catch(function () { look.textContent = "The preview needs the outpost, and it is out of range. Your text is still here."; })
        .then(function () { see.disabled = false; see.textContent = "Keep writing"; look.style.minHeight = card.offsetHeight + "px"; look.hidden = false; t.hidden = bar.hidden = true; });
    });
    see.removeAttribute("aria-label"); see.removeAttribute("title"); see.className += " md-see";
    [label, see].forEach(function (e) { top.appendChild(e); });
    [t, look, bar].forEach(function (e) { card.appendChild(e); });
    box.appendChild(top); box.appendChild(card);
    t.addEventListener("keydown", function (e) {
      if (e.isComposing || people(e)) return;
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey) {
        if (e.key === "Enter" && t.form) { var go = t.form.querySelector("button:not([type=button]):not(.quiet)"); if (go) { e.preventDefault(); go.click(); } }
        MARKS.forEach(function (m) { if (m[3] && m[3] === e.key.toLowerCase()) { e.preventDefault(); mark(t, m[2]); } });
      } else if (e.key === "Enter" && !e.shiftKey && t.selectionStart === t.selectionEnd) {
        var at = t.selectionStart, from = t.value.lastIndexOf("\n", at - 1) + 1, line = t.value.slice(from, at), l = /^(\s*)(- \[[ xX]\] |[-*] |(\d+)\. |> )/.exec(line);
        if (!l) return;
        e.preventDefault();
        if (line === l[0]) { type(t, from, at, "", from, from); return; } // Enter on an empty item ends the list
        var next = "\n" + l[1] + (l[3] ? +l[3] + 1 + ". " : l[2].replace(/[xX]/, " "));
        type(t, at, at, next, at + next.length, at + next.length);
      }
    });
    if (pick && pick.add) {
      var take = function (e, from) {
        var l = Array.prototype.filter.call(from && from.files || [], function (f) { return FORMATS.test(f.type); });
        if (l.length) { e.preventDefault(); pick.add(l); }
      };
      t.addEventListener("paste", function (e) { take(e, e.clipboardData); });
      t.addEventListener("drop", function (e) { take(e, e.dataTransfer); });
    }
    if (t.form) t.form.addEventListener("reset", function () { write(); t.style.height = ""; });
    if (t.form) t.form.addEventListener("invalid", write, true);
  });

  // --- Mentions -----------------------------------------------------------
  // After an @ comes a list of people to choose from. It is kept on the device,
  // so it also works out of range.
  function getPeople() {
    if (Date.now() - load("peopleAt", 0) < 10 * 60000 || root.getAttribute("data-range") === "out") return;
    keep("peopleAt", Date.now());
    ask("/api/v1/people").then(function (r) { if (!r.ok) throw 0; return r.json(); }).then(function (a) { keep("people", a.people); }).catch(function () { keep("peopleAt", 0); });
  }
  function mentions(t, card) {
    var list = doc.createElement("ul"), found = [], on = 0, from = 0, asked = {}, extra = [];
    list.className = "at-list"; list.id = "at-" + Math.random().toString(36).slice(2); list.hidden = true; list.setAttribute("role", "listbox"); list.setAttribute("aria-label", "People"); card.appendChild(list);
    t.setAttribute("aria-autocomplete", "list"); t.setAttribute("aria-controls", list.id);
    function close() { list.hidden = true; t.removeAttribute("aria-activedescendant"); }
    function choose(p) { var end = t.selectionEnd, next = t.value.charAt(end) === " " ? "" : " ", at = from + p.handle.length + 1; type(t, from, end, "@" + p.handle + next, at, at); close(); t.setSelectionRange(at + 1, at + 1); }
    function light(n) {
      on = n; Array.prototype.forEach.call(list.children, function (li, i) { li.setAttribute("aria-selected", i === n ? "true" : "false"); });
      t.setAttribute("aria-activedescendant", list.id + "-" + n);
    }
    // place puts the list below the line that is being written. A copy of the
    // text up to there tells how far down that is.
    function place() {
      var c = window.getComputedStyle(t), m = doc.createElement("div"), s = doc.createElement("span");
      ["fontFamily", "fontSize", "fontWeight", "letterSpacing", "lineHeight", "paddingTop", "paddingLeft", "paddingRight", "borderTopWidth", "borderLeftWidth", "boxSizing", "tabSize"].forEach(function (k) { m.style[k] = c[k]; });
      m.style.position = "absolute"; m.style.visibility = "hidden"; m.style.whiteSpace = "pre-wrap"; m.style.overflowWrap = "break-word"; m.style.width = t.clientWidth + "px";
      m.textContent = t.value.slice(0, from); s.textContent = "@"; m.appendChild(s); card.appendChild(m);
      list.style.top = Math.min(t.offsetTop + s.offsetTop + s.offsetHeight - t.scrollTop + 4, t.offsetTop + t.offsetHeight) + "px";
      list.style.left = Math.max(4, Math.min(s.offsetLeft, card.clientWidth - list.offsetWidth - 4)) + "px";
      card.removeChild(m);
    }
    function look() {
      var m = t.selectionStart === t.selectionEnd && /(^|[^\w@\/.+-])@([\w.-]*(?:@[\w-]*)?)$/.exec(t.value.slice(0, t.selectionStart));
      if (!m) { close(); return; }
      var q = m[2].toLowerCase(), here = [], seen = {};
      from = t.selectionStart - m[2].length - 1;
      each(".byline .by a[href^='/people/']", function (a) { // whoever is in this conversation comes first
        var to = a.getAttribute("href"), box = a.parentNode.parentNode.parentNode.parentNode, h = box.querySelector(".handle"), im = box.querySelector(".face");
        here.push({ handle: h ? h.textContent.replace(/^@/, "") : to.slice(8), name: a.textContent, url: to, picture: im ? im.getAttribute("src") : "", near: true });
      });
      found = here.concat(load("people", []), extra).map(function (p, i) {
        var name = p.name.toLowerCase(), rank = p.handle.indexOf(q) === 0 || name.indexOf(q) === 0 ? 0 : (" " + name).indexOf(" " + q) >= 0 ? 1 : q.length > 1 && (p.handle.indexOf(q) >= 0 || name.indexOf(q) >= 0) ? 2 : 9;
        return { p: p, r: rank * 10000 + (p.near ? 0 : 1000) + i };
      }).filter(function (x) { return x.r < 90000 && !seen[x.p.handle] && (seen[x.p.handle] = 1); }).sort(function (a, b) { return a.r - b.r; }).slice(0, 6).map(function (x) { return x.p; });
      // People who wrote nothing yet are not in the list, but have a username.
      if (/^[a-z0-9][\w.-]*[a-z0-9]$/.test(q) && !asked[q] && !found.some(function (p) { return p.handle === q; }) && root.getAttribute("data-range") !== "out") {
        asked[q] = 1;
        ask("/api/v1/people?q=" + encodeURIComponent(q)).then(function (r) { return r.json(); }).then(function (a) { if (a.people.length) { extra = extra.concat(a.people); if (doc.activeElement === t) look(); } }).catch(function () { delete asked[q]; });
      }
      if (!found.length || found.length === 1 && found[0].handle === q) { close(); return; }
      list.textContent = "";
      found.forEach(function (p, i) {
        var li = doc.createElement("li"), who = doc.createElement("span"), name = doc.createElement("strong"), handle = doc.createElement("span"), f = doc.createElement(p.picture ? "img" : "span");
        li.id = list.id + "-" + i; li.setAttribute("role", "option"); f.className = "face" + (p.picture ? "" : " none");
        if (p.picture) { f.alt = ""; f.width = f.height = 32; f.onerror = function () { f.style.visibility = "hidden"; }; f.src = p.picture; }
        name.textContent = p.name; handle.textContent = "@" + p.handle; handle.className = "handle";
        who.appendChild(name); who.appendChild(doc.createTextNode(" ")); who.appendChild(handle); li.appendChild(f); li.appendChild(who);
        li.onmousedown = function (e) { e.preventDefault(); }; li.onclick = function () { choose(p); };
        list.appendChild(li);
      });
      list.hidden = false; light(0); place();
    }
    t.addEventListener("input", look); t.addEventListener("click", look); t.addEventListener("focus", getPeople);
    t.addEventListener("blur", function () { setTimeout(function () { if (doc.activeElement !== t) close(); }, 150); });
    // Says whether a key was meant for the list.
    return function (e) {
      if (list.hidden) return false;
      var k = e.key;
      if (k === "Escape") close();
      else if (k === "ArrowDown" || k === "ArrowUp") light((on + (k === "ArrowDown" ? 1 : found.length - 1)) % found.length);
      else if ((k === "Enter" || k === "Tab") && !e.ctrlKey && !e.metaKey && !e.shiftKey) choose(found[on]);
      else return false;
      e.preventDefault(); e.stopPropagation(); return true;
    };
  }

  // --- Pages that are still working -------------------------------------
  // Only the changing parts are replaced, so nothing being filled in is lost.
  // E-ink screens flash when they change, so there it is left to a link.
  var working = $("[data-refresh]");
  if (working && !eink) (function () {
    // One turn at a time. A phone can put a page to sleep in the middle of one,
    // so an answer that takes too long is given up, and coming back to the page
    // asks right away.
    var turn = 0, due = 0, resting = false;
    var later = function (ms) { clearTimeout(due); due = setTimeout(again, ms); };
    var again = function () {
      var mine = ++turn;
      later(12000);
      fetch(working.getAttribute("data-refresh"), { cache: "no-store" }).then(function (r) { if (!r.ok) throw 0; return r.text(); }).then(function (t) {
        if (mine !== turn) return;
        var d = new DOMParser().parseFromString(t, "text/html");
        each("[data-live]", function (e) {
          var n = d.querySelector('[data-live="' + e.getAttribute("data-live") + '"]');
          if (n && n.innerHTML !== e.innerHTML && !e.contains(doc.activeElement)) e.innerHTML = n.innerHTML;
        });
        resting = !d.querySelector("[data-refresh]");
        if (resting) { clearTimeout(due); if (working.hasAttribute("data-then-reload")) location.reload(); } else later(2000);
      }).catch(function () { if (mine === turn) later(5000); });
    };
    later(1000);
    doc.addEventListener("visibilitychange", function () { if (!doc.hidden && !resting) again(); });
  })();

  var totals = $("[data-totals]");
  if (totals) {
    $("[data-estimate]").hidden = true;
    var add = function () {
      var n = 0, x = 0, free = totals.getAttribute("data-free");
      each("[data-totals] [name=item]:checked", function (i) { n += Number(i.getAttribute("data-bytes")); x += Number(i.getAttribute("data-index")); });
      var show = function (b) { return b < 1e9 ? Math.round(b / 1e6) + " MB" : (b / 1e9).toFixed(1) + " GB"; };
      status("[data-total]", show(n)); status("[data-index-total]", show(x));
      $("[data-tight]").hidden = !free || n + (totals.elements.index.checked ? x : 0) <= Number(free);
    };
    totals.addEventListener("change", add); add();
  }

  // --- Am I looking at a saved copy? -----------------------------------
  // news.js greys out what needs the outpost.
  var line = $("[data-saved-copy]"), ranges = false;
  function range(is) {
    if (root.getAttribute("data-range") === is) return;
    root.setAttribute("data-range", is);
    var e = doc.createEvent("Event"); e.initEvent("outpost-range", false, false); window.dispatchEvent(e);
  }
  function outNote() {
    ranges = true;
    if (doc.querySelector("[data-packs]") && location.pathname !== "/offline") {
      note(location.pathname === "/search" ? "The outpost is out of range, so this searches only what is saved on this device." : "The outpost is out of range, and that page is not saved on this device. Here is what is.");
      return;
    }
    if (location.pathname === "/offline") { note("The outpost is out of range. You can still open everything listed here."); return; }
    note("Out of range. This page is from " + new Date(live ? live.asOf() : Number(doc.body.getAttribute("data-rendered")) * 1000).toLocaleString(LOC, { dateStyle: "medium", timeStyle: "short" }) + ". " + (can ? "Greyed-out links are not on this device. " : ""));
    if (can) { var all = doc.createElement("a"); all.href = "/offline"; all.textContent = "See what is saved"; line.appendChild(all); }
  }
  // live.js calls this with every answer, or when there is none.
  store.range = function (is, elsewhere, app) {
    var before = root.getAttribute("data-range"), other = $("[data-elsewhere]");
    if (is === "in") {
      appIs(app); if (before === "in") return;
      if (before) {
        // Another page was asked for out of range, and this one came instead.
        if (doc.querySelector("[data-packs]") && location.pathname !== "/offline") { location.reload(); return; }
        if (ranges) { line.hidden = true; ranges = false; }
        other.hidden = true; live.say("Back in range");
      }
      range("in"); arrive(); flush().catch(function () {}); autoSync();
      return;
    }
    if (elsewhere) { if (before !== "out" || other.hidden) { if (ranges) line.hidden = true; ranges = false; range("out"); visiting(elsewhere); } return; }
    if (before === "out") return;
    range("out"); outNote(); if (before) live.say("Out of range");
  };
  var live = window.outpostLive;
  if (!live) fetch("/api/v1/status", { cache: "no-store" }).then(function (r) { range(r.ok ? "in" : "out"); }, function () { range("out"); });

  each("[data-print]", function (b) { b.hidden = false; b.onclick = function () { window.print(); }; });

  // Without https there is no clipboard to write to, but a selection can be
  // copied. Where even that fails, the address is at least selected.
  each("[data-copy]", function (b) {
    var line = b.parentNode, said = line.querySelector("[data-copied]"); line.hidden = false;
    b.onclick = function () {
      var all = doc.createRange(), sel = window.getSelection(), ok = false;
      all.selectNodeContents($(b.getAttribute("data-copy"))); sel.removeAllRanges(); sel.addRange(all);
      try { ok = doc.execCommand("copy"); } catch (e) { /* not allowed here */ }
      said.textContent = ok ? "Copied." : "Press and hold the selected address to copy it.";
    };
  });

  // Checking a password takes seconds on a small computer, so say that it goes
  // on, and do not let people start it twice.
  each("form[data-slow]", function (f) {
    var line = doc.createElement("div"), off = [];
    line.hidden = true; line.setAttribute("data-slow-line", "");
    line.innerHTML = '<p role="status"></p><progress></progress>';
    f.appendChild(line);
    f.addEventListener("submit", function (ev) {
      setTimeout(function () { // once the form is on its way, with the button that was pressed
        if (ev.defaultPrevented || off.length) return;
        each("button", function (b) { if (!b.disabled && f.contains(b)) { b.disabled = true; off.push(b); } });
        line.hidden = false; line.firstChild.textContent = "Working on it. A small outpost can take several seconds.";
      }, 0);
    });
    // Coming back to this page later.
    window.addEventListener("pageshow", function () { off.forEach(function (b) { b.disabled = false; }); off = []; line.hidden = true; });
  });

  // --- A better address ---------------------------------------------------
  // Asking for the secure address fails quietly unless this device trusts the
  // certificate. So people are led to the certificate first, and to the address
  // only when it opens without a warning.
  var better = doc.body.getAttribute("data-better"), nearBy = doc.body.getAttribute("data-near-by"), setup = $("[data-setup]"), hint = $("[data-setup-note]"), trusts = "", refused = false, safe = false, trying = null;
  function opens(at) {
    if (!at || !window.fetch) return Promise.resolve(false);
    return Promise.race([fetch(at + "/api/v1/status", { cache: "no-store", credentials: "omit" }).then(function (r) { return r.json(); }).then(function (x) { return x.outpost === me; }), new Promise(function (ok) { setTimeout(ok, 8000, false); })]).catch(function () { return false; });
  }
  // is: "own" or "near" for the address that opens, or "none".
  function look() {
    if (!better) return Promise.resolve("");
    if (!trying) trying = Promise.all([opens(better), opens(nearBy)]).then(function (x) { trying = null; trusts = x[0] ? "own" : x[1] ? "near" : "none"; tellSetup(); return trusts; });
    return trying;
  }
  function tellSetup() {
    if (hint && !setup) {
      // Someone on https without trust went past a warning, or has an older certificate.
      var ready = trusts === "own" || trusts === "near", show = ready || trusts === "none" && (location.protocol === "http:" || refused), later = load("setup-later", null);
      if (later && later.is === (ready ? "ready" : "none") && Date.now() - later.at < 30 * 864e5) show = false;
      if (!show && later && later.at > performance.timeOrigin) return; // it says where to find this
      hint.hidden = !show; if (!show) return;
      $("[data-setup-text]").textContent = !ready ? "Some things do not work at this address, such as the app and passkeys." : location.protocol === "http:" ? "This device is ready for the secure address." : "This outpost has an address that no other outpost shares.";
      var a = $("[data-setup-go]"); a.textContent = ready ? "Go there" : "Set up this device";
      a.href = ready ? (trusts === "own" ? better : nearBy) + location.pathname + location.search + location.hash : "/setup";
      $("[data-setup-later]").onclick = function () { keep("setup-later", { is: ready ? "ready" : "none", at: Date.now() }); $("[data-setup-text]").textContent = "You can do this any time. The menu has it too:"; a.textContent = "Set up this device"; a.href = "/setup"; this.hidden = true; };
    }
    if (setup && trusts) {
      var is = trusts === "none" && safe ? "near" : trusts; // the certificate is fine, but the name does not open
      stepOne(is !== "none");
      $("[data-ready]").hidden = is !== "own"; $("[data-near]").hidden = is !== "near";
      each("[data-wait]", function (e) { e.hidden = is !== "none"; });
    }
  }
  function stepOne(done) { var s = $("[data-step=trust]"); if (!s) return; s.querySelector("[data-done]").hidden = !done; s.querySelector("[data-todo]").hidden = done; }
  if (setup) {
    var ua = navigator.userAgent, device = /iPhone|iPad|iPod/.test(ua) || /Macintosh/.test(ua) && navigator.maxTouchPoints > 1 ? "ios" : /Android/.test(ua) ? /Firefox/.test(ua) ? "firefox-android" : "android" : /Firefox/.test(ua) ? "firefox" : /Windows/.test(ua) ? "windows" : /Macintosh/.test(ua) ? "mac" : "linux";
    each("details[data-device]", function (e) { if (e.getAttribute("data-device") === device) { e.open = true; e.parentNode.insertBefore(e, $("details[data-device]")); } });
    each("[data-only]", function (e) { var d = e.getAttribute("data-device"); e.hidden = d !== (device === "ios" ? device : /android/.test(device) ? "android" : "computer"); });
    var retry = $("[data-check]");
    if (retry) retry.onclick = function () { var o = $("[data-check-said]"); retry.disabled = true; o.textContent = "Checking"; look().then(function (is) { retry.disabled = false; o.textContent = is === "none" ? "Not yet. This device does not trust the certificate." : ""; }); };
  }
  look();
  // Back from the settings, where the certificate may have been accepted.
  if (better) doc.addEventListener("visibilitychange", function () { if (!doc.hidden && trusts !== "own") look(); });

  // --- What is being synced -----------------------------------------------
  // strip shows it at the top of any page: what goes on until it ends, what
  // came of it for a while, and what went wrong until it is closed. The runner
  // goes before pages that are saved for offline use.
  var strips = { by: "", t: 0 };
  function strip(by, is, text, count) {
    var s = $("[data-strip]"), t = $("[data-strip-text]");
    if (!s || strips.by === "runner" && by !== "runner") return;
    clearTimeout(strips.t); strips.by = is ? by : ""; s.hidden = !is; if (!is) return;
    s.className = "strip " + is; if (t.textContent !== text) t.textContent = text;
    $("[data-strip-count]").textContent = count || ""; $("[data-strip-close]").hidden = is !== "failed";
    if (is === "done") strips.t = setTimeout(function () { strip(by, ""); }, 8000);
  }
  if ($("[data-strip-close]")) $("[data-strip-close]").onclick = function () { strip(strips.by, ""); };
  // The sign of the runner is in the top bar while it is on, and turns while
  // it looks around.
  var running = false;
  function sign(busy) {
    var a = $("[data-run]"), on = !!(load("runner", null) || {}).on, say;
    running = busy; if (!a) return;
    say = busy ? "Runner, looking for news" : "Runner is on";
    a.hidden = !on && !busy; a.className = busy ? "run busy" : "run"; a.title = say; a.setAttribute("aria-label", say);
  }
  function things(n) { return n + (n === 1 ? " thing" : " things"); }

  // --- Carrying by itself -------------------------------------------------
  // The work is done by runner.js, in a frame of its own.
  var frame = null, waits = null;
  function round(now) {
    if (!now && !(load("runner", null) || {}).on || !window.indexedDB) return;
    if (now) strip("runner", "busy", "Looking for outposts");
    if (frame && !waits) { frame.contentWindow.postMessage({ go: true, now: now }, location.origin); return; }
    waits = { go: true, now: now || waits && waits.now };
    if (frame) return;
    var l = $("link[data-v]");
    frame = doc.createElement("iframe"); frame.hidden = true; frame.title = "Carrying"; frame.tabIndex = -1; frame.src = "/static/round.html?v=" + (l ? l.getAttribute("data-v") : ""); doc.body.appendChild(frame);
  }
  window.addEventListener("message", function (e) {
    var m = e.data && e.data.round, more;
    if (!frame || e.source !== frame.contentWindow || e.origin !== location.origin || !m) return;
    if (m.ready) { var w = waits; waits = null; if (w) frame.contentWindow.postMessage(w, location.origin); return; }
    if (m.start) { sign(true); return; }
    if (m.at) { strip("runner", "busy", (m.gives ? "Handing over news to " : "Picking up news from ") + m.at); return; }
    sign(false);
    if (m.moved.some(function (o) { return o.got; })) { shelve(true).catch(function () {}); arrived(); }
    var bad = m.failed.map(function (f) { return f.name + ": " + f.error; }).join(", "), was = load("runner-told", "");
    keep("runner-told", bad);
    // Trouble that lasts is told once, or when somebody asks.
    if (bad && (m.now || bad !== was)) strip("runner", "failed", "Syncing did not work. " + bad + ".");
    else if (m.moved.length) strip("runner", "done", m.moved.map(function (o) { return o.name + ": " + [o.gave ? "handed over " + things(o.gave) : "", o.got ? "picked up " + things(o.got) : ""].filter(Boolean).join(", "); }).join(". ") + ".");
    else if (m.now) strip("runner", "done", m.met ? "Everything is up to date." : "No outpost answered.");
    else if (strips.by === "runner") strip("runner", "");
    more = doc.createEvent("CustomEvent"); more.initCustomEvent("outpost-round", false, false, m); window.dispatchEvent(more);
  });
  store.round = round; store.sign = function () { sign(running); }; sign(false);
  setTimeout(function () { round(); }, 2000); setInterval(function () { if (!doc.hidden) round(); }, 120000);
  doc.addEventListener("visibilitychange", function () { if (!doc.hidden) round(); });

  // --- Other outposts at this address ------------------------------------
  function remember() {
    var l = load("outposts", {}); l[me] = { name: doc.body.getAttribute("data-name"), seen: Date.now() }; keep("outposts", l);
  }
  function banner(text, label, go) {
    var n = $("[data-elsewhere]"); if (!n) return;
    var b = doc.createElement("button"); b.type = "button"; b.textContent = label; b.onclick = go;
    n.textContent = text; n.appendChild(b); n.hidden = false;
  }
  function unsent(id) { return load("outbox", [], id).length + load("later", [], id).length + load("waiting", 0, id); }
  // A kept page from one outpost, opened next to another.
  function visiting(name) {
    banner("You are at " + name + " now. This is a copy from " + doc.body.getAttribute("data-name") + ", and nothing you write here is sent until you are back there.", "Go to " + name, function () { location.href = "/"; });
  }
  function arrive() {
    if (!me) return;
    var last = load("here", ""), l = load("outposts", {}), moved = load("moved", null);
    remember();
    if (last !== me) { keep("here", me); moved = l[last] ? last : null; keep("moved", moved); tellWorker(); }
    if (!moved || !l[moved]) return;
    var n = unsent(moved), was = l[moved].name;
    banner("This is " + doc.body.getAttribute("data-name") + ". It has the same address as " + was + ", where you were before. Your sign-in and saved pages from there are kept apart" + (n ? ", and " + (n === 1 ? "1 thing" : n + " things") + " you wrote there will be sent when you are back" : "") + ".", "OK", function () { keep("moved", null); $("[data-elsewhere]").hidden = true; });
  }
  // The worker cannot read localStorage, so it is told what it needs.
  function tellWorker(id) {
    if (!window.isSecureContext || !("caches" in window) || !me) return Promise.resolve();
    return caches.open("outposts").then(function (c) {
      return Promise.all([c.put("/local/here", new Response(id || me)), c.put("/local/first", new Response(load("first", "-")))]);
    }).then(function () { if (navigator.serviceWorker && navigator.serviceWorker.controller) navigator.serviceWorker.controller.postMessage("look again"); }).catch(function () {});
  }

  // --- Adding files to the library ---------------------------------------
  // Large files take a while, so show how far they are.
  var up = $("form[data-upload]");
  function megabytes(n) { return n < 1e5 ? Math.max(1, Math.round(n / 1e3)) + " kB" : (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + " MB"; }
  // The list of what was chosen. Choosing again adds to it, where the browser
  // lets a script put files together.
  if (up) (function () {
    var pick = up.elements.file, rows = doc.createElement("ul"), said = doc.createElement("p"), have = [], able = false, most = Number(up.getAttribute("data-most")), many = Number(up.getAttribute("data-many"));
    try { able = !!new DataTransfer().items.add; } catch (e) {}
    rows.className = "chosen"; said.className = "hint"; said.setAttribute("role", "status");
    pick.parentNode.parentNode.insertBefore(rows, pick.parentNode.nextSibling); rows.parentNode.insertBefore(said, rows.nextSibling);
    function wrong(f) { return most && !/\.epub$/i.test(f.name) ? "Not an .epub file" : most && f.size > most ? "Too large" : ""; }
    function set(l) {
      if (able) { var d = new DataTransfer(); l.forEach(function (f) { d.items.add(f); }); pick.files = d.files; }
      have = l; show();
    }
    function show() {
      var sum = 0, bad = 0; rows.textContent = "";
      have.forEach(function (f, i) {
        var li = doc.createElement("li"), n = doc.createElement("span"), m = doc.createElement("small"), w = wrong(f), b;
        sum += f.size; n.textContent = f.name; m.textContent = w || megabytes(f.size); if (w) { bad++; li.className = "bad"; }
        li.appendChild(n); li.appendChild(m);
        if (able) {
          b = doc.createElement("button"); b.type = "button"; b.className = "quiet"; b.textContent = "\u00d7"; b.title = "Take out"; b.setAttribute("aria-label", "Take out " + f.name);
          b.onclick = function () { set(have.filter(function (x, k) { return k !== i; })); pick.focus(); }; li.appendChild(b);
        }
        rows.appendChild(li);
      });
      up.wrong = many && have.length > many ? "These are more books than you can add at a time. Take some out." : bad ? "Take out the marked files first." : "";
      said.textContent = up.wrong || (have.length > 1 ? "Together " + megabytes(sum) : "");
    }
    function add(l) {
      var old = able ? have : [];
      set(old.concat(Array.prototype.filter.call(l, function (f) { return !old.some(function (o) { return o.name === f.name && o.size === f.size && o.lastModified === f.lastModified; }); })));
    }
    pick.addEventListener("change", function () { if (pick.files.length) add(Array.prototype.slice.call(pick.files)); else if (able) set(have); else { have = []; show(); } });
    if (able) ["dragover", "drop"].forEach(function (k) {
      up.addEventListener(k, function (e) {
        if (!e.dataTransfer || Array.prototype.indexOf.call(e.dataTransfer.types, "Files") < 0) return;
        e.preventDefault(); if (k === "drop" && !up.busy && e.dataTransfer.files.length) add(Array.prototype.slice.call(e.dataTransfer.files));
      });
    });
    if (pick.files.length) add(Array.prototype.slice.call(pick.files)); // after going back
  })();
  if (up && window.FormData && window.XMLHttpRequest) up.addEventListener("submit", function (ev) {
    ev.preventDefault();
    var box = up.querySelector("[data-upload-status]"), line = box.querySelector("p"), bar = box.querySelector("progress"), b = up.querySelector("button.main"), l = up.elements.file.files, sum = 0, awake = null, free = up.getAttribute("data-free");
    Array.prototype.forEach.call(l, function (f) { sum += f.size; });
    box.hidden = false;
    if (up.wrong) { line.textContent = up.wrong; return; }
    if (free && sum > Number(free)) { line.textContent = "There is not enough space at the outpost for that."; return; }
    var x = new XMLHttpRequest(), leave = function (e) { e.preventDefault(); e.returnValue = ""; };
    function end(t) { window.removeEventListener("beforeunload", leave); if (awake) awake.release().catch(function () {}); if (t) { line.textContent = t; b.disabled = up.busy = false; } }
    b.disabled = up.busy = true; line.textContent = "Sending…"; window.addEventListener("beforeunload", leave);
    // A phone that goes to sleep stops sending.
    if (navigator.wakeLock) navigator.wakeLock.request("screen").then(function (w) { awake = w; }).catch(function () {});
    x.upload.onprogress = function (e) {
      if (!e.lengthComputable) return;
      bar.value = 100 * e.loaded / e.total;
      line.textContent = e.loaded < e.total ? "Sent " + megabytes(e.loaded) + " of " + megabytes(e.total) : "Everything was sent. The outpost is checking it.";
    };
    x.onload = function () {
      if (/[?]done=/.test(x.responseURL || "")) { end(); location.href = x.responseURL; return; }
      var m = new DOMParser().parseFromString(x.responseText, "text/html").querySelector("main p, h1 + p");
      end(m ? m.textContent : "That did not work. Try again.");
    };
    x.onerror = function () { end("The connection was lost. Files that had arrived whole are in the library. Send the others again."); };
    x.open("POST", up.action); x.send(new FormData(up));
  });

  // Where someone was in a book. It stays on their own device.
  var book = $("[data-book]");
  if (book) {
    var places = load("reading", {}), inBook = book.getAttribute("data-book"), on = $("[data-continue]");
    if (book.hasAttribute("data-part")) {
      delete places[inBook]; places[inBook] = { url: location.pathname, part: Number(book.getAttribute("data-part")) };
      var known = Object.keys(places); while (known.length > 200) delete places[known.shift()];
      keep("reading", places);
    } else if (on && places[inBook] && places[inBook].part > 1) { on.href = places[inBook].url; on.textContent = "Continue with part " + places[inBook].part; on.hidden = false; }
  }

  // --- Saving for offline ----------------------------------------------
  var can = window.isSecureContext && "serviceWorker" in navigator && "caches" in window;
  if (!can) { each("[data-insecure]", function (e) { e.hidden = false; }); return; }
  // Saved pages are useless without the worker that serves them, so saving
  // waits for it and fails out loud if it could not be installed.
  // A copy opened next to another outpost must not claim to be there.
  var worker = caches.open("outposts").then(function (c) { return c.match("/local/first"); }).then(function (x) { return x ? null : tellWorker(); }).catch(function () {}).then(function () { return navigator.serviceWorker.register("/sw.js"); }).then(function (reg) {
    // Registered is not yet working: wait until it is ready to answer.
    return reg.active || Promise.race([navigator.serviceWorker.ready, new Promise(function (ok, no) { setTimeout(no, 20000); })]);
  });
  worker.then(function () { safe = true; if (setup) { stepOne(true); tellSetup(); } }, function () { refused = true; tellSetup(); });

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
    Array.prototype.forEach.call(d.querySelectorAll("a[data-media]"), function (a) { add(a.getAttribute("href")); });
    // A book brings its chapters and pictures.
    Array.prototype.forEach.call(d.querySelectorAll("[data-with]"), function (e) { e.getAttribute("data-with").split(" ").forEach(add); });
    return out;
  }
  function sizeOf(u) { return fetch(u, { method: "HEAD" }).then(function (r) { return r.ok ? Number(r.headers.get("Content-Length")) || 0 : 0; }); }
  // saveMedia stores the files, or fails: a page without its video is not saved.
  function saveMedia(cache, urls, report, stop) {
    var got = 0;
    return urls.reduce(function (p, u) {
      return p.then(function () { return cache.match(u); }).then(function (hit) {
        if (hit) return hit.blob().then(function (b) { got += b.size; });
        var o = stop ? { signal: stop.signal } : {}; if (/^\/book\//.test(u)) o.credentials = "omit"; // as with other pages
        return ask(u, o).then(function (r) {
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
    return ask(url, { credentials: "omit", cache: "no-cache" }).then(function (r) {
      if (!r.ok) throw new Error(url);
      return r.clone().text().then(function (html) {
        var d = new DOMParser().parseFromString(html, "text/html"), more = [], h = d.querySelector("h1");
        Array.prototype.forEach.call(d.querySelectorAll("img[src],script[src],link[rel=stylesheet]"), function (i) {
          var u = new URL(i.getAttribute("src") || i.getAttribute("href"), location.origin);
          if (u.origin === location.origin && (u.pathname.indexOf("/static/") || i.hasAttribute("data-brand"))) more.push(u.pathname + u.search);
        });
        // The page itself comes last. If someone leaves in between, there is
        // no page without its scripts.
        return Promise.all(more.map(function (u) {
          // Pictures never change under the same address, so one copy will do.
          return cache.match(u).then(function (hit) { return hit && /^\/(images|cover)\//.test(u) ? hit : cache.add(u).then(function () { return cache.match(u); }); })
            .then(function (x) { return x ? x.clone().blob() : null; }).then(function (b) { return b ? b.size : 0; }).catch(function () { return 0; });
        })).then(function (sizes) { return cache.put(url, r).then(function () { return sizes; }); }).then(function (sizes) {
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
    syncing = worker.then(function () { return Promise.all([store.cache("saved"), ask("/api/v1/packs", { cache: "no-store" }).then(function (r) { if (!r.ok) throw 0; return r.json(); })]); }).then(function (x) {
      var cache = x[0], want = wanted(x[1].packs, rules), had = savedList(), fresh = load("layout", "") !== x[1].layout;
      var gone = Object.keys(had).filter(function (u) { return had[u].by && !want[u]; });
      var todo = Object.keys(want).filter(function (u) { return fresh || !had[u] || !want[u].version || want[u].version !== had[u].version; });
      // Newest first, so a visit cut short still brings what matters.
      todo.sort(function (a, b) { return (want[b].safe - want[a].safe) || want[b].time - want[a].time; });
      var total = todo.length, done = 0, failed = 0;
      // Pages without a version are fetched to be safe, but are not news.
      var news = todo.filter(function (u) { return fresh || !had[u] || want[u].version; }).length;
      var inline = !!$("[data-sync-status]"); // that page tells it itself
      function next() {
        var u = todo.shift();
        if (!u) return Promise.resolve();
        return savePage(cache, u).then(function (s) {
          var l = savedList(), w = want[u];
          var media = (had[u] || {}).media || [];
          if (had[u] && !had[u].by) w.by = "";
          l[u] = { title: s.title, bytes: s.bytes + (media.length ? had[u].mediaBytes || 0 : 0), more: s.more.concat(media), media: media, mediaBytes: (had[u] || {}).mediaBytes, version: w.version, time: w.time, safe: w.safe, by: w.by }; keep("saved", l);
        }).catch(function () { failed++; }).then(function () { done++; report("Saved " + done + " of " + total); if (news && total > 1 && !inline) strip("offline", "busy", "Saving for offline use", done + "/" + total); return next(); });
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
        if (strips.by === "offline") strip("offline", failed ? "failed" : "done", failed ? "Some pages could not be saved for offline use." : "Saved for offline use.");
        report(failed ? total - failed + " pages saved, " + failed + " could not be saved. Try again in better range."
          : "Up to date. " + (news ? news + (news === 1 ? " page was" : " pages were") + " new or changed" : "Nothing had changed") + (gone.length + cut ? ", " + (gone.length + cut) + " cleared out" : "") + ".");
      });
    });
    var end = function () { syncing = null; if (strips.by === "offline" && $("[data-strip]").className === "strip busy") strip("offline", ""); };
    syncing.then(end, end);
    return syncing;
  }
  // basics keeps every page of the menu, so that out of range the way to a
  // saved page is the same as ever. "menu" lists them, with their pictures.
  function basics(cache) {
    var l = ["/", "/new", "/offline"], whole = false;
    if (Date.now() - load("menued", 0) > 10 * 60 * 1000) {
      whole = true; l = l.concat("/library", "/menu", "/carry", "/carry/read", "/carry/genuine", "/write", "/community/new", "/community/new?collection=1", (doc.body.getAttribute("data-keep") || "").split(" ").filter(Boolean));
      each(".top nav a,footer nav a", function (a) { var u = a.pathname + a.search; if (a.origin === location.origin && !/^\/(operator|account|kit)/.test(u) && l.indexOf(u) < 0) l.push(u); });
    }
    function one(p, u) {
      return p.then(function () { return savePage(cache, u); }).then(function (s) {
        var menu = load("menu", {}), old = menu[u] || [], used = {}, idx = savedList(); menu[u] = s.more; keep("menu", menu);
        [menu, idx].forEach(function (o) { Object.keys(o).forEach(function (k) { (o === menu ? o[k] : o[k].more || []).forEach(function (m) { used[m] = 1; }); }); });
        return Promise.all(old.filter(function (m) { return !used[m]; }).map(function (m) { return cache["delete"](m); }));
      }).catch(function () {});
    }
    return l.reduce(one, Promise.resolve()).then(function () {
      // The first page of each kind of thing in the library.
      return whole ? cache.match("/library").then(function (r) { return r ? r.text() : ""; }).then(function (t) {
        var d = new DOMParser().parseFromString(t, "text/html");
        return Array.prototype.map.call(d.querySelectorAll("a[data-shelf]"), function (a) { return a.getAttribute("href"); }).reduce(one, Promise.resolve());
      }) : null;
    }).then(function () { if (whole) keep("menued", Date.now()); return shelve(true); }).catch(function () {}); // or else again in a while
  }
  // shelve puts what someone carries among the saved pages. It runs when there
  // is something new, and when a list it adds to was fetched again.
  var shelving = null, again = false;
  function script(name) {
    var v = $("link[data-v]"), s = doc.createElement("script");
    return new Promise(function (ok, bad) { s.src = "/static/" + name + "?v=" + (v ? v.getAttribute("data-v") : ""); s.onload = ok; s.onerror = bad; doc.head.appendChild(s); });
  }
  function shelve(now) {
    var stamp = localStorage.getItem("carried"), v = $("link[data-v]"), ver = v ? v.getAttribute("data-v") : "", mark = stamp + ver;
    if (!can || !stamp || !now && load("shelved", "") === mark) return Promise.resolve(0);
    if (shelving) { again = true; return shelving; }
    shelving = worker.then(function () { return window.Carry ? null : script("carry.js"); }).then(function () { return window.Shelf ? null : script("shelf.js"); }).then(function () {
      // Which outposts the operator here trusts, as far as is known.
      return Promise.race([ask("/api/v1/outposts").then(function (r) { return r.json(); }).then(function (x) { keep("trusted", [x.code].concat(x.outposts.filter(function (o) { return o.trusted; }).map(function (o) { return o.code; }))); }).catch(function () {}), new Promise(function (ok) { setTimeout(ok, 3000); })]);
    }).then(function () { return store.cache("saved"); }).then(function (c) {
      return Shelf.run({ cache: c, load: load, keep: keep, drop: drop, trusted: load("trusted", []), v: ver });
    }).then(function (n) { keep("shelved", mark); return n; });
    var end = function () { shelving = null; if (again) { again = false; shelve(true).catch(function () {}); } };
    shelving.then(end, end);
    return shelving;
  }
  // keepPage saves a page of the menu now, for something that needs it.
  store.keepPage = function (u) {
    return !can ? Promise.resolve() : worker.then(function () { return store.cache("saved"); }).then(function (c) { return savePage(c, u); }).then(function (s) { var menu = load("menu", {}); menu[u] = s.more; keep("menu", menu); return shelve(true); }).catch(function () {});
  };
  store.shelve = shelve;
  // Collections that only this device knows can be chosen for a new page.
  var col = $('form[data-outbox="page"] select[name=parent]') || $('form[data-outbox="page"]');
  if (col) ready().then(function (C) { return C.things(); }).then(function (x) {
    var want = (/^#in=([0-9a-f]{20})$/.exec(location.hash) || [])[1], l = x.list.filter(function (t) { return t.kind === "page" && t.category === "collection"; });
    if (!l.length) return;
    if (col.nodeName !== "SELECT") {
      var lab = doc.createElement("label"), s = doc.createElement("select"), o = doc.createElement("option"); lab.textContent = "Collection"; s.name = "parent"; o.value = "none"; o.textContent = "None"; s.appendChild(o); lab.appendChild(s);
      col.insertBefore(lab, col.elements.body.closest(".md") || col.elements.body.parentNode); col = s;
    }
    l.forEach(function (t) { if (Array.prototype.some.call(col.options, function (y) { return y.value === t.root; })) return; var y = doc.createElement("option"); y.value = t.root; y.textContent = t.title + (t.note ? " (not posted yet)" : ""); col.appendChild(y); });
    if (want) col.value = want;
  }).catch(function () {});
  function renew() {
    var u = load("stale", [])[0];
    if (!u) return;
    store.cache("saved").then(function (c) { return savePage(c, u); }).then(function (s) {
      var l = savedList(), was = l[u], media = (was || {}).media || [];
      if (was) { was.title = s.title; was.bytes = s.bytes + (was.mediaBytes || 0); was.more = s.more.concat(media); keep("saved", l); }
    }, function (e) { if (e.other || !e.message || e.message.charAt(0) !== "/") throw e; }) // it is gone from the outpost, so the old copy stays
      .then(function () { keep("stale", load("stale", []).filter(function (x) { return x !== u; })); renew(); }).catch(function () {});
  }
  function autoSync() {
    // Everything saved is fetched again in another language.
    if (load("lang", "en") !== doc.documentElement.lang) { ["menued", "basics", "synced"].forEach(function (k) { keep(k, 0); }); keep("lang", doc.documentElement.lang); }
    getPeople();
    shelve().catch(function () {});
    if (can) worker.then(renew).catch(function () {});
    // What's new is kept even if nothing else was chosen.
    if (can && !Object.keys(rulesNow().packs).length && Date.now() - load("basics", 0) > 2 * 60 * 1000) {
      keep("basics", Date.now()); worker.then(function () { return store.cache("saved"); }).then(basics).catch(function () {});
    }
    if (can && Object.keys(rulesNow().packs).length && Date.now() - load("synced", 0) > 2 * 60 * 1000) sync(function () {}).catch(function () {});
  }

  function amount(n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; }
  // roomFor gives the place to save to, if there is room for so many bytes.
  function roomFor(n) {
    return worker.then(function () {
      // Ask the browser not to clear this out when space runs low.
      if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(function () {});
      return navigator.storage && navigator.storage.estimate ? navigator.storage.estimate() : null;
    }, function () { throw new Error("worker"); }).then(function (e) {
      if (e && n && e.quota - e.usage < n * 1.1) throw new Error("space");
      return store.cache("saved");
    });
  }
  function reason(e) {
    return e && e.message === "worker" ? "Not saved. This browser has not accepted the outpost's certificate. Set up this device, in the menu, explains how."
      : e && (e.message === "space" || e.name === "QuotaExceededError") ? "Not saved. There is not enough room on this device."
      : "Not saved. The outpost may be out of range. Try again closer to it.";
  }
  // The files that a page of an archive links to, such as PDFs. Each is kept
  // by itself, so that nobody has to take a whole shelf for one of them.
  function linked() {
    var seen = {}, out = [];
    each(".prose a[data-size]", function (a) {
      var u = a.pathname;
      if (!seen[u]) { seen[u] = 1; out.push({ url: u, link: a, title: a.textContent.trim() || decodeURIComponent(u.split("/").pop()), size: Number(a.getAttribute("data-size")) || 0 }); }
    });
    return out;
  }
  // The chapters of a book, so that a search on this device looks in them too.
  function partsOf(media) {
    var names = {};
    each(".contents a", function (a) { names[a.pathname] = a.textContent; });
    return media.filter(function (u) { return /^\/book\/\d/.test(u); }).map(function (u) { return { url: u, title: names[u] || "" }; });
  }
  var btn = $("[data-save]"), at = location.pathname + location.search;
  // Copies of pages that cannot work offline were kept by earlier versions.
  if ($("[data-no-save]") && savedList()[at]) store.cache("saved").then(function (c) { return drop(c, at); }).catch(function () {});
  if (btn) {
    var media = mediaOf(doc), plays = !!$("video,audio"), files = linked(), parts = partsOf(media), whole = $("[data-bytes]"), total = 0, say = function (t) { status("[data-save-status]", t); };
    var kept = function () { var s = savedList()[at]; return s && !s.by && media.every(function (u) { return (s.media || []).indexOf(u) >= 0; }) ? s : null; };
    var face = function () {
      var s = kept(); btn.hidden = false;
      if (s) btn.setAttribute("data-kept", ""); else btn.removeAttribute("data-kept");
      btn.textContent = s ? "Remove from this device" : plays ? "Save with video or sound" + (total ? ", " + amount(total) : "") : "Save for offline" + (total ? ", " + amount(total) : "");
    };
    var refresh = function (c, more, bytes) {
      return savePage(c, at).then(function (s) {
        var l = savedList(); l[at] = { title: s.title, bytes: s.bytes + bytes, more: s.more.concat(more), media: more, mediaBytes: bytes, plays: plays, by: "" }; if (parts.length) l[at].parts = parts;
        if (!keep("saved", l)) throw 0;
      });
    };
    face();
    if (kept()) {
      // Browsers may clear their storage, so look before saying it is here.
      Promise.all([at].concat(media).map(function (u) { return store.match(u, { ignoreVary: true }); })).then(function (x) {
        if (!x.every(Boolean)) { var l = savedList(); delete l[at]; keep("saved", l); face(); return; }
        say("Saved on this device.");
        // In range, bring the copy up to date.
        var s = kept(); worker.then(function () { return store.cache("saved"); }).then(function (c) { if (kept()) return refresh(c, s.media || [], s.mediaBytes || 0); }).catch(function () {});
      });
    } else if (whole) { total = Number(whole.getAttribute("data-bytes")) || 0; face(); }
    else if (media.length) Promise.all(media.map(sizeOf)).then(function (n) { total = n.reduce(function (a, b) { return a + b; }, 0); face(); }).catch(function () {});
    btn.onclick = function () {
      btn.disabled = true;
      var work;
      if (kept()) work = store.cache("saved").then(function (c) { return drop(c, at); }).then(function () { say("Removed."); });
      else {
        say("Saving…");
        work = roomFor(total).then(function (c) {
          return saveMedia(c, media, function (n) { say("Saving… " + (total ? Math.min(99, Math.floor(100 * n / total)) + "%" : amount(n))); }).then(function (n) { return refresh(c, media, n); });
        }).then(function () { say(files.some(function (f) { return !savedList()[f.url]; }) ? "Saved on this device, but without the files it links to. Save those with their own buttons." : /^\/(read|library|community)\//.test(at) ? "Saved on this device. Out of range, you will find it in the Library and under Offline." : "Saved on this device. Out of range, you will find it under Offline."); }, function (e) {
          // Do not leave half of it behind.
          store.cache("saved").then(function (c) {
            var used = {}, l = savedList(); Object.keys(l).forEach(function (u) { (l[u].more || []).forEach(function (m) { used[m] = 1; }); });
            media.forEach(function (u) { if (!used[u]) c["delete"](u); });
          }).catch(function () {});
          say(reason(e));
        });
      }
      work.catch(function () { say("That did not work. Try again."); }).then(function () { btn.disabled = false; face(); });
    };
    if (files.length) fileButtons(files, function (c) {
      return kept() ? null : saveMedia(c, media, function () {}).then(function (n) { return refresh(c, media, n); }).then(face);
    });
  }
  function fileButtons(files, savePageToo) {
    var LOT = 200e6, all = null, line = null, stop = null, sure = false;
    function has(f) { return !!savedList()[f.url]; }
    function left() { return files.filter(function (f) { return !has(f); }); }
    function sum(l) { return l.reduce(function (n, f) { return n + f.size; }, 0); }
    function mark(b, on) { if (on) b.setAttribute("data-kept", ""); else b.removeAttribute("data-kept"); }
    function show() {
      files.forEach(function (f) {
        var on = has(f); mark(f.button, on); if (f.busy) return;
        f.button.textContent = on ? "Remove from this device" : "Save" + (f.size ? ", " + amount(f.size) : "");
        f.button.setAttribute("aria-label", (on ? "Remove from this device: " : "Save for offline: ") + f.title);
      });
      if (!all) return;
      var l = left(), n = sum(l); mark(all, !l.length);
      all.textContent = stop ? "Stop" : !l.length ? "Remove all files from this device" : (sure ? "Save them anyway" : l.length === files.length ? "Save all " + files.length + " files" : l.length === 1 ? "Save the other file" : "Save the other " + l.length + " files") + (n ? ", " + amount(n) : "");
    }
    function take(c, f, report, stop) {
      return saveMedia(c, [f.url], report, stop).then(function (n) {
        var l = savedList(); l[f.url] = { title: f.title, bytes: n, more: [], file: true, by: "" };
        if (!keep("saved", l)) return c["delete"](f.url).then(function () { throw new Error("space"); });
      });
    }
    files.forEach(function (f) {
      var b = f.button = doc.createElement("button"), s = doc.createElement("span");
      b.type = "button"; b.className = "file-save"; b.setAttribute("data-file", ""); s.className = "hint"; s.setAttribute("role", "status");
      f.link.parentNode.insertBefore(s, f.link.nextSibling); f.link.parentNode.insertBefore(b, s); f.link.parentNode.insertBefore(doc.createTextNode(" "), b);
      b.onclick = function () {
        f.busy = true; b.disabled = true; s.textContent = "";
        (has(f) ? store.cache("saved").then(function (c) { return drop(c, f.url); }) : roomFor(f.size).then(function (c) {
          b.textContent = "Saving…";
          return take(c, f, function (n) { b.textContent = "Saving… " + (f.size ? Math.min(99, Math.floor(100 * n / f.size)) + "%" : amount(n)); });
        })).catch(function (e) { s.textContent = reason(e); }).then(function () { f.busy = false; b.disabled = false; show(); });
      };
    });
    if (files.length > 1) {
      var p = doc.createElement("p"), first = $(".prose");
      all = doc.createElement("button"); all.type = "button"; all.setAttribute("data-file", ""); line = doc.createElement("span"); line.setAttribute("role", "status");
      p.className = "file-all"; p.appendChild(all); p.appendChild(doc.createTextNode(" ")); p.appendChild(line); first.insertBefore(p, first.firstChild);
      all.onclick = function () {
        if (stop) { stop(); return; }
        var l = left(), n = sum(l), done = 0, got = 0;
        if (!l.length) {
          all.disabled = true;
          store.cache("saved").then(function (c) { return files.reduce(function (p, f) { return p.then(function () { return drop(c, f.url); }); }, Promise.resolve()); })
            .then(function () { line.textContent = "Removed."; }, function () { line.textContent = "That did not work. Try again."; }).then(function () { all.disabled = false; show(); });
          return;
        }
        if (n > LOT && !sure) { sure = true; line.textContent = "That is a lot for a phone. The browser may refuse it, or clear it out later."; show(); return; }
        sure = false;
        var halted = false, cut = window.AbortController ? new AbortController() : null;
        stop = function () { halted = true; if (cut) cut.abort(); };
        line.textContent = "Saving…"; show();
        roomFor(n).then(function (c) {
          return Promise.resolve(savePageToo(c)).then(function () {
            return l.reduce(function (p, f) {
              return p.then(function () {
                if (halted) throw new Error("stopped");
                return take(c, f, function (b) { line.textContent = "Saving file " + (done + 1) + " of " + l.length + (n ? ", " + Math.min(99, Math.floor(100 * (got + b) / n)) + "%" : ""); }, cut);
              }).then(function () { done++; got += f.size; show(); });
            }, Promise.resolve());
          });
        }).then(function () { line.textContent = "All of it is on this device. Out of range, you will find it in the Library and under Offline."; }, function (e) {
          line.textContent = (halted ? "Stopped." : reason(e)) + (done ? " Files saved: " + done + " of " + l.length + "." : "");
        }).then(function () { stop = null; show(); });
      };
    }
    show();
    // Browsers may clear their storage, so look before saying it is here.
    files.filter(has).forEach(function (f) {
      store.match(f.url, { ignoreVary: true }).then(function (x) { if (x) return; var l = savedList(); delete l[f.url]; keep("saved", l); show(); });
    });
  }
  // With an unaccepted certificate nothing can be kept, so show how to accept it.
  worker.catch(function () { if (!navigator.serviceWorker.controller) each("[data-insecure]", function (e) { e.hidden = false; }); });

  // What is kept from the others can be opened out of range, or thrown away.
  function others() {
    var l = load("outposts", {}), ids = Object.keys(l).filter(function (id) { return id !== me; }), ul = $("[data-other-list]");
    ul.textContent = ""; $("[data-others]").hidden = !ids.length;
    ids.sort(function (a, b) { return l[b].seen - l[a].seen; }).forEach(function (id) {
      var n = Object.keys(load("saved", {}, id)).length, w = unsent(id), li = doc.createElement("li"), t = doc.createElement("strong"), p = doc.createElement("p"), row = doc.createElement("p");
      function add(label, go) { var b = doc.createElement("button"); b.type = "button"; b.textContent = label; b.onclick = go; row.appendChild(b); row.appendChild(doc.createTextNode(" ")); }
      li.className = "item"; t.textContent = l[id].name; p.className = "meta";
      p.textContent = "Last visited " + new Date(l[id].seen).toLocaleDateString(LOC) + ". " + (n ? n + (n === 1 ? " page" : " pages") + " saved" : "No pages saved") + (w ? ", " + w + " waiting to be sent there" : "") + ".";
      if (root.getAttribute("data-range") === "out") add("Open what I saved there", function () { tellWorker(id).then(function () { location.href = "/offline"; }); });
      add("Delete it from this device", function () {
        if (!window.confirm("Delete everything this device kept from " + l[id].name + "?" + (w ? " What is waiting to be sent there is lost." : "") + " Your account there stays.")) return;
        var gone = []; for (var i = 0; i < localStorage.length; i++) if (localStorage.key(i).indexOf(id + ":") === 0) gone.push(localStorage.key(i));
        gone.forEach(function (k) { localStorage.removeItem(k); });
        var m = load("outposts", {}); delete m[id]; keep("outposts", m); if (load("moved", null) === id) keep("moved", null);
        Promise.all(["saved", "maps", "state"].map(function (k) { return caches["delete"](shelfOf(k, id)); })).then(others);
      });
      li.appendChild(t); li.appendChild(p); li.appendChild(row); ul.appendChild(li);
    });
    var hint = $("[data-out-of-range]"); if (hint) hint.hidden = root.getAttribute("data-range") !== "out";
  }
  window.addEventListener("outpost-range", function () { if ($("[data-others]")) others(); });

  if ($("[data-app]")) {
    each("[data-app]", function (e) { e.hidden = false; });
    others();
    var el = function (tag, text, props) { var e = doc.createElement(tag); if (text) e.textContent = text; for (var k in props || {}) e[k] = props[k]; return e; };
    var size = function (n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; };
    // The saved pages of the library know the names of what is in them.
    var shelf = store.cache("saved").then(function (c) { return c.keys(); }).then(function (l) {
      return Promise.all(l.filter(function (k) { return /^\/(library|shelf\/[\w-]+)$/.test(new URL(k.url).pathname); }).map(function (k) { return store.match(k).then(function (r) { return r.text(); }); }));
    }).then(function (pages) {
      var names = {};
      pages.forEach(function (t) {
        var d = new DOMParser().parseFromString(t, "text/html"), h = d.querySelector("h1");
        Array.prototype.forEach.call(d.querySelectorAll("main .item>a[href]"), function (a) { var u = a.getAttribute("href"), s = a.querySelector("strong"); if (!names[u] || names[u] === "Library") names[u] = /^\/read\//.test(u) ? (s || a).textContent : h ? h.textContent : ""; });
      });
      each(".top nav a", function (a) { var u = a.getAttribute("href"); if (!names[u]) names[u] = a.textContent; });
      return names;
    }).catch(function () { return {}; });
    var groupOf = function (u, names, e) {
      if (e && e.group) { var of = { "Board": ["board", 4], "Community pages": ["community", 3], "Places on the map": ["maps", 5] }[e.group] || ["c-" + e.group.replace(/\W/g, ""), 6]; return { id: of[0], name: e.group, rank: of[1] }; }
      var p = u.split("/"), top = "/" + p[1] + "/" + p[2];
      if (p[1] === "read" || p[1] === "zim") return { id: p[2], name: names["/read/" + p[2] + "/"] || decodeURIComponent(p[2]).replace(/_/g, " "), rank: 1 };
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
      if ((e.media || []).length && e.plays !== false) info.push("with video or sound");
      if (e.file) info.push(size(e.bytes || 0));
      if (editing && !e.file) info.push(size(e.bytes || 0));
      if (editing) info.push(e.parcel ? "you carry this" : e.by ? "synced" : "saved by you");
      if (info.length) li.appendChild(el("p", info.join(", "), { className: "meta" }));
      if (editing) {
        var b = el("button", "Delete", { type: "button" });
        b.setAttribute("aria-label", "Delete " + e.title);
        b.onclick = function () { store.cache("saved").then(function (c) { return drop(c, u); }).then(function () { return e.parcel ? (window.Carry ? Promise.resolve() : script("carry.js")).then(function () { return Carry.forget(e.ids); }).then(function () { return shelve(true); }) : null; }).then(list, list); };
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
          var g = groupOf(u, names, idx[u]); sum += idx[u].bytes || 0;
          (groups[g.id] = groups[g.id] || { name: g.name, rank: g.rank, urls: [] }).urls.push(u);
          if (!idx[u].by && !idx[u].parcel) mine.push(u);
        });
        function put(id, name, l) {
          var d = el("details", "", { id: "in-" + id, className: "saved-group", open: !!opened["in-" + id] || urls.length <= 30 || id === "you" }), s = el("summary", name + " "), ul = el("ul", "", { className: "list" });
          s.appendChild(el("span", String(l.length), { className: "hint" })); d.appendChild(s);
          l.sort(function (a, b) { return idx[a].title.localeCompare(idx[b].title); }).forEach(function (u) { ul.appendChild(row(u, idx[u], id === "you" ? groupOf(u, names, idx[u]).name : "")); });
          d.appendChild(ul); out.appendChild(d);
        }
        // What was picked by hand is easily lost among what was synced.
        if (mine.length && mine.length < urls.length) put("you", "Saved by you", mine);
        Object.keys(groups).sort(function (a, b) { return groups[a].rank - groups[b].rank || groups[a].name.localeCompare(groups[b].name); }).forEach(function (g) { put(g, groups[g].name, groups[g].urls); });
        status("[data-saved-total]", urls.length ? urls.length + (urls.some(function (u) { return idx[u].file; }) ? (urls.length === 1 ? " file, " : " pages and files, ") : urls.length === 1 ? " page, " : " pages, ") + size(sum) + (when ? ". Last synced " + new Date(when).toLocaleString(LOC) + "." : ".") : "Nothing saved yet. Press “Save for offline” at the bottom of a page, or choose collections to keep below.");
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
        function add(u, snippet) { n++; hits.appendChild(row(u, idx[u], groupOf(u, names, idx[u]).name + (idx[u].parcel ? ", you carry this" : ""), snippet)); }
        function told(done) { status("[data-found-status]", (n ? n + (n === 1 ? " page" : " pages") + " found" : done ? "Nothing on this device matches" : "Looking") + (done ? "." : "…")); }
        urls.forEach(function (u) {
          if (all(idx[u].title)) add(u); else rest.push(u);
          (idx[u].parts || []).forEach(function (p) { rest.push(p.url); idx[p.url] = { title: (p.title ? p.title + " – " : "") + idx[u].title, by: "", group: "" }; });
        });
        told(false);
        function next() {
          var u = rest.shift();
          if (!u || mineTurn !== turn) return Promise.resolve();
          if (idx[u].file) return next(); // only its name can be searched
          return store.match(u, { ignoreVary: true }).then(function (r) { return r ? r.text() : ""; }).then(function (h) {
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
    list().then(aim); if (shelving) shelving.then(list, list);
    var rules = rulesNow(), box = $("[data-rules]");
    var keepRules = function () {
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
      box.addEventListener("change", keepRules);
    }).catch(function () { $("[data-packs]").textContent = "This cannot be changed or synced out of range."; $("[data-sync]").disabled = true; });
    $("[data-sync]").onclick = function () {
      keepRules();
      if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
      sync(function (t) { status("[data-sync-status]", t); }).then(list)
        .catch(function () { status("[data-sync-status]", "Could not sync. The outpost may be out of range, or this browser may not allow it. The downloads still work."); });
    };
  }
})();

/* Menus close like any other menu, also those that were added later. */
(function () {
  "use strict";
  var doc = document, MENUS = "details.more,details.who,details.dots,details.pick";
  function each(s, f) { Array.prototype.forEach.call(doc.querySelectorAll(s), f); }
  function shut(but) { each(MENUS, function (m) { if (m.open && !(but && m.contains(but))) m.open = false; }); }
  doc.addEventListener("click", function (e) { shut(e.target); });
  doc.addEventListener("focusin", function (e) { shut(e.target); });
  doc.addEventListener("keydown", function (e) {
    if (e.key !== "Escape") return;
    each(MENUS, function (m) { if (m.open) { m.open = false; m.querySelector("summary").focus(); } });
  });

  // Links to a writing box open it.
  function open() {
    var id = location.hash.slice(1), at = id && doc.getElementById(id);
    if (at && at.className === "compose") {
      at.open = true; at.scrollIntoView();
      var t = at.querySelector("input[name=title],textarea"); if (t) t.focus({ preventScroll: true });
    } else if (!at && /^[0-9a-f]{20}$/.test(id) && /^\/board\/[0-9a-f]{20}$/.test(location.pathname) && location.search.indexOf("at=") < 0) {
      location.replace(location.pathname + "?at=" + id + "#" + id); // a reply on a later page
    }
  }
  // The browser moves the focus itself when it follows a link, so go after it.
  function soon() { setTimeout(open, 50); }
  if (doc.readyState === "complete") soon(); else window.addEventListener("load", soon);
  window.addEventListener("hashchange", soon);

  // Reactions change in place. Without this the form reloads the page.
  doc.addEventListener("submit", function (e) {
    var f = e.target, b = e.submitter, box = f.parentNode;
    if (!b || f.getAttribute("action") !== "/react" || !window.fetch || !window.URLSearchParams) return;
    e.preventDefault();
    if (box.getAttribute("aria-busy")) return;
    box.setAttribute("aria-busy", "true");
    var d = new URLSearchParams(), kind = b.value;
    d.set("target", f.elements.target.value); d.set("back", f.elements.back.value); d.set("kind", kind);
    fetch("/react", { method: "POST", body: d, headers: { "X-Part": "1" }, credentials: "same-origin" }).then(function (r) {
      if (r.status === 403) { location.href = "/account?back=" + encodeURIComponent(location.pathname); return; } // only for members here
      return r.text().then(function (t) {
        if (!r.ok) { say(box, r.status === 429 ? t : "That did not work. Load the page again."); return; }
        var x = doc.createElement("div"); x.innerHTML = t; x = x.firstChild;
        box.parentNode.replaceChild(x, box);
        var again = x.querySelector("button.act[value=" + kind + "]") || x.querySelector("summary"); if (again) again.focus();
      });
    }).catch(function () { say(box, "The outpost is out of range, so this was not counted."); });
  });
  function say(box, t) {
    box.removeAttribute("aria-busy");
    var p = box.querySelector("[role=status]");
    if (!p) { p = doc.createElement("span"); p.setAttribute("role", "status"); p.className = "hint"; box.appendChild(p); }
    p.textContent = t;
  }
})();

/* Settings of a small computer that runs an outpost. */
(function () {
  "use strict";
  var doc = document;
  function each(s, f, at) { Array.prototype.forEach.call((at || doc).querySelectorAll(s), f); }
  var here = "";
  try { here = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) { /* the outpost keeps its own */ }
  each("[data-zone]", function (i) { if (here) i.value = here; });

  // Only ask for what belongs to the choice above.
  each("form[data-net]", function (f) {
    function pick() {
      var on = f.querySelector("input[name=mode]:checked"), v = on ? on.value : "";
      each("[data-when]", function (d) { d.hidden = d.getAttribute("data-when").split(" ").indexOf(v) < 0; }, f);
    }
    f.addEventListener("change", pick); pick();
    each("input[data-show]", function (i) {
      if (i.value.charAt(0) === "\u2022") return; // dots stand for a password that only the outpost knows
      var b = doc.createElement("button"); b.type = "button"; b.className = "quiet"; b.textContent = "Show the password";
      b.onclick = function () { var see = i.type === "password"; i.type = see ? "text" : "password"; b.textContent = see ? "Hide the password" : "Show the password"; };
      i.parentNode.parentNode.insertBefore(b, i.parentNode.nextSibling);
    }, f);
    // Country names in the language of the page.
    var c = f.elements.country;
    if (c && doc.documentElement.lang !== "en" && window.Intl && Intl.DisplayNames) try {
      var names = new Intl.DisplayNames([doc.documentElement.lang], { type: "region" });
      each("option", function (o) { if (o.value) o.textContent = names.of(o.value); }, c);
    } catch (e) { /* English is fine */ }
  });

  // One button takes the time from this device.
  each("form[data-clock]", function (f) {
    f.querySelector("[data-clock-hand]").hidden = true;
    var go = f.querySelector("[data-clock-go]"), now = new Date();
    go.textContent = "Use the time of this device";
    var p = doc.createElement("p"); p.textContent = "This device says that it is " + now.toLocaleString(doc.documentElement.lang || undefined) + (here ? ", in " + here : "") + ".";
    f.insertBefore(p, go);
    f.addEventListener("submit", function () { f.elements.time.value = Date.now(); });
  });
})();
