/* Serves saved pages when the outpost is out of range. Pages are only stored
   when someone asks for them, so nothing private is kept by accident. */
var SHELL = "shell-__VERSION__", V = "?v=__VERSION__", LANG = V.split("-").slice(1, -1).join("-") || "en";
var FILES = ["/static/style.css" + V, "/static/live.js" + V, "/static/eink.css" + V, "/static/app.js" + V, "/static/news.js" + V, "/static/carry.js" + V, "/static/shelf.js" + V, "/static/carryread.js" + V, "/static/runner.js" + V, "/static/round.html" + V, "/static/leaf.js" + V, "/static/write.js" + V, "/static/map.js" + V, "/static/mapprint.js" + V, "/static/maproute.js" + V, "/static/icon.svg", "/static/icon-192.png"];

// Several outposts can have this address. What is saved from each is kept
// apart, and "here" is the one that answered last, or that someone chose.
var known = null;
function who() {
  return known || (known = caches.open("outposts").then(function (c) {
    return Promise.all(["/local/here", "/local/first"].map(function (k) { return c.match(k).then(function (r) { return r ? r.text() : ""; }); }));
  }).then(function (x) { return { here: x[0], first: x[1] }; }));
}
function name(kind, id, w) { return !id || id === w.first ? kind : kind + "-" + id; }
function shelf(kind) { return who().then(function (w) { return caches.open(name(kind, w.here, w)); }); }
function kept(r) {
  return shelf("saved").then(function (c) { return c.match(r, { ignoreVary: true }); }).then(function (hit) {
    return hit || caches.open(SHELL).then(function (c) { return c.match(r, { ignoreVary: true }); });
  });
}
// Pictures that someone carries are kept with the parcels, not with the pages.
function carried(path) {
  var m = /^\/(images|faces)\/([\w-]+\.(?:jpg|png))$/.exec(path);
  if (!m || !self.indexedDB) return Promise.resolve(null);
  return new Promise(function (ok) {
    var r = indexedDB.open("carry"), none = false;
    r.onupgradeneeded = function () { none = true; r.transaction.abort(); }; // there is nothing yet
    r.onerror = function () { ok(null); };
    r.onsuccess = function () {
      var d = r.result, q;
      if (none || !d.objectStoreNames.contains("pictures")) { d.close(); ok(null); return; }
      q = d.transaction("pictures").objectStore("pictures").get((m[1] === "faces" ? "faces/" : "pictures/") + m[2]);
      q.onsuccess = q.onerror = function () { d.close(); ok(q.result ? new Response(q.result, { headers: { "Content-Type": /png$/.test(m[2]) ? "image/png" : "image/jpeg" } }) : null); };
    };
  });
}
var hung = 0; // when the network last kept someone waiting
// A page says which outpost it is from.
function note(r) {
  var id = r.headers.get("X-Outpost");
  if (!id) return Promise.resolve(r);
  return who().then(function (w) {
    if (w.here === id) return r;
    known = Promise.resolve({ here: id, first: w.first });
    return caches.open("outposts").then(function (c) { return c.put("/local/here", new Response(id)); }).then(function () { return r; }, function () { return r; });
  });
}
self.addEventListener("message", function () { known = null; });

self.addEventListener("install", function (e) {
  e.waitUntil(caches.open(SHELL).then(function (c) {
    return Promise.all([c.addAll(FILES), fetch("/offline", { credentials: "omit", headers: { "X-Lang": LANG } }).then(function (r) {
      // The page may use the outpost's own colours and seal.
      return r.clone().text().then(function (t) {
        var extra = t.match(/\/static\/brand\.css\?v=\w+|\/branding\/[\w.-]+/g) || [];
        return who().then(function (w) { return caches.open(name("saved", r.headers.get("X-Outpost"), w)); }).then(function (s) {
          return Promise.all([s.put("/offline", r)].concat(extra.concat("/manifest.webmanifest").map(function (u) { return s.add(u).catch(function () {}); })));
        });
      });
    })]);
  }).then(function () { return self.skipWaiting(); }));
});

self.addEventListener("activate", function (e) {
  e.waitUntil(caches.keys().then(function (ks) {
    return Promise.all(ks.map(function (k) { if (k !== SHELL && !/^(outposts|(saved|maps|state)(-\w+)?)$/.test(k)) return caches.delete(k); }));
  }).then(function () { return self.clients.claim(); }));
});

self.addEventListener("fetch", function (e) {
  var r = e.request, u = new URL(r.url);
  if (r.method !== "GET" || u.pathname === "/carry/parcel" || u.pathname.indexOf("/maps/tiles/") === 0 || u.pathname.indexOf("/maps/pack/") === 0 || u.origin !== location.origin || u.pathname.indexOf("/api/") === 0) return;
  if (r.headers.has("range")) { // video and sound, asked for piece by piece
    e.respondWith(kept(u.pathname + u.search).then(function (hit) { return hit ? piece(hit, r.headers.get("range")) : fetch(r); }));
    return;
  }
  if (u.pathname.indexOf("/static/") === 0) {
    // Pages saved before an update ask for older versions of these files.
    e.respondWith(caches.match(r).then(function (hit) {
      return hit || fetch(r).catch(function () { return caches.match(r, { ignoreSearch: true }); }).then(function (x) { return x || Response.error(); });
    }));
    return;
  }
  e.respondWith(kept(r).then(function (hit) {
    var net = r.mode === "navigate" ? fetch(r).then(note) : fetch(r);
    if (!hit) {
      return net.then(function (x) {
        return x.status === 404 ? carried(u.pathname).then(function (p) { return p || x; }) : x;
      }, function () {
        return carried(u.pathname).then(function (p) { if (p) return p; throw 0; });
      }).catch(function () {
        return r.mode === "navigate" ? kept("/offline").then(function (x) { return x || Response.error(); }) : Response.error();
      });
    }
    // At the edge of range requests hang, so do not wait long for a page we
    // have. Its pictures and scripts then need not wait all over again.
    var wait = r.mode !== "navigate" && Date.now() - hung < 20000 ? 0 : 4000, came = false;
    return Promise.race([
      net.then(function (x) {
        came = true; if (r.mode === "navigate") hung = 0;
        return x.status === 404 && hit.headers.get("X-Carried") ? hit : x; // carried here, and not handed over yet
      }, function () { came = true; return hit; }),
      new Promise(function (ok) { setTimeout(function () { if (!came && wait) hung = Date.now(); ok(hit); }, wait); })
    ]);
  }));
});

