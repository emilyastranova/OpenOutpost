/* Serves saved pages when the outpost is out of range. Pages are only stored
   when someone asks for them, so nothing private is kept by accident. */
var SHELL = "shell-__VERSION__", V = "?v=__VERSION__";
var FILES = ["/static/style.css" + V, "/static/eink.css" + V, "/static/app.js" + V, "/static/carry.js" + V, "/static/map.js" + V, "/static/icon.svg", "/static/icon-192.png", "/manifest.webmanifest"];

self.addEventListener("install", function (e) {
  e.waitUntil(caches.open(SHELL).then(function (c) {
    return Promise.all([c.addAll(FILES), fetch("/offline", { credentials: "omit" }).then(function (r) {
      // The page may use the outpost's own colours and seal.
      return r.clone().text().then(function (t) {
        var extra = t.match(/\/static\/brand\.css\?v=\w+|\/branding\/[\w.-]+/g) || [];
        return Promise.all([c.put("/offline", r)].concat(extra.map(function (u) { return c.add(u).catch(function () {}); })));
      });
    })]);
  }).then(function () { return self.skipWaiting(); }));
});

self.addEventListener("activate", function (e) {
  e.waitUntil(caches.keys().then(function (ks) {
    return Promise.all(ks.map(function (k) { if (k !== SHELL && k !== "saved" && k !== "carry" && k !== "maps") return caches.delete(k); }));
  }).then(function () { return self.clients.claim(); }));
});

self.addEventListener("fetch", function (e) {
  var r = e.request, u = new URL(r.url);
  if (r.method !== "GET" || u.pathname === "/carry/parcel" || u.pathname.indexOf("/maps/tiles/") === 0 || u.pathname.indexOf("/maps/pack/") === 0 || u.origin !== location.origin || u.pathname.indexOf("/api/") === 0 || r.headers.has("range")) return;
  if (u.pathname.indexOf("/static/") === 0) {
    // Pages saved before an update ask for older versions of these files.
    e.respondWith(caches.match(r).then(function (hit) {
      return hit || fetch(r).catch(function () { return caches.match(r, { ignoreSearch: true }); }).then(function (x) { return x || Response.error(); });
    }));
    return;
  }
  e.respondWith(caches.match(r, { ignoreVary: true }).then(function (hit) {
    var net = fetch(r);
    if (!hit) {
      return net.catch(function () {
        return r.mode === "navigate" ? caches.match("/offline").then(function (x) { return x || Response.error(); }) : Response.error();
      });
    }
    // At the edge of range requests hang, so do not wait long for a page we have.
    return Promise.race([
      net.catch(function () { return hit; }),
      new Promise(function (ok) { setTimeout(function () { ok(hit); }, 4000); })
    ]);
  }));
});
