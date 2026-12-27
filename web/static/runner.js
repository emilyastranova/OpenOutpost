/* Carries news without being asked, for people who chose that. When an outpost
   answers, it hands over what this device has from others and picks up what is
   new there.

   The work is done in round.html, a page without anything on it that sits in a
   hidden frame. Only that page may talk to other addresses. The rest of this
   file is for the choices on the Runner page. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document, GAP = 60000, REST = 15 * 60000;
  function load(k, d) { try { return JSON.parse(localStorage.getItem(k)) || d; } catch (e) { return d; } }
  function keep(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch (e) {} }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }
  function choices() { var c = load("runner", {}); c.places = c.places || []; return c; }

  // --- The round -----------------------------------------------------------------
  if (doc.documentElement.hasAttribute("data-round")) {
    if (window.parent === window || !window.Carry) return;
    var tell = function (m) { window.parent.postMessage({ round: m }, location.origin); };
    var get = function (u, o, s) {
      var c = window.AbortController ? new AbortController() : null, t = setTimeout(function () { if (c) c.abort(); }, s * 1000);
      o = o || {}; o.credentials = "omit"; o.cache = "no-store"; if (c) o.signal = c.signal;
      // The whole answer has to arrive in time, not just its beginning.
      return fetch(u, o).then(function (r) { return r.blob().then(function (b) { if (!r.ok) { var e = new Error("it answered with " + r.status); e.status = r.status; throw e; } return b; }); }).then(function (b) { clearTimeout(t); return b; }, function (e) { clearTimeout(t); throw e; });
    };
    var json = function (b) { return new Response(b).text().then(JSON.parse); };
    var note = function (code, o) { var s = load("runner-seen", {}); s[code] = s[code] || {}; Object.keys(o).forEach(function (k) { s[code][k] = o[k]; }); keep("runner-seen", s); };
    // give hands over what came from elsewhere since the last time.
    var give = function (at, code, key, seen, c, home, name) {
      var now = Date.now();
      return Promise.all([Carry.all("items"), home ? [] : Carry.notes()]).then(function (x) {
        function due(i) { return i.key !== key && i.ok !== false && i.got > (seen.gave || 0); }
        // What people wrote themselves on this device is for their own outpost.
        // What others gave them to pass on goes to any. At home the app sends it.
        var notes = x[1].filter(function (n) { return !n.mine && Carry.shareable(n) && (seen.notes || []).indexOf(n.ref + n.changed) < 0; }), items = x[0].filter(due);
        if (!notes.length && !items.some(function (i) { return i.type !== "person"; })) return 0;
        tell({ at: name, gives: true });
        return Carry.makeParcel({ pick: due, notes: notes.length ? notes.map(function (n) { return n.ref; }) : false }).then(function (p) {
          // As plain text it needs no permission from the other address first.
          return get(at + "/api/v1/parcels" + (c.name ? "?runner=" + encodeURIComponent(c.name) : ""), { method: "POST", body: new Blob([p.blob], { type: "text/plain" }) }, 600).then(json);
        }).then(function (r) {
          var kept = (r.posted || []).filter(function (y) { return y.error; }).map(function (y) { return y.ref; });
          note(code, { gave: now, notes: (seen.notes || []).concat(notes.filter(function (n) { return kept.indexOf(n.ref) < 0; }).map(function (n) { return n.ref + n.changed; })).slice(-500) });
          return (r.added || 0) + (r.updated || 0) + (r.withdrawn || 0) + (r.waiting || 0) + (r.posted || []).filter(function (y) { return !y.error && !y.known; }).length;
        });
      });
    };
    var take = function (at, seen, a, c) {
      if (seen.cursor === a.cursor && Date.now() - (seen.took || 0) < REST) return Promise.resolve(0);
      var since = seen.cursor && seen.cursor <= a.cursor && !!seen.pictures === !!c.pictures ? seen.cursor : 0;
      if (seen.cursor !== a.cursor) tell({ at: a.name });
      return get(at + "/api/v1/parcel?since=" + since + (c.pictures ? "&pictures=1" : ""), {}, 1800).then(Carry.openParcel).then(function (p) {
        if (p.key !== a.key) throw new Error("the parcel is from another outpost");
        return Carry.keepParcel(p).then(function (n) { note(a.code, { cursor: p.manifest.through, took: Date.now(), pictures: !!c.pictures }); return n; });
      });
    };
    var visit = function (place, done, c) {
      var at = place.url;
      return get(at + "/api/v1/status", {}, 8).then(json).then(function (a) {
        if (a.software !== "openoutpost" || !a.key || Carry.code(a.key) !== a.code || place.code && place.code !== a.code || done[a.code]) return null;
        done[a.code] = 1;
        var seen = load("runner-seen", {})[a.code] || {}, out = { name: a.name, gave: 0, got: 0, away: !!at };
        note(a.code, { name: a.name, url: at, at: Date.now(), error: "" });
        return give(at, a.code, a.key, seen, c, !at, a.name).then(function (n) { out.gave = n; return take(at, seen, a, c); }).then(function (n) {
          out.got = n; if (out.gave || n) note(a.code, { last: out, moved: Date.now() }); return out;
        }).catch(function (e) { if (e && e.name === "AbortError") e = new Error("it took too long"); var why = e && e.name === "QuotaExceededError" ? "there is no room left on this device" : e && e.name === "TypeError" ? "the connection was lost" : e && e.message || "unknown problem"; note(a.code, { error: why }); failed.push({ name: a.name, error: why }); return out.gave ? out : null; });
      }, function () { return null; }); // out of range
    };
    var busy = false, asked = false, failed = [];
    // A page that is left in the middle lets the next one go on at once.
    window.addEventListener("pagehide", function () { if (busy) keep("runner-at", 0); });
    var round = function (now) {
      var c = choices(), list = [{ url: "" }], done = {}, moved = [];
      asked = asked || now;
      if (busy || !now && (!c.on || Date.now() - load("runner-at", 0) < GAP)) return;
      busy = true; failed = []; tell({ start: true }); keep("runner-at", Date.now()); // other tabs keep quiet
      // The outpost here knows the addresses of those that its operator trusts.
      get("/api/v1/outposts", {}, 8).then(json).then(function (a) { var l = a.outposts.filter(function (o) { return o.trusted && o.address; }).map(function (o) { return { url: o.address, code: o.code, name: o.name }; }); if (l.length) keep("runner-known", l); }).catch(function () {}).then(function () {
        load("runner-known", []).forEach(function (p) { list.push(p); });
        c.places.forEach(function (u) { list.push({ url: u }); });
        return list.filter(function (p) { return p.url !== location.origin; }).reduce(function (before, p) {
          return before.then(function () { return visit(p, done, c); }).then(function (o) { if (o && (o.gave || o.got)) moved.push(o); });
        }, Promise.resolve());
      }).then(function () {
        // What the others gave is news at the outpost of this app as well.
        if (!moved.some(function (o) { return o.away && o.got; })) return;
        return visit(list[0], {}, c).then(function (o) { if (o && (o.gave || o.got)) moved.push(o); });
      }).catch(function () {}).then(function () { now = asked; busy = asked = false; keep("runner-at", Date.now()); tell({ done: true, now: now, moved: moved, failed: failed, met: Object.keys(done).length }); });
    };
    window.addEventListener("message", function (e) { if (e.origin === location.origin && e.source === window.parent && e.data && e.data.go) round(e.data.now); });
    tell({ ready: true });
    return;
  }

  // --- The choices ---------------------------------------------------------------
  var box = doc.querySelector("[data-runner]"), app = window.outpost;
  if (!box || !app || !app.round || !window.indexedDB || !window.TextDecoder || !Blob.prototype.arrayBuffer) return;
  function part(n) { return box.querySelector("[data-runner-" + n + "]"); }
  var form = part("form"), state = part("state"), met = part("met"), places = part("places"), more = part("more"), go = part("now"), said = part("said"), add = part("add"), going = false;
  function el(tag, text, cls) { var x = doc.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  function things(n) { return n + (n === 1 ? " thing" : " things"); }
  function ago(t) { var m = Math.round((Date.now() - t) / 60000); return m < 1 ? "just now" : m < 60 ? many(m, "minute", "minutes") + " ago" : new Date(t).toLocaleString(LOC, { dateStyle: "medium", timeStyle: "short" }); }
  function draw() {
    var c = choices(), seen = load("runner-seen", {}), codes = Object.keys(seen).sort(function (a, b) { return seen[b].at - seen[a].at; });
    form.on.checked = !!c.on; more.pictures.checked = c.pictures !== false;
    state.textContent = c.on ? "On. It syncs with outposts in range while this app is open." : "Off. You can still sync by hand.";
    go.disabled = going; go.textContent = going ? "Syncing" : "Sync now";
    if (doc.activeElement !== more.runner) more.runner.value = c.name === undefined ? load("field.author", "") : c.name;
    met.textContent = ""; places.textContent = "";
    codes.forEach(function (k) {
      var s = seen[k], li = el("li", "", "item"), l = s.last;
      li.appendChild(el("strong", s.name));
      li.appendChild(el("p", "In range " + ago(s.at) + "." + (s.error ? " That did not work: " + s.error + "." : l ? " Last delivery " + ago(s.moved) + ": " + [l.gave ? "handed over " + things(l.gave) : "", l.got ? "picked up " + things(l.got) : ""].filter(Boolean).join(", ") + "." : " Nothing new yet."), "meta"));
      met.appendChild(li);
    });
    load("runner-known", []).forEach(function (p) { if (!seen[p.code]) { var li = el("li", "", "item"); li.appendChild(el("strong", p.name)); li.appendChild(el("p", "Not in range yet. " + p.url, "meta")); met.appendChild(li); } });
    c.places.forEach(function (u) {
      var li = el("li", "", "item"), b = el("button", "Remove", "quiet"), here = codes.filter(function (k) { return seen[k].url === u; })[0];
      li.appendChild(el("span", u + " ")); if (!here) li.appendChild(el("p", "No answer yet. If you are next to it, open that address once in this browser. It may ask you to accept a certificate.", "hint"));
      b.type = "button"; b.setAttribute("aria-label", "Remove " + u); b.onclick = function () { var x = choices(); x.places = x.places.filter(function (y) { return y !== u; }); keep("runner", x); draw(); };
      li.appendChild(b); places.appendChild(li);
    });
  }
  function save() {
    var c = choices(); c.on = form.on.checked; c.pictures = more.pictures.checked; c.name = more.runner.value.trim();
    keep("runner", c); app.sign(); draw(); return c;
  }
  function start() { said.textContent = ""; going = true; draw(); app.round(true); }
  form.onsubmit = more.onsubmit = function (e) { e.preventDefault(); };
  form.on.onchange = function () { var c = save(); if (c.on) { if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(function () {}); start(); } };
  more.pictures.onchange = more.runner.onchange = save;
  go.onclick = start;
  add.onsubmit = function (e) {
    e.preventDefault();
    var t = add.address.value.trim(), u, c = choices();
    try { u = new URL(/^https?:\/\//i.test(t) ? t : location.protocol + "//" + t); } catch (x) { said.textContent = "That is not an address. It looks like birch-landing-x7k2.local:8443."; return; }
    if (location.protocol === "https:" && u.protocol === "http:") { said.textContent = "You opened this app by its secure address, so it can only reach secure ones. Use the address that starts with https://."; return; }
    if (u.origin === location.origin) { said.textContent = "That is the address you are using now. It is always included."; return; }
    if (c.places.indexOf(u.origin) < 0) c.places.push(u.origin);
    keep("runner", c); add.reset(); draw(); start();
  };
  window.addEventListener("outpost-round", function () { going = false; draw(); });
  window.addEventListener("storage", function (e) { if (/^runner/.test(e.key || "")) draw(); });
  box.hidden = false; draw();
})();
