/* Draws street maps on a canvas, from vector tiles in the Protomaps layout.
   Tiles come from the outpost, or from a map saved on this device. */
(function () {
  "use strict";
  var doc = document, box = doc.querySelector("[data-map]");
  if (!box || !window.fetch || !window.Path2D || !window.Promise) return;
  function $(s) { return doc.querySelector(s); }
  function load(k, d) { try { return JSON.parse(localStorage.getItem(k)) || d; } catch (e) { return d; } }
  function keep(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch (e) {} }
  function el(tag, text, props) { var e = doc.createElement(tag); if (text) e.textContent = text; for (var k in props || {}) e[k] = props[k]; return e; }
  box.hidden = false;
  var canvas = box.querySelector("canvas"), ctx = canvas.getContext("2d"), marks = $("[data-map-marks]"), picked = $("[data-map-picked]");
  var maps = JSON.parse(box.getAttribute("data-maps") || "[]"), map = null, held = null, tiles = {}, W = 0, H = 0, dpr = 1;
  var view = { x: .5, y: .5, z: 2 }, me = null, spot = null, last = null;
  var SIZE = 512, MAXZOOM = 19;

  // --- Places on earth, and on a square from 0 to 1 ----------------------
  function toX(lon) { return (lon + 180) / 360; }
  function toY(lat) { var s = Math.sin(lat * Math.PI / 180); return .5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI); }
  function toLon(x) { return x * 360 - 180; }
  function toLat(y) { return Math.atan(Math.sinh(Math.PI * (1 - 2 * y))) * 180 / Math.PI; }
  function px() { return SIZE * Math.pow(2, view.z); }
  function far(a, b) {
    var r = Math.PI / 180, q = Math.pow(Math.sin((b.lat - a.lat) * r / 2), 2) + Math.cos(a.lat * r) * Math.cos(b.lat * r) * Math.pow(Math.sin((b.lon - a.lon) * r / 2), 2);
    return 12742 * Math.asin(Math.sqrt(q));
  }
  function way(a, b) {
    var r = Math.PI / 180, y = Math.sin((b.lon - a.lon) * r) * Math.cos(b.lat * r), x = Math.cos(a.lat * r) * Math.sin(b.lat * r) - Math.sin(a.lat * r) * Math.cos(b.lat * r) * Math.cos((b.lon - a.lon) * r);
    return ["north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"][Math.round((Math.atan2(y, x) / r + 360) / 45) % 8];
  }
  function km(n) { return n < 1 ? Math.round(n * 1000) + " m" : n < 20 ? n.toFixed(1) + " km" : Math.round(n) + " km"; }

  // --- Reading vector tiles ---------------------------------------------
  function Reader(b) { this.b = b; this.p = 0; this.end = b.length; }
  Reader.prototype = {
    n: function () { var r = 0, m = 1, c; do { c = this.b[this.p++]; r += (c & 127) * m; m *= 128; } while (c > 127 && this.p < this.end); return r; },
    sub: function () { var n = this.n(), r = new Reader(this.b); r.p = this.p; r.end = Math.min(this.end, this.p + n); this.p = r.end; return r; },
    skip: function (t) { if (t === 0) this.n(); else if (t === 1) this.p += 8; else if (t === 2) { var n = this.n(); this.p += n; } else if (t === 5) this.p += 4; else this.p = this.end; },
    each: function (fn) { while (this.p < this.end) { var k = this.n(); if (fn.call(this, Math.floor(k / 8), k & 7) !== true) this.skip(k & 7); } }
  };
  function utf(r) { return new TextDecoder().decode(r.b.subarray(r.p, r.end)); }
  function value(r) {
    var v = null;
    r.each(function (f, t) {
      if (f === 1) v = utf(this.sub());
      else if (f === 2) { v = new DataView(this.b.buffer, this.b.byteOffset + this.p, 4).getFloat32(0, true); this.p += 4; }
      else if (f === 3) { v = new DataView(this.b.buffer, this.b.byteOffset + this.p, 8).getFloat64(0, true); this.p += 8; }
      else if (f === 6) { v = this.n(); v = v % 2 ? -(v + 1) / 2 : v / 2; }
      else if (t === 0) v = this.n();
      else return false;
      return true;
    });
    return v;
  }
  function shape(r) { // a list of lines, each a flat list of numbers
    var out = [], line = null, x = 0, y = 0;
    function d() { var v = r.n(); return v % 2 ? -(v + 1) / 2 : v / 2; }
    while (r.p < r.end) {
      var c = r.n(), op = c & 7, n = c >> 3;
      if (op === 7) { if (line) line.closed = true; continue; }
      while (n-- > 0 && r.p < r.end) { x += d(); y += d(); if (op === 1) { line = []; out.push(line); } if (line) line.push(x, y); }
    }
    return out;
  }

  // What to draw, from the bottom up: layer, kinds, colour, and line widths at
  // zoom 10, 14 and 18 for lines.
  var GREEN = "park nature_reserve forest wood grass grassland scrub garden meadow golf_course recreation_ground village_green cemetery national_park protected_area".split(" ");
  var RULES = [
    ["earth", null, "land"], ["landuse", GREEN, "green"], ["landuse", ["residential", "industrial", "commercial", "school", "university", "college", "aerodrome", "pedestrian"], "built"], ["landuse", ["hospital"], "health"], ["landuse", ["beach", "sand"], "sand"],
    ["water", null, "water"], ["water", ["river", "stream", "canal"], "water", [.6, 1.5, 6]], ["buildings", null, "building"],
    ["roads", ["ferry"], "quiet", [.7, 1, 2]], ["roads", ["path", "other"], "path", [0, .9, 3], [4, 3]], ["roads", ["rail"], "rail", [.6, 1.3, 3]],
    ["roads", ["minor_road"], "edge", [0, 3.4, 20]], ["roads", ["major_road"], "edge", [1.8, 5.6, 26]], ["roads", ["highway"], "edge", [3, 7, 32]],
    ["roads", ["minor_road"], "minor", [0, 2.2, 17]], ["roads", ["major_road"], "major", [1.1, 4, 23]], ["roads", ["highway"], "highway", [2, 5.4, 28]],
    ["boundaries", ["country", "region", "county"], "border", [1, 1.4, 2], [6, 4]]
  ];
  var LIGHT = { back: "#dfe5e6", land: "#f6f3ec", green: "#d8e6cd", built: "#efeae0", health: "#f3dcd8", sand: "#f2e8c6", water: "#a9cbdc", building: "#dfd6c8", quiet: "#7fa3b5", path: "#a08a6a", rail: "#8d8d8d", edge: "#c9bda8", minor: "#ffffff", major: "#fdf0c4", highway: "#f4c77c", border: "#8c7a99", text: "#2d2a26", halo: "#fffdf8", sea: "#2f6076" };
  var DARK = { back: "#151a1c", land: "#1d2122", green: "#22302a", built: "#25282a", health: "#3a2826", sand: "#33301f", water: "#1b3a4a", building: "#33383a", quiet: "#3d6275", path: "#7d6d53", rail: "#6b6b6b", edge: "#15181a", minor: "#4a5053", major: "#6b6346", highway: "#94703a", border: "#8877a0", text: "#e8e6e1", halo: "#15181a", sea: "#8fc1d8" };
  var PAPER = { back: "#ffffff", land: "#ffffff", green: "#ffffff", built: "#ffffff", health: "#eeeeee", sand: "#ffffff", water: "#cccccc", building: "#dddddd", quiet: "#888888", path: "#555555", rail: "#555555", edge: "#000000", minor: "#ffffff", major: "#ffffff", highway: "#ffffff", border: "#000000", text: "#000000", halo: "#ffffff", sea: "#000000" };
  function colours() {
    if (doc.querySelector('link[href*="eink.css"]')) return PAPER;
    var t = doc.documentElement.getAttribute("data-theme");
    return (t ? t === "dark" : window.matchMedia && matchMedia("(prefers-color-scheme: dark)").matches) ? DARK : LIGHT;
  }

  function decode(buf) {
    var out = { ext: 4096, paths: [], names: [] };
    new Reader(new Uint8Array(buf)).each(function (f) {
      if (f !== 3) return false;
      var name = "", keys = [], vals = [], feats = [], ext = 4096;
      this.sub().each(function (f) {
        if (f === 1) name = utf(this.sub()); else if (f === 2) feats.push(this.sub()); else if (f === 3) keys.push(utf(this.sub())); else if (f === 4) vals.push(value(this.sub())); else if (f === 5) ext = this.n(); else return false;
        return true;
      });
      var k = 4096 / ext;
      feats.forEach(function (r) {
        var tags = {}, type = 0, geo = null;
        r.each(function (f) {
          if (f === 2) { var t = this.sub(); while (t.p < t.end) { var a = t.n(), b = t.n(); tags[keys[a]] = vals[b]; } }
          else if (f === 3) type = this.n(); else if (f === 4) geo = this.sub(); else return false;
          return true;
        });
        if (!geo) return;
        var lines = shape(geo), label = tags["name:" + doc.documentElement.lang] || tags["name:en"] || tags.name;
        if (type > 1) RULES.forEach(function (rule, i) {
          if (rule[0] !== name || !rule[3] !== (type === 3) || (rule[1] && rule[1].indexOf(tags.kind) < 0)) return;
          var p = out.paths[i] || (out.paths[i] = new Path2D());
          lines.forEach(function (l) {
            for (var j = 0; j < l.length; j += 2) if (j) p.lineTo(l[j] * k, l[j + 1] * k); else p.moveTo(l[0] * k, l[1] * k);
            if (l.closed) p.closePath();
          });
        });
        if (!label || !lines.length) return;
        if (type === 1 && (name === "places" || name === "pois" || name === "water" || name === "earth")) {
          out.names.push({ t: String(label), x: lines[0][0] * k, y: lines[0][1] * k, layer: name, min: Number(tags.min_zoom) || 0, rank: name === "places" ? 100 + (Number(tags.population_rank) || 0) : name === "pois" ? 1 : 30, big: tags.kind === "locality" });
        } else if (type === 2 && name === "roads" && tags.kind !== "path") {
          var l = lines.reduce(function (a, b) { return b.length > a.length ? b : a; }), m = Math.floor(l.length / 4) * 2;
          if (l.length < 4) return;
          if (m > l.length - 4) m = l.length - 4;
          var a = Math.atan2(l[m + 3] - l[m + 1], l[m + 2] - l[m]), long = 0;
          for (var j = 2; j < l.length; j += 2) long += Math.sqrt(Math.pow(l[j] - l[j - 2], 2) + Math.pow(l[j + 1] - l[j - 1], 2));
          if (a > Math.PI / 2) a -= Math.PI; else if (a < -Math.PI / 2) a += Math.PI;
          out.names.push({ t: String(label), x: (l[m] + l[m + 2]) / 2 * k, y: (l[m + 1] + l[m + 3]) / 2 * k, layer: "roads", min: 0, rank: tags.kind === "highway" ? 20 : tags.kind === "major_road" ? 15 : 5, angle: a, long: long * k });
        }
      });
      return true;
    });
    return out;
  }

  // --- Where tiles come from ---------------------------------------------
  function tileID(z, x, y) {
    var id = (Math.pow(4, z) - 1) / 3;
    for (var s = Math.pow(2, z) / 2; s >= 1; s /= 2) {
      var rx = x & s ? 1 : 0, ry = y & s ? 1 : 0, t;
      id += s * s * ((3 * rx) ^ ry);
      x &= s - 1; y &= s - 1;
      if (!ry) { if (rx) { x = s - 1 - x; y = s - 1 - y; } t = x; x = y; y = t; }
    }
    return id;
  }
  function heldKey(m) { return "/maps/held/" + encodeURIComponent(m.path); }
  // A saved map is one large blob. Its parts are read as they are needed.
  function openHeld(m) {
    if (!("caches" in window)) return Promise.resolve(null);
    return caches.open("maps").then(function (c) { return c.match(heldKey(m)); }).then(function (r) { return r ? r.blob() : null; }).then(function (b) {
      if (!b) return null;
      return b.slice(0, 4).arrayBuffer().then(function (n) {
        var len = new DataView(n).getUint32(0, true);
        return b.slice(4, 4 + len).text().then(function (t) { var h = JSON.parse(t); return { blob: b, at: 4 + len, gzip: h.gzip, tiles: h.tiles, version: load("maps", {})[m.path] }; });
      });
    }).catch(function () { return null; });
  }
  function fromHeld(h, z, x, y) {
    var id = tileID(z, x, y), lo = 0, hi = h.tiles.length - 1;
    while (lo < hi) { var mid = (lo + hi + 1) >> 1; if (h.tiles[mid][0] <= id) lo = mid; else hi = mid - 1; }
    var e = h.tiles[lo];
    if (!e || id < e[0] || id >= e[0] + e[1]) return Promise.resolve(null);
    var part = h.blob.slice(h.at + e[2], h.at + e[2] + e[3]);
    return h.gzip ? new Response(part.stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer() : part.arrayBuffer();
  }
  function fetchTile(z, x, y) {
    if (held) return fromHeld(held, z, x, y);
    return fetch("/maps/tiles/" + map.version + "/" + z + "/" + x + "/" + y + "/" + map.path.split("/").map(encodeURIComponent).join("/")).then(function (r) {
      if (r.status === 204 || r.status === 404) return null;
      if (!r.ok) throw 0;
      return r.arrayBuffer();
    });
  }
  function tile(z, x, y) {
    var k = z + "/" + x + "/" + y, t = tiles[k];
    if (!t) {
      t = tiles[k] = { state: "wait", data: null };
      fetchTile(z, x, y).then(function (b) { t.state = "ready"; t.data = b && b.byteLength ? decode(b) : null; draw(); })
        .catch(function () { t.state = "failed"; setTimeout(function () { if (tiles[k] === t) { delete tiles[k]; draw(); } }, 5000); });
    }
    t.used = Date.now();
    return t;
  }
  function tidy() {
    var l = Object.keys(tiles);
    if (l.length > 90) l.sort(function (a, b) { return tiles[a].used - tiles[b].used; }).slice(0, 40).forEach(function (k) { delete tiles[k]; });
  }

  // --- Drawing -------------------------------------------------------------
  function width(w) {
    var z = view.z;
    return z <= 10 ? w[0] : z <= 14 ? w[0] + (w[1] - w[0]) * (z - 10) / 4 : Math.min(w[2] * 1.5, w[1] * Math.pow(w[2] / w[1], (z - 14) / 4));
  }
  var due = false;
  function draw() { if (!due) { due = true; requestAnimationFrame(function () { due = false; paint(); }); } }
  function paint() {
    var c = colours(), size = px(), ox = view.x * size - W / 2, oy = view.y * size - H / 2, names = [];
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.fillStyle = c.back; ctx.fillRect(0, 0, W, H);
    if (map) {
      var tz = Math.max(0, Math.min(map.max, Math.floor(view.z + .01))), n = Math.pow(2, tz), side = size / n;
      var x0 = Math.max(0, Math.floor(ox / side)), x1 = Math.min(n - 1, Math.floor((ox + W) / side)), y0 = Math.max(0, Math.floor(oy / side)), y1 = Math.min(n - 1, Math.floor((oy + H) / side));
      for (var x = x0; x <= x1; x++) for (var y = y0; y <= y1; y++) {
        var t = tile(tz, x, y), d = t.data, z = tz, X = x, Y = y;
        // Until a tile is here, or past the edge of the detail, a coarser one stands in.
        while (!d && z > 0) { z--; X >>= 1; Y >>= 1; var up = tiles[z + "/" + X + "/" + Y]; if (t.state === "ready" && !up && z >= tz - 6) up = tile(z, X, Y); d = up && up.data; }
        if (!d) continue;
        var s = size / Math.pow(2, z), k = s / 4096, left = X * s - ox, top = Y * s - oy;
        ctx.save();
        ctx.beginPath(); ctx.rect(x * side - ox - .3, y * side - oy - .3, side + .6, side + .6); ctx.clip();
        ctx.translate(left, top); ctx.scale(k, k);
        ctx.lineJoin = "round";
        for (var i = 0; i < RULES.length; i++) {
          var p = d.paths[i], r = RULES[i];
          if (!p) continue;
          if (!r[3]) { ctx.fillStyle = c[r[2]]; ctx.fill(p); continue; }
          var w = width(r[3]);
          if (w < .3) continue;
          ctx.strokeStyle = c[r[2]]; ctx.lineWidth = w / k; ctx.lineCap = r[4] ? "butt" : "round";
          ctx.setLineDash(r[4] ? r[4].map(function (v) { return v / k; }) : []);
          ctx.stroke(p);
        }
        ctx.restore();
        d.names.forEach(function (l) {
          var lx = left + l.x * k, ly = top + l.y * k;
          if (lx < x * side - ox || lx >= (x + 1) * side - ox || ly < y * side - oy || ly >= (y + 1) * side - oy) return;
          if (l.layer === "pois" ? view.z < Math.max(15, l.min) : l.layer === "roads" && (view.z < 13 || l.long * k < l.t.length * 6)) return;
          names.push({ l: l, x: lx, y: ly });
        });
      }
      label(names, c);
    }
    place(size, ox, oy);
    var at = { lat: toLat(view.y), lon: toLon(view.x) }, per = 40075 * Math.cos(at.lat * Math.PI / 180) / size, nice = [.01, .02, .05, .1, .2, .5, 1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000].filter(function (v) { return v / per <= 110; }).pop() || .01, bar = $("[data-map-scale]");
    bar.textContent = km(nice); bar.style.width = nice / per + "px";
    tidy();
  }
  function label(names, c) {
    var taken = [], seen = {};
    names.sort(function (a, b) { return b.l.rank - a.l.rank; });
    ctx.textAlign = "center"; ctx.textBaseline = "middle"; ctx.lineJoin = "round"; ctx.setLineDash([]);
    names.forEach(function (n) {
      var l = n.l, size = l.layer === "places" ? (l.big ? 15 : 12.5) : 11.5;
      ctx.font = (l.big ? "600 " : "") + size + "px system-ui, sans-serif";
      var w = ctx.measureText(l.t).width + 8, a = l.angle || 0, bw = Math.abs(Math.cos(a)) * w + Math.abs(Math.sin(a)) * size, bh = Math.abs(Math.sin(a)) * w + Math.abs(Math.cos(a)) * size * 1.4, near = seen[l.t] || [];
      if (near.some(function (o) { return Math.abs(o.x - n.x) + Math.abs(o.y - n.y) < 260; })) return;
      if (taken.some(function (o) { return Math.abs(o.x - n.x) * 2 < o.w + bw && Math.abs(o.y - n.y) * 2 < o.h + bh; })) return;
      taken.push({ x: n.x, y: n.y, w: bw, h: bh }); near.push(n); seen[l.t] = near;
      ctx.save(); ctx.translate(n.x, n.y); ctx.rotate(a);
      ctx.strokeStyle = c.halo; ctx.lineWidth = 3; ctx.strokeText(l.t, 0, 0);
      ctx.fillStyle = l.layer === "water" ? c.sea : c.text; ctx.fillText(l.t, 0, 0);
      ctx.restore();
    });
  }

  // --- Places --------------------------------------------------------------
  var pins = [];
  Array.prototype.forEach.call(doc.querySelectorAll("[data-places] li"), function (li) {
    var a = li.querySelector("a"), p = { lat: Number(li.getAttribute("data-lat")), lon: Number(li.getAttribute("data-lon")), name: a.textContent, url: a.getAttribute("href"), kind: li.querySelector(".cat").textContent };
    p.el = el("button", li.getAttribute("data-letter"), { type: "button", className: "pin k-" + li.getAttribute("data-kind"), title: p.name });
    p.el.setAttribute("aria-label", p.name + ", " + p.kind);
    p.el.onclick = function (e) { e.stopPropagation(); pick(p); };
    pins.push(p); marks.appendChild(p.el);
    var show = el("button", "Show on the map", { type: "button", className: "quiet" });
    show.onclick = function () { go(p.lat, p.lon, Math.max(view.z, 14)); pick(p); box.scrollIntoView({ block: "nearest" }); };
    li.appendChild(show);
  });
  var dot = el("span", "", { className: "pin me", hidden: true }), cross = el("span", "", { className: "pin spot", hidden: true });
  marks.appendChild(dot); marks.appendChild(cross);
  function place(size, ox, oy) {
    pins.concat(me ? [{ lat: me.lat, lon: me.lon, el: dot }] : [], spot ? [{ lat: spot.lat, lon: spot.lon, el: cross }] : []).forEach(function (p) {
      var x = toX(p.lon) * size - ox, y = toY(p.lat) * size - oy;
      p.el.hidden = x < -30 || y < -30 || x > W + 30 || y > H + 30;
      p.el.style.transform = "translate(" + x.toFixed(1) + "px," + y.toFixed(1) + "px)";
    });
  }
  function pick(p) {
    picked.textContent = ""; picked.hidden = false;
    spot = p.url ? null : p; cross.hidden = !spot;
    if (p.url) picked.appendChild(el("a", p.name, { href: p.url })); else picked.appendChild(el("strong", "This spot"));
    var from = me && p !== me ? { lat: me.lat, lon: me.lon, name: "you" } : last && last !== p ? last : null;
    picked.appendChild(el("p", (p.kind ? p.kind + ". " : "") + p.lat.toFixed(5) + ", " + p.lon.toFixed(5) + (from ? ". " + km(far(from, p)) + " " + way(from, p) + " of " + from.name + ", in a straight line" : "") + "."));
    if (p.url) last = p;
    else {
      var b = el("button", "Mark a place here", { type: "button" });
      b.onclick = function () {
        var f = $("[data-place-form]");
        f.elements.lat.value = p.lat.toFixed(5); f.elements.lon.value = p.lon.toFixed(5);
        f.scrollIntoView(); f.elements.title.focus({ preventScroll: true });
      };
      picked.appendChild(b);
    }
    draw();
  }

  // --- Moving about ----------------------------------------------------------
  function fix() {
    view.z = Math.max(0, Math.min(MAXZOOM, view.z)); view.x = Math.max(0, Math.min(1, view.x)); view.y = Math.max(0, Math.min(1, view.y));
    draw(); clearTimeout(fix.t); fix.t = setTimeout(function () { keep("mapview", view); }, 400);
  }
  function go(lat, lon, z) { view = { x: toX(lon), y: toY(lat), z: z }; fix(); }
  function zoomAt(dz, x, y) {
    var a = px(), z = Math.max(0, Math.min(MAXZOOM, view.z + dz)), b = SIZE * Math.pow(2, z);
    view.x += (x - W / 2) * (1 / a - 1 / b); view.y += (y - H / 2) * (1 / a - 1 / b); view.z = z; fix();
  }
  function at(x, y) { var s = px(); return { lat: toLat(view.y + (y - H / 2) / s), lon: toLon(view.x + (x - W / 2) / s) }; }
  var fingers = {}, moved = false, hold = 0, pinch = 0;
  function where(e) { var r = canvas.getBoundingClientRect(); return { x: e.clientX - r.left, y: e.clientY - r.top }; }
  function spread() { var k = Object.keys(fingers); if (k.length < 2) return null; var a = fingers[k[0]], b = fingers[k[1]]; return { d: Math.max(1, Math.sqrt(Math.pow(a.x - b.x, 2) + Math.pow(a.y - b.y, 2))), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }; }
  canvas.addEventListener("pointerdown", function (e) {
    if (e.button) return;
    var p = where(e); p.x0 = p.x; p.y0 = p.y;
    if (!Object.keys(fingers).length) moved = false; else moved = true;
    fingers[e.pointerId] = p; pinch = spread();
    try { canvas.setPointerCapture(e.pointerId); } catch (x) {}
    clearTimeout(hold); hold = setTimeout(function () { if (!moved) { moved = true; pick(at(p.x, p.y)); } }, 600);
  });
  canvas.addEventListener("pointermove", function (e) {
    var f = fingers[e.pointerId]; if (!f) return;
    var p = where(e), dx = p.x - f.x, dy = p.y - f.y, s = px();
    if (Math.abs(p.x - f.x0) + Math.abs(p.y - f.y0) > 7) moved = true;
    f.x = p.x; f.y = p.y;
    var now = spread();
    if (now && pinch) { view.x -= (now.x - pinch.x) / s; view.y -= (now.y - pinch.y) / s; zoomAt(Math.log(now.d / pinch.d) / Math.LN2, now.x, now.y); pinch = now; }
    else if (moved) { view.x -= dx / s; view.y -= dy / s; fix(); }
  });
  function lift(e) {
    var f = fingers[e.pointerId]; if (!f) return;
    delete fingers[e.pointerId]; pinch = spread(); clearTimeout(hold);
    if (!moved && e.type === "pointerup") pick(at(f.x, f.y));
  }
  canvas.addEventListener("pointerup", lift); canvas.addEventListener("pointercancel", lift);
  canvas.addEventListener("contextmenu", function (e) { e.preventDefault(); });
  // The page scrolls past the map unless it was clicked, or Ctrl is held.
  canvas.addEventListener("wheel", function (e) {
    if (!e.ctrlKey && doc.activeElement !== canvas) return;
    e.preventDefault(); var p = where(e); zoomAt(-Math.max(-1, Math.min(1, e.deltaY / (e.deltaMode ? 6 : 240))), p.x, p.y);
  }, { passive: false });
  canvas.addEventListener("dblclick", function (e) { var p = where(e); zoomAt(1, p.x, p.y); });
  canvas.addEventListener("keydown", function (e) {
    var s = px(), k = e.key;
    if (k === "ArrowLeft") view.x -= 80 / s; else if (k === "ArrowRight") view.x += 80 / s; else if (k === "ArrowUp") view.y -= 80 / s; else if (k === "ArrowDown") view.y += 80 / s;
    else if (k === "+" || k === "=") view.z += .5; else if (k === "-") view.z -= .5; else if (k === "Enter") { pick(at(W / 2, H / 2)); return; } else return;
    e.preventDefault(); fix();
  });
  Array.prototype.forEach.call(box.querySelectorAll("[data-zoom]"), function (b) { b.onclick = function () { zoomAt(Number(b.getAttribute("data-zoom")), W / 2, H / 2); }; });
  if (navigator.geolocation && window.isSecureContext) {
    var loc = $("[data-locate]"); loc.hidden = false;
    loc.onclick = function () {
      navigator.geolocation.getCurrentPosition(function (p) { me = { lat: p.coords.latitude, lon: p.coords.longitude }; go(me.lat, me.lon, Math.max(14, view.z)); },
        function () { picked.hidden = false; picked.textContent = "This device could not tell where it is."; }, { enableHighAccuracy: true, timeout: 30000 });
    };
  }
  var hint = $("[data-map-hint]"); hint.hidden = false; hint.textContent = "Tap the map and choose “Mark a place here” to fill in the position.";

  // --- Saving a map on this device ---------------------------------------
  var save = $("[data-map-save]"), status = $("[data-map-status]");
  function mega(n) { return n < 1e6 ? Math.round(n / 1000) + " KB" : Math.round(n / 1e6) + " MB"; }
  function saveState() {
    if (!save || !map || !window.isSecureContext || !("caches" in window) || !window.DecompressionStream) return;
    save.hidden = false;
    save.textContent = !held ? "Save this map on this device (" + mega(map.size) + ")" : held.version === map.version ? "Remove this map from this device" : "Update the saved map (" + mega(map.size) + ")";
  }
  if (save) save.onclick = function () {
    var m = map, l = load("maps", {});
    if (held && held.version === m.version) {
      caches.open("maps").then(function (c) { return c["delete"](heldKey(m)); }).then(function () { delete l[m.path]; keep("maps", l); held = null; status.textContent = ""; saveState(); });
      return;
    }
    save.disabled = true; status.textContent = "Saving…";
    if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
    fetch("/maps/pack/" + m.path.split("/").map(encodeURIComponent).join("/")).then(function (r) { if (!r.ok) throw 0; return caches.open("maps").then(function (c) { return c.put(heldKey(m), r); }); })
      .then(function () { l[m.path] = m.version; keep("maps", l); return openHeld(m); })
      .then(function (h) { if (!h) throw 0; held = h; status.textContent = "Saved. It opens here without the outpost."; })
      .catch(function () { status.textContent = "The map could not be saved. This browser may be short of space, or the outpost is out of range."; })
      .then(function () { save.disabled = false; saveState(); });
  };

  function choose(path, stay) {
    map = maps.filter(function (m) { return m.path === path; })[0] || maps[0] || null;
    tiles = {}; held = null;
    if (!map) { draw(); return; }
    $("[data-map-credit]").textContent = map.credit || "© OpenStreetMap";
    if ($("[data-map-pick]")) $("[data-map-pick]").value = map.path;
    if (!stay) go(map.lat, map.lon, Math.min(13, map.zoom || 11));
    var m = map; map = null; // nothing is fetched before it is known what is saved here
    openHeld(m).then(function (h) { map = m; held = h; saveState(); draw(); });
  }
  if ($("[data-map-pick]")) $("[data-map-pick]").onchange = function () { choose(this.value); };
  function fromHash() {
    var m = /^#at=(-?[\d.]+),(-?[\d.]+)/.exec(location.hash), f = /^#map=(.+)/.exec(location.hash);
    if (m) {
      var lat = Number(m[1]), lon = Number(m[2]), on = maps.filter(function (x) { return lon >= x.box[0] && lon <= x.box[2] && lat >= x.box[1] && lat <= x.box[3]; })[0];
      go(lat, lon, 15); if (!map || on) choose(on && on.path, true);
      pick(pins.filter(function (p) { return Math.abs(p.lat - lat) + Math.abs(p.lon - lon) < 2e-5; })[0] || { lat: lat, lon: lon });
      return true;
    }
    if (f) { try { choose(decodeURIComponent(f[1])); } catch (e) { return false; } return true; }
  }
  function fit() {
    if (!pins.length) return;
    var x = pins.map(function (p) { return toX(p.lon); }), y = pins.map(function (p) { return toY(p.lat); }), a = Math.min.apply(0, x), b = Math.max.apply(0, x), c = Math.min.apply(0, y), d = Math.max.apply(0, y);
    view = { x: (a + b) / 2, y: (c + d) / 2, z: Math.max(0, Math.min(14, Math.log(Math.min(W / Math.max(1e-7, b - a), H / Math.max(1e-7, d - c)) * .8 / SIZE) / Math.LN2)) }; fix();
  }
  function size() {
    var r = box.getBoundingClientRect(); W = r.width; H = r.height; dpr = Math.min(3, window.devicePixelRatio || 1);
    canvas.width = Math.round(W * dpr); canvas.height = Math.round(H * dpr); draw();
  }
  size(); window.addEventListener("resize", size); window.addEventListener("hashchange", fromHash);
  if (window.MutationObserver) new MutationObserver(draw).observe(doc.documentElement, { attributes: true });
  if (!fromHash()) {
    var was = load("mapview", null);
    if (was && typeof was.x === "number") { view = was; choose(maps[0] && maps[0].path, true); }
    else { choose(maps[0] && maps[0].path); if (!maps.length) fit(); }
  }
})();