function piece(whole, range) {
  return whole.blob().then(function (b) {
    var m = /^bytes=(\d*)-(\d*)$/.exec(range), size = b.size, from, to;
    if (!m || (!m[1] && !m[2])) return new Response(b, { headers: whole.headers });
    from = m[1] ? Number(m[1]) : Math.max(0, size - Number(m[2])); to = m[1] && m[2] ? Math.min(Number(m[2]), size - 1) : size - 1;
    if (from >= size || from > to) return new Response("", { status: 416, headers: { "Content-Range": "bytes */" + size } });
    return new Response(b.slice(from, to + 1), { status: 206, headers: { "Content-Type": whole.headers.get("Content-Type") || "application/octet-stream", "Content-Length": String(to - from + 1), "Content-Range": "bytes " + from + "-" + to + "/" + size, "Accept-Ranges": "bytes" } });
  });
}

// Some browsers wake an installed app now and then while there is a network.
self.addEventListener("periodicsync", function (e) { if (e.tag === "news") e.waitUntil(lookForNews()); });
function lookForNews() {
  // Reminders count wherever they were set. News is only from the outpost here.
  return caches.keys().then(function (ks) {
    return Promise.all(ks.filter(function (k) { return /^state(-|$)/.test(k); }).map(function (k) {
      return caches.open(k).then(function (c) { return remind(c); });
    }));
  }).then(function () { return fetch("/api/v1/news"); }).then(function (r) {
    if (!r.ok) throw 0;
    return Promise.all([r.json(), note(r).then(function () { return shelf("state"); })]);
  }).then(function (x) {
    var c = x[1];
    return read(c).then(function (s) {
      if (!s.state.read) return;
      var fresh = x[0].items.filter(function (n) { return !n.mine && s.state.read[n.key] !== n.version && s.told[n.key] !== n.version; }), h = { "X-Lang": LANG };
      if (s.state.hide) h["X-Hide"] = s.state.hide;
      if (!fresh.length) return;
      fresh.forEach(function (n) { s.told[n.key] = n.version; });
      var you = fresh.filter(function (n) { return n.you; })[0], rest = fresh.length - 1;
      return Promise.all([
        fetch("/new", { credentials: "omit", headers: h }).then(function (r) { if (r.ok) return shelf("saved").then(function (a) { return a.put("/new", r); }); }),
        you ? self.registration.showNotification(you.title, { body: rest ? "And " + rest + (rest === 1 ? " other new thing" : " other new things") : "", tag: "news", icon: "/static/icon-192.png", data: { url: rest ? "/new" : you.url } }) :
          self.registration.showNotification(fresh.length + (fresh.length === 1 ? " new thing" : " new things"), { body: fresh.slice(0, 3).map(function (n) { return n.title; }).join("\n"), tag: "news", icon: "/static/icon-192.png", data: { url: "/new" } }),
        c.put("/local/told", new Response(JSON.stringify(s.told)))
      ]);
    });
  }).catch(function () {});
}
function read(c) {
  function get(k) { return c.match(k).then(function (r) { return r ? r.json() : null; }); }
  return Promise.all([get("/local/state"), get("/local/told")]).then(function (x) { return { state: x[0] || {}, told: x[1] || {} }; });
}
function remind(c) {
  return read(c).then(function (s) {
    var now = Date.now();
    // The next look may be half a day away, so reminders come early.
    var due = (s.state.reminders || []).filter(function (r) { return !r.told && !s.told[r.url + r.at] && r.at > now && r.at - Math.max(r.lead * 60000, 14 * 3600000) < now; });
    if (!due.length) return;
    return Promise.all(due.map(function (r) {
      s.told[r.url + r.at] = 1;
      return self.registration.showNotification(r.title, { body: new Date(r.at).toLocaleString(LANG === "en" ? undefined : LANG) + (r.place ? ", " + r.place : ""), tag: r.url, icon: "/static/icon-192.png", data: { url: r.url } });
    })).then(function () { return c.put("/local/told", new Response(JSON.stringify(s.told))); });
  });
}
self.addEventListener("notificationclick", function (e) {
  e.notification.close();
  var to = (e.notification.data || {}).url || "/new";
  e.waitUntil(self.clients.matchAll({ type: "window" }).then(function (l) {
    if (l[0] && l[0].navigate) return l[0].navigate(to).then(function (c) { return c.focus(); });
    return self.clients.openWindow(to);
  }));
});
