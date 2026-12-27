/* Draws street maps on a canvas, from vector tiles in the Protomaps layout.
   Tiles come from the outpost, or from a map saved on this device. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document, box = doc.querySelector("[data-map]");
  if (!box || !window.fetch || !window.Path2D || !window.Promise) return;
  function $(s) { return doc.querySelector(s); }
  var load = window.outpost.load, keep = window.outpost.keep;
  function el(tag, text, props) { var e = doc.createElement(tag); if (text) e.textContent = text; for (var k in props || {}) e[k] = props[k]; return e; }
  box.hidden = false;
  var canvas = box.querySelector("canvas"), ctx = canvas.getContext("2d"), marks = $("[data-map-marks]"), picked = $("[data-map-picked]") || doc.createElement("div");
  var maps = JSON.parse(box.getAttribute("data-maps") || "[]"), map = null, held = null, tiles = {}, W = 0, H = 0, dpr = 1;
  var view = { x: .5, y: .5, z: 2 }, me = null, spot = null, last = null;
  var SIZE = 512, MAXZOOM = 19, CUT = box.getAttribute("data-map") === "cut", api = {};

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
  var metric = box.getAttribute("data-units") === "km", wish = /(?:^|; )units=(km|mi)/.exec(doc.cookie), MILE = 1.609344;
  if (wish) metric = wish[1] === "km"; // a page saved before may say something else
  function km(n) {
    if (metric) return n < 1 ? Math.round(n * 1000) + " m" : n < 10 ? n.toFixed(1) + " km" : Math.round(n) + " km";
    var m = n / MILE; return m < .19 ? Math.round(m * 528) * 10 + " feet" : m < 10 ? m.toFixed(1) + " miles" : Math.round(m) + " miles";
  }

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

  // Paths come in many kinds. Whether bikes or horses may use a trail is only
  // known where somebody has mapped it as made for them.
  var TRAILS = { foot: "Trail or footpath", track: "Track or 4x4 road", bike: "Cycle path", horse: "Horse trail", shut: "Not open to the public" };
  function trailKind(tags) {
    if (tags.kind !== "path" && tags.kind !== "other") return "";
    if (tags.access === "private" || tags.access === "no") return "shut";
    var d = tags.kind_detail;
    return d === "track" ? "track" : d === "cycleway" ? "bike" : d === "bridleway" ? "horse" : d === "path" || d === "footway" || d === "steps" ? "foot" : "town";
  }
  // Symbols, the kinds that share one, and how much they matter.
  var SIGNS = { trailhead: ["trailhead", 26, "Trailhead"], peak: ["peak", 25, "Peak"], volcano: ["peak", 25], drinking_water: ["water", 24, "Drinking water"], spring: ["spring", 18, "Spring, treat the water"], camp_site: ["camp", 22, "Campsite"], caravan_site: ["camp", 16],
    shelter: ["shelter", 20, "Shelter or hut"], wilderness_hut: ["shelter", 23], alpine_hut: ["shelter", 23], viewpoint: ["view", 17, "Viewpoint"], toilets: ["wc", 14, "Toilets"], ranger_station: ["ranger", 21, "Ranger station"], picnic_site: ["picnic", 12, "Picnic site"], parking: ["parking", 9, "Parking"] };

  // What to draw, from the bottom up: layer, kinds, colour, line widths at zoom
  // 10, 14 and 18, dashes, and widths in the trail style.
  var GREEN = "park nature_reserve forest wood grass grassland scrub garden meadow golf_course recreation_ground village_green cemetery national_park protected_area".split(" ");
  var RULES = [
    ["earth", null, "land"], ["landuse", GREEN, "green"], ["landuse", ["residential", "industrial", "commercial", "school", "university", "college", "aerodrome", "pedestrian"], "built"], ["landuse", ["hospital"], "health"], ["landuse", ["beach", "sand"], "sand"],
    ["water", null, "water"], ["water", ["river", "stream", "canal"], "water", [.6, 1.5, 6]], ["buildings", null, "building"],
    ["roads", ["ferry"], "quiet", [.7, 1, 2]], ["roads", ["town"], "path", [0, .9, 3], [4, 3]],
    ["roads", ["shut"], "shut", [0, 1, 2.5], [1.5, 4], [.7, 1.4, 3]], ["roads", ["track"], "track", [0, 1.2, 4], [9, 3], [1, 2.2, 4.5]], ["roads", ["foot"], "foot", [0, 1.2, 3.4], [5, 2.5], [1, 2.2, 4]],
    ["roads", ["horse"], "horse", [0, 1.2, 3.4], [7, 2.5, 1.5, 2.5], [1, 2.2, 4]], ["roads", ["bike"], "bike", [0, 1.3, 3.6], [], [1, 2, 4]], ["roads", ["rail"], "rail", [.6, 1.3, 3]],
    ["roads", ["minor_road"], "edge", [0, 3.4, 20]], ["roads", ["major_road"], "edge", [1.8, 5.6, 26]], ["roads", ["highway"], "edge", [3, 7, 32]],
    ["roads", ["minor_road"], "minor", [0, 2.2, 17]], ["roads", ["major_road"], "major", [1.1, 4, 23]], ["roads", ["highway"], "highway", [2, 5.4, 28]],
    ["boundaries", ["country", "region", "county"], "border", [1, 1.4, 2], [6, 4]]
  ];
  // The same by layer, so that reading a tile only looks at what can fit.
  var BY = {};
  RULES.forEach(function (r, i) { var kinds = null; if (r[1]) { kinds = {}; r[1].forEach(function (k) { kinds[k] = true; }); } (BY[r[0]] = BY[r[0]] || []).push({ i: i, area: !r[3], kinds: kinds }); });
  var LIGHT = { back: "#dfe5e6", land: "#f6f3ec", green: "#d8e6cd", built: "#efeae0", health: "#f3dcd8", sand: "#f2e8c6", water: "#a9cbdc", building: "#dfd6c8", quiet: "#7fa3b5", path: "#a08a6a", foot: "#b0361f", track: "#7a4f12", bike: "#1f63ad", horse: "#7a3f98", shut: "#8d8d8d", sign: "#2f4d3a", drop: "#1f63ad", glow: "#ffd23f", route: "#c2006e", rail: "#8d8d8d", edge: "#c9bda8", minor: "#ffffff", major: "#fdf0c4", highway: "#f4c77c", border: "#8c7a99", text: "#2d2a26", halo: "#fffdf8", sea: "#2f6076" };
  var DARK = { back: "#151a1c", land: "#1d2122", green: "#22302a", built: "#25282a", health: "#3a2826", sand: "#33301f", water: "#1b3a4a", building: "#33383a", quiet: "#3d6275", path: "#7d6d53", foot: "#ff9478", track: "#d9a55a", bike: "#7ab5f5", horse: "#d39cf0", shut: "#7d7d7d", sign: "#a9d3b8", drop: "#7ab5f5", glow: "#8a6d00", route: "#ff7ac0", rail: "#6b6b6b", edge: "#15181a", minor: "#4a5053", major: "#6b6346", highway: "#94703a", border: "#8877a0", text: "#e8e6e1", halo: "#15181a", sea: "#8fc1d8" };
  var PAPER = { back: "#ffffff", land: "#ffffff", green: "#ffffff", built: "#ffffff", health: "#eeeeee", sand: "#ffffff", water: "#cccccc", building: "#dddddd", quiet: "#888888", path: "#555555", foot: "#000000", track: "#000000", bike: "#000000", horse: "#000000", shut: "#888888", sign: "#000000", drop: "#000000", glow: "#bbbbbb", route: "#000000", rail: "#555555", edge: "#000000", minor: "#ffffff", major: "#ffffff", highway: "#ffffff", border: "#000000", text: "#000000", halo: "#ffffff", sea: "#000000" };
  var INK = {}; Object.keys(PAPER).forEach(function (k) { INK[k] = PAPER[k]; }); INK.green = "#f4f4f4"; INK.water = "#d0d0d0"; INK.edge = "#777777"; INK.building = "#c4c4c4"; INK.border = "#777777"; INK.shut = "#777777";
  function colours() {
    if (doc.querySelector('link[href*="eink.css"]')) return PAPER;
    var t = doc.documentElement.getAttribute("data-theme");
    return t === "dark" ? DARK : LIGHT;
  }

  function decode(buf) {
    var out = { ext: 4096, paths: [], names: [], trails: [], ways: [] };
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
        var trail = name === "roads" ? trailKind(tags) : "", sign = name === "pois" && SIGNS[tags.kind];
        if (trail && trail !== "town") out.trails.push({ t: label ? String(label) : "", kind: trail, lines: lines.map(function (l) { return l.map(function (v) { return v * k; }); }) });
        if (name === "roads" && type === 2 && tags.kind !== "rail" && tags.kind !== "ferry" && tags.kind !== "aeroway") out.ways.push.apply(out.ways, k === 1 ? lines : lines.map(function (l) { return l.map(function (v) { return v * k; }); }));
        if (type > 1) (BY[name] || []).forEach(function (rule) {
          if (rule.area !== (type === 3) || rule.kinds && rule.kinds[trail || tags.kind] !== true) return;
          var i = rule.i, p = out.paths[i] || (out.paths[i] = new Path2D());
          lines.forEach(function (l) {
            for (var j = 0; j < l.length; j += 2) if (j) p.lineTo(l[j] * k, l[j + 1] * k); else p.moveTo(l[0] * k, l[1] * k);
            if (l.closed) p.closePath();
          });
        });
        if ((!label && !sign) || !lines.length) return;
        if (type === 1 && (name === "places" || name === "pois" || name === "water" || name === "earth")) {
          var high = sign && sign[0] === "peak" && Number(tags.elevation);
          out.names.push({ t: String(label || "") + (high ? (label ? ", " : "") + (metric ? Math.round(high).toLocaleString(LOC) + " m" : Math.round(high / .3048).toLocaleString(LOC) + " ft") : ""), sign: sign && sign[0], x: lines[0][0] * k, y: lines[0][1] * k, layer: name, min: Number(tags.min_zoom) || 0, rank: name === "places" ? 100 + (Number(tags.population_rank) || 0) : name === "pois" ? (sign ? sign[1] : 1) : 30, big: tags.kind === "locality" });
        } else if (type === 2 && name === "roads" && trail !== "town" && (trail || tags.kind !== "path")) {
          var l = lines.reduce(function (a, b) { return b.length > a.length ? b : a; }), m = Math.floor(l.length / 4) * 2;
          if (l.length < 4) return;
          if (m > l.length - 4) m = l.length - 4;
          var a = Math.atan2(l[m + 3] - l[m + 1], l[m + 2] - l[m]), long = 0;
          for (var j = 2; j < l.length; j += 2) long += Math.sqrt(Math.pow(l[j] - l[j - 2], 2) + Math.pow(l[j + 1] - l[j - 1], 2));
          if (a > Math.PI / 2) a -= Math.PI; else if (a < -Math.PI / 2) a += Math.PI;
          out.names.push({ t: String(label), x: (l[m] + l[m + 2]) / 2 * k, y: (l[m + 1] + l[m + 3]) / 2 * k, layer: trail ? "trails" : "roads", kind: trail, min: 0, rank: trail ? 12 : tags.kind === "highway" ? 20 : tags.kind === "major_road" ? 15 : 5, angle: a, long: long * k });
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
  // A saved map is one large file. Its parts are read as they are needed.
  function bytes(blob, zipped) { return zipped ? new Response(blob.stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer() : new Response(blob).arrayBuffer(); }
  function within(l, id) { // the last entry that starts at or before a tile
    var lo = 0, hi = l.length - 1;
    while (lo < hi) { var mid = (lo + hi + 1) >> 1; if (l[mid][0] <= id) lo = mid; else hi = mid - 1; }
    var e = l[lo]; return e && id >= e[0] && (!e[1] || id < e[0] + e[1]) ? e : null;
  }
  function openFile(b) {
    return b.slice(0, 127).arrayBuffer().then(function (h) {
      var v = new DataView(h), big = function (o) { return v.getUint32(o, true) + v.getUint32(o + 4, true) * 4294967296; }, deg = function (o) { return v.getInt32(o, true) / 1e7; };
      if (h.byteLength < 127 || new TextDecoder().decode(h.slice(0, 7)) !== "PMTiles" || v.getUint8(7) !== 3 || v.getUint8(99) !== 1 || v.getUint8(97) > 2 || v.getUint8(98) > 2) throw new Error("not a map");
      var leaf = big(40), data = big(56), dz = v.getUint8(97) === 2, tz = v.getUint8(98) === 2, dirs = {};
      function dir(off, len) {
        if (!dirs[off]) dirs[off] = bytes(b.slice(off, off + len), dz).then(function (x) {
          var r = new Reader(new Uint8Array(x)), n = r.n(), l = [], id = 0, k, t;
          for (k = 0; k < n; k++) { id += r.n(); l.push([id, 0, 0, 0]); }
          for (k = 0; k < n; k++) l[k][1] = r.n();
          for (k = 0; k < n; k++) l[k][3] = r.n();
          for (k = 0; k < n; k++) { t = r.n(); l[k][2] = t ? t - 1 : k ? l[k - 1][2] + l[k - 1][3] : 0; }
          return l;
        });
        return dirs[off];
      }
      function get(id, off, len, deep) {
        return dir(off, len).then(function (l) {
          var e = within(l, id);
          if (!e || deep > 4) return null;
          return e[1] ? bytes(b.slice(data + e[2], data + e[2] + e[3]), tz) : get(id, leaf + e[2], e[3], deep + 1);
        });
      }
      return dir(big(8), big(16)).then(function () {
        return { file: b, get: function (z, x, y) { return get(tileID(z, x, y), big(8), big(16), 0); }, max: v.getUint8(101), box: [deg(102), deg(106), deg(110), deg(114)], zoom: v.getUint8(118), lon: deg(119), lat: deg(123) };
      });
    });
  }
  // Maps saved by earlier versions have an index in JSON, and then the tiles.
  function openPack(b) {
    return b.slice(0, 4).arrayBuffer().then(function (n) {
      var len = new DataView(n).getUint32(0, true);
      return b.slice(4, 4 + len).text().then(function (t) {
        var h = JSON.parse(t), at = 4 + len;
        return { get: function (z, x, y) { var e = within(h.tiles, tileID(z, x, y)); return e ? bytes(b.slice(at + e[2], at + e[2] + e[3]), h.gzip) : Promise.resolve(null); } };
      });
    });
  }
  function openHeld(m) {
    if (m.base || !("caches" in window)) return Promise.resolve(null);
    return window.outpost.cache(m.url ? "saved" : "maps").then(function (c) { return c.match(m.url || heldKey(m)); }).then(function (r) { return r ? r.blob() : null; }).then(function (b) {
      if (!b) return null;
      return openFile(b).catch(function () { return openPack(b); }).then(function (h) { h.version = load("maps", {})[m.path]; return h; });
    }).catch(function () { return null; });
  }
  function fetchTile(z, x, y) {
    if (held) return held.get(z, x, y);
    if (map.own) return Promise.resolve(null);
    return fetch(map.base ? map.base + map.version + "/" + z + "/" + x + "/" + y : "/maps/tiles/" + map.version + "/" + z + "/" + x + "/" + y + "/" + map.path.split("/").map(encodeURIComponent).join("/")).then(function (r) {
      if (r.status === 204 || r.status === 404) return null;
      if (!r.ok) throw 0;
      return r.arrayBuffer();
    });
  }
  // Out of range, a map that is on this device takes the place of one that is
  // not, unless somebody chose that one.
  var chosen = CUT;
  function instead() {
    if (chosen || held || !map) return;
    var lat = toLat(view.y), lon = toLon(view.x), l = load("maps", {}), m = maps.filter(function (m) { return m !== map && (m.own || l[m.path]) && (!m.box || lon >= m.box[0] && lon <= m.box[2] && lat >= m.box[1] && lat <= m.box[3]); })[0];
    if (m) { chosen = true; choose(m.path, true); }
  }
  // Tiles are read one after the other, with room for the map to move between.
  var queue = Promise.resolve();
  function read(b) {
    if (!b || !b.byteLength) return null;
    if (busy) return decode(b);
    var d = queue.then(function () { return new Promise(function (ok) { setTimeout(ok, 0); }); }).then(function () { return decode(b); });
    queue = d.catch(function () {}); return d;
  }
  function tile(z, x, y) {
    var k = z + "/" + x + "/" + y, t = tiles[k];
    if (!t) {
      t = tiles[k] = { state: "wait", data: null };
      t.wait = fetchTile(z, x, y).then(read).then(function (d) { t.state = "ready"; t.data = d; draw(); return d; });
      t.wait.catch(function () { t.state = "failed"; if (api.failed) api.failed(); instead(); setTimeout(function () { if (tiles[k] === t) { delete tiles[k]; draw(); } }, 5000); });
    }
    t.used = Date.now();
    return t;
  }
  var need = 0; // tiles that one picture takes
  function tidy() {
    var l = Object.keys(tiles), over = l.length - need - 140;
    if (over > 80 && !busy) l.sort(function (a, b) { return tiles[a].used - tiles[b].used; }).slice(0, over).forEach(function (k) { delete tiles[k]; });
  }

  // --- Drawing -------------------------------------------------------------
  var busy = 0, style = load("mapstyle", "street"), found = null, extra = [];
  function width(w, z) {
    return z <= 10 ? w[0] : z <= 14 ? w[0] + (w[1] - w[0]) * (z - 10) / 4 : Math.min(w[2] * 1.5, w[1] * Math.pow(w[2] / w[1], (z - 14) / 4));
  }
  // Trails, and above all trailheads, are only in the most detailed tiles, so
  // the trail style reads further ahead than a street map needs to.
  function depth(z) { return Math.max(0, Math.min(map.max, Math.floor(z + .01) + (style === "trail" && z >= 11.5 ? 2 : 0))); }
  // move shows the map again, and draw also when something on it changed.
  var due = false, dirty = true;
  function move() { if (!due) { due = true; requestAnimationFrame(function () { due = false; paint(); }); } }
  function draw() { dirty = true; move(); }
  // render draws a stretch of map: x and y are its middle, z the zoom, w and h
  // its size, tz the tiles to use. Paper uses it too, at a higher density.
  function render(g, o) { var r = drawing(o); r.fill(g, 0, 0, o.w, o.h); return r; }
  // drawing looks up what is there, and its fill draws any part of it.
  function drawing(o) {
    var list = [], c = o.colours, size = SIZE * Math.pow(2, o.z), W = o.w, H = o.h, ox = o.x * size - W / 2, oy = o.y * size - H / 2, names = [], tz = o.tz, n = Math.pow(2, tz), side = size / n;
    var x0 = Math.max(0, Math.floor(ox / side)), x1 = Math.min(n - 1, Math.floor((ox + W) / side)), y0 = Math.max(0, Math.floor(oy / side)), y1 = Math.min(n - 1, Math.floor((oy + H) / side));
    for (var x = x0; x <= x1; x++) for (var y = y0; y <= y1; y++) {
      var t = tile(tz, x, y), d = t.data, z = tz, X = x, Y = y;
      // Until a tile is here, or past the edge of the detail, a coarser one stands in.
      while (!d && z > 0) { z--; X >>= 1; Y >>= 1; var up = tiles[z + "/" + X + "/" + Y]; if (t.state === "ready" && !up && z >= tz - 6) up = tile(z, X, Y); d = up && up.data; }
      if (!d) continue;
      var s = size / Math.pow(2, z), k = s / 4096, left = X * s - ox, top = Y * s - oy;
      list.push({ d: d, k: k, left: left, top: top, x: x * side - ox - .3, y: y * side - oy - .3 });
      d.names.forEach(function (l) {
        var lx = left + l.x * k, ly = top + l.y * k;
        if (lx < x * side - ox || lx >= (x + 1) * side - ox || ly < y * side - oy || ly >= (y + 1) * side - oy) return;
        if (l.layer === "pois" && (l.sign && o.trail ? !o.all && o.z < 12 : o.z < Math.max(15, l.min))) return;
        if (l.layer === "roads" && ((!o.all && o.z < 13) || l.long * k < l.t.length * 6)) return;
        if (l.layer === "trails" && ((!o.all && o.z < (o.trail ? 12.5 : 14)) || l.long * k < l.t.length * (o.trail ? 3.5 : 5))) return;
        names.push({ l: l, x: lx, y: ly });
      });
    }
    function fill(g, left, top, w, h) {
      g.fillStyle = c.back; g.fillRect(left, top, w, h);
      list.forEach(function (q) {
        if (q.x > left + w || q.y > top + h || q.x + side < left - 1 || q.y + side < top - 1) return;
        var d = q.d, k = q.k;
        g.save();
        g.beginPath(); g.rect(q.x, q.y, side + .6, side + .6); g.clip();
        g.translate(q.left, q.top); g.scale(k, k);
        g.lineJoin = "round";
        for (var i = 0; i < RULES.length; i++) {
          var p = d.paths[i], r = RULES[i];
          if (!p || r[0] === "buildings" && o.trail && !o.all && o.z < 14) continue; // specks, by the thousand
          if (!r[3]) { g.fillStyle = c[r[2]]; g.fill(p); continue; }
          var wide = width(o.trail && r[5] || r[3], o.z);
          if (wide < .3) continue;
          g.strokeStyle = c[r[2]]; g.lineWidth = wide / k; g.lineCap = r[4] ? "butt" : "round";
          g.setLineDash(r[4] ? r[4].map(function (v) { return v / k; }) : []);
          g.stroke(p);
        }
        g.restore();
      });
    }
    return { ox: ox, oy: oy, size: size, names: names, fill: fill, tiles: list.length };
  }
  // The map is drawn once, somewhat larger than the screen, and that picture is
  // moved and stretched under a finger. A new one is made in the background when
  // the edge comes near, the zoom has settled, or something changed. It is in
  // squares, a few for every frame, as browsers put off the work of drawing
  // until a canvas is used, and one large canvas would hold everything up.
  var shot = null, next = null, spare = [], stirred = 0, made = 0, SQUARE = 256;
  function forget() { shot = next = null; dirty = true; }
  function begin(c) {
    var pad = 256;
    while (pad > 48 && (W + 2 * pad) * (H + 2 * pad) * dpr * dpr > 8e6) pad *= .85;
    pad = Math.round(pad); dirty = false;
    var w = W + 2 * pad, h = H + 2 * pad, todo = [];
    var r = drawing({ colours: c, x: view.x, y: view.y, z: view.z, w: w, h: h, tz: depth(view.z), trail: style === "trail" });
    for (var x = 0; x < w; x += SQUARE) for (var y = 0; y < h; y += SQUARE) todo.push({ x: x, y: y, d: Math.abs(x + SQUARE / 2 - w / 2) + Math.abs(y + SQUARE / 2 - h / 2) });
    todo.sort(function (a, b) { return b.d - a.d; }); // the middle comes first
    need = r.tiles;
    next = { x: view.x, y: view.y, z: view.z, w: w, h: h, pad: pad, dpr: dpr, r: r, c: c, words: words(ctx, r.names, c), todo: todo, done: [] };
  }
  // square draws one, with a little of its neighbours so that no gap shows
  // between them when they are stretched.
  function square() {
    var q = next.todo.pop(), n = next, k = spare.pop() || doc.createElement("canvas"), g, px = Math.round((SQUARE + 2) * n.dpr), x = Math.round(q.x * n.dpr), y = Math.round(q.y * n.dpr);
    if (k.width !== px || k.height !== px) k.width = k.height = px;
    g = k.getContext("2d"); g.setTransform(n.dpr, 0, 0, n.dpr, -x, -y);
    n.r.fill(g, q.x - 1, q.y - 1, SQUARE + 4, SQUARE + 4);
    if (found) glow(g, n.r, n.c);
    routes(g, n.r, n.c);
    n.words.forEach(function (l) { if (l.x + l.r > q.x && l.x - l.r < q.x + SQUARE + 2 && l.y + l.r > q.y && l.y - l.r < q.y + SQUARE + 2) l.draw(g); });
    q = { k: k, x: x / n.dpr, y: y / n.dpr, s: px / n.dpr }; n.done.push(q); return q;
  }
  function picture(c, size) {
    var now = performance.now(), quiet = now - stirred > 110;
    if (!next) {
      var f = shot && Math.pow(2, view.z - shot.z), zoomed = shot && Math.abs(view.z - shot.z) > .001;
      var room = shot && Math.min(shot.w * f / 2 - W / 2 - Math.abs(view.x - shot.x) * size, shot.h * f / 2 - H / 2 - Math.abs(view.y - shot.y) * size);
      if (!shot || !zoomed && room < shot.pad / 2 || zoomed && (quiet || room < 0 || Math.abs(view.z - shot.z) > 1) || dirty && (quiet || now - made > 400)) begin(c);
      else if (zoomed || dirty) { clearTimeout(picture.t); picture.t = setTimeout(move, 60); }
    } else {
      // Showing a square, under what covers it again, has the browser draw it.
      for (var i = quiet ? 4 : 1; i && next.todo.length && performance.now() - now < (quiet ? 12 : 6); i--) ctx.drawImage(square().k, 0, 0, 32, 32);
      ctx.fillStyle = c.back; ctx.fillRect(0, 0, 33, 33);
      if (!next.todo.length) {
        if (shot) spare = shot.done.map(function (q) { return q.k; });
        shot = next; next = null; made = now;
      }
    }
    if (next || dirty || Math.abs(view.z - shot.z) > .001) move();
    var p = shot || next, k = Math.pow(2, view.z - p.z), x = (p.x - view.x) * size + (W - p.w * k) / 2, y = (p.y - view.y) * size + (H - p.h * k) / 2;
    if (k === 1) { x = Math.round(x * dpr) / dpr; y = Math.round(y * dpr) / dpr; }
    p.done.forEach(function (q) { var l = x + q.x * k, t = y + q.y * k, s = q.s * k; if (l < W && t < H && l + s > 0 && t + s > 0) ctx.drawImage(q.k, l, t, s, s); });
  }
  function paint() {
    var c = colours(), size = px(), ox = view.x * size - W / 2, oy = view.y * size - H / 2;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.fillStyle = c.back; ctx.fillRect(0, 0, W, H);
    if (map) picture(c, size);
    if (!map) routes(ctx, { ox: ox, oy: oy, size: size }, c);
    place(size, ox, oy);
    var lat = toLat(view.y), per = 40075 * Math.cos(lat * Math.PI / 180) / size, bar = $("[data-map-scale]"), FOOT = .0003048,
      nice = (metric ? [.01, .02, .05, .1, .2, .5, 1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000].map(function (v) { return [v, v < 1 ? v * 1000 + " m" : v + " km"]; })
        : [20, 50, 100, 200, 500, 1000].map(function (v) { return [v * FOOT, v + " feet"]; }).concat([.5, 1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000].map(function (v) { return [v * MILE, v + (v === 1 ? " mile" : " miles")]; }))).filter(function (v, i) { return !i || v[0] / per <= 110; }).pop();
    bar.textContent = nice[1]; bar.style.width = nice[0] / per + "px";
    extra.forEach(function (fn) { fn(); });
    tidy();
  }
  // glow marks the trail that was picked.
  function glow(g, r, c) {
    g.save(); g.globalAlpha = .65; g.strokeStyle = c.glow; g.lineWidth = 9; g.lineCap = g.lineJoin = "round"; g.setLineDash([]); trace(g, r, found.lines); g.restore();
  }
  function trace(g, r, lines) {
    g.beginPath(); lines.forEach(function (l) { for (var i = 0; i < l.length; i += 2) g[i ? "lineTo" : "moveTo"](l[i] * r.size - r.ox, l[i + 1] * r.size - r.oy); }); g.stroke();
  }
  // course draws a line that people added, with an edge to stand out.
  function course(g, r, c, lines, strong) {
    g.save(); g.lineCap = g.lineJoin = "round"; g.setLineDash([]);
    g.strokeStyle = c.halo; g.lineWidth = strong ? 9 : 7; trace(g, r, lines);
    g.strokeStyle = c.route; g.lineWidth = strong ? 5 : 3.5; trace(g, r, lines); g.restore();
  }
  function routes(g, r, c) { pins.forEach(function (p) { if (p.lines) course(g, r, c, p.lines, p === shown); }); }
  // sign draws a symbol about 14 wide, with a pale edge to stand out.
  function sign(g, kind, x, y, c) {
    g.save(); g.translate(x, y); g.lineJoin = "round"; g.lineCap = "round"; g.setLineDash([]);
    var ink = kind === "water" || kind === "spring" ? c.drop : kind === "peak" ? c.track : c.sign;
    function shape(path, hollow) {
      g.beginPath(); path(); g.strokeStyle = c.halo; g.lineWidth = 4; g.stroke();
      if (hollow) { g.fillStyle = c.halo; g.fill(); g.strokeStyle = ink; g.lineWidth = 1.7; g.stroke(); } else { g.fillStyle = ink; g.fill(); }
    }
    function poly(p) { return function () { for (var i = 0; i < p.length; i += 2) g[i ? "lineTo" : "moveTo"](p[i], p[i + 1]); g.closePath(); }; }
    function word(t) { shape(function () { g.rect(-7, -7, 14, 14); }); g.fillStyle = c.halo; g.font = "700 " + (t.length > 1 ? 8 : 11) + "px system-ui, sans-serif"; g.textAlign = "center"; g.textBaseline = "middle"; g.fillText(t, 0, .7); }
    if (kind === "peak") shape(poly([0, -6, 6.5, 5, -6.5, 5]));
    else if (kind === "camp") { shape(poly([0, -7, 8, 6, -8, 6])); g.fillStyle = c.halo; g.beginPath(); poly([0, -1, 3, 6, -3, 6])(); g.fill(); }
    else if (kind === "water" || kind === "spring") shape(function () { g.moveTo(0, -8); g.bezierCurveTo(3, -3, 5.5, 0, 5.5, 2.5); g.arc(0, 2.5, 5.5, 0, Math.PI); g.bezierCurveTo(-5.5, 0, -3, -3, 0, -8); g.closePath(); }, kind === "spring");
    else if (kind === "shelter") shape(poly([0, -7, 8, 0, 5.5, 0, 5.5, 6, -5.5, 6, -5.5, 0, -8, 0]));
    else if (kind === "view") shape(function () { for (var i = 0; i < 10; i++) { var a = Math.PI * i / 5 - Math.PI / 2, r = i % 2 ? 3 : 7.5; g[i ? "lineTo" : "moveTo"](Math.cos(a) * r, Math.sin(a) * r); } g.closePath(); });
    else if (kind === "trailhead") shape(poly([-1.5, 8, -1.5, 1.5, -7, 1.5, -7, -5.5, 4, -5.5, 8, -2, 4, 1.5, 1.5, 1.5, 1.5, 8]));
    else if (kind === "picnic") shape(poly([-4.5, -4, 4.5, -4, 4.5, -2, 2.5, -2, 3.6, 0, 7.5, 0, 7.5, 2, 4.7, 2, 6.5, 5.5, 4, 5.5, 2, 2, -2, 2, -4, 5.5, -6.5, 5.5, -4.7, 2, -7.5, 2, -7.5, 0, -3.6, 0, -2.5, -2, -4.5, -2]));
    else word(kind === "wc" ? "WC" : kind === "ranger" ? "R" : "P");
    g.restore();
  }
  function label(g, names, c, edge) { words(g, names, c, edge).forEach(function (l) { l.draw(g); }); }
  // words finds room for the names, and tells how to draw each.
  function words(g, names, c, edge) {
    var out = [], taken = [], seen = {};
    function free(x, y, w, h) {
      if (edge && (x - w / 2 < 0 || y - h / 2 < 0 || x + w / 2 > edge.w || y + h / 2 > edge.h)) return false;
      if (taken.some(function (o) { return Math.abs(o.x - x) * 2 < o.w + w && Math.abs(o.y - y) * 2 < o.h + h; })) return false;
      return true;
    }
    names.sort(function (a, b) { return b.l.rank - a.l.rank; });
    g.textBaseline = "middle";
    names.forEach(function (n) {
      var l = n.l, size = l.layer === "places" ? (l.big ? 15 : 12.5) : l.layer === "trails" ? 12 : 11.5, x = n.x, y = n.y;
      if (l.pin || l.sign) {
        if (!l.pin && !free(x, y, 15, 15)) return;
        (function (x, y) { out.push({ x: x, y: y, r: 20, draw: function (g) { if (l.pin) l.pin(g, x, y); else sign(g, l.sign, x, y, c); } }); })(x, y);
        n.shown = true; taken.push({ x: x, y: y, w: 17, h: 17 }); y += 18;
        if (!l.t) return;
      }
      g.textAlign = "center";
      g.font = (l.big || l.pin ? "600 " : l.layer === "trails" ? "italic 600 " : "") + size + "px system-ui, sans-serif";
      if (!l.wide) l.wide = g.measureText(l.t).width + 8;
      var w = l.wide, a = l.angle || 0, bw = Math.abs(Math.cos(a)) * w + Math.abs(Math.sin(a)) * size, bh = Math.abs(Math.sin(a)) * w + Math.abs(Math.cos(a)) * size * 1.4, near = seen[l.t] || [];
      if (!l.pin && near.some(function (o) { return Math.abs(o.x - x) + Math.abs(o.y - y) < 260; })) return;
      if (l.pin || l.sign) { // below it, or else above, right or left
        var spots = [[x, y], [x, y - 36], [x + bw / 2 + 10, y - 18], [x - bw / 2 - 10, y - 18]].filter(function (o) { return free(o[0], o[1], bw, bh); });
        if (spots.length) { x = spots[0][0]; y = spots[0][1]; }
      }
      if (!free(x, y, bw, bh)) return;
      taken.push({ x: x, y: y, w: bw, h: bh }); near.push({ x: x, y: y }); seen[l.t] = near;
      var font = g.font;
      out.push({ x: x, y: y, r: w / 2 + 16, draw: function (g) {
        g.save(); g.translate(x, y); g.rotate(a); if (l.layer === "trails") g.translate(0, -10); // beside the line
        g.font = font; g.textAlign = "center"; g.textBaseline = "middle"; g.lineJoin = "round"; g.setLineDash([]);
        g.strokeStyle = c.halo; g.lineWidth = 3; g.strokeText(l.t, 0, 0);
        g.fillStyle = l.layer === "water" ? c.sea : l.layer === "trails" ? c[l.kind] : c.text; g.fillText(l.t, 0, 0);
        g.restore();
      } });
    });
    return out;
  }

  // --- Picking a trail ------------------------------------------------------
  // trailNear finds the trail closest to a point on the screen.
  function trailNear(sx, sy) {
    if (!map) return null;
    var size = px(), tz = depth(view.z), n = Math.pow(2, tz), side = size / n, k = side / 4096, wx = view.x * size - W / 2 + sx, wy = view.y * size - H / 2 + sy, best = null, reach = 16;
    for (var x = Math.floor((wx - reach) / side); x <= Math.floor((wx + reach) / side); x++) for (var y = Math.floor((wy - reach) / side); y <= Math.floor((wy + reach) / side); y++) {
      var t = tiles[tz + "/" + x + "/" + y]; if (!t || !t.data) continue;
      var px0 = (wx - x * side) / k, py0 = (wy - y * side) / k;
      t.data.trails.forEach(function (r) {
        r.lines.forEach(function (l) {
          for (var i = 2; i < l.length; i += 2) {
            var ax = l[i - 2], ay = l[i - 1], dx = l[i] - ax, dy = l[i + 1] - ay, q = dx * dx + dy * dy, u = q ? Math.max(0, Math.min(1, ((px0 - ax) * dx + (py0 - ay) * dy) / q)) : 0;
            var d = Math.sqrt(Math.pow(ax + u * dx - px0, 2) + Math.pow(ay + u * dy - py0, 2)) * k - (r.t ? 3 : 0); // a named one wins a close call
            if (d < reach && (!best || d < best.d)) best = { d: d, t: r.t, kind: r.kind, x: (x + (ax + u * dx) / 4096) / n, y: (y + (ay + u * dy) / 4096) / n };
          }
        });
      });
    }
    return best;
  }
  // clip keeps the part of a line piece inside a tile, or returns null.
  function clip(a, b, c, d) {
    var u0 = 0, u1 = 1, dx = c - a, dy = d - b, p = [-dx, dx, -dy, dy], q = [a, 4096 - a, b, 4096 - b];
    for (var i = 0; i < 4; i++) {
      if (!p[i]) { if (q[i] < 0) return null; continue; }
      var r = q[i] / p[i];
      if (p[i] < 0) { if (r > u1) return null; if (r > u0) u0 = r; } else { if (r < u0) return null; if (r < u1) u1 = r; }
    }
    return [a + u0 * dx, b + u0 * dy, a + u1 * dx, b + u1 * dy];
  }
  // follow collects a named trail from tile to tile, as far as it goes.
  function follow(hit) {
    var tz = map.max, n = Math.pow(2, tz), m = map, todo = [[Math.floor(hit.x * n), Math.floor(hit.y * n)]], done = {}, count = 0, out = { t: hit.t, kind: hit.kind, lines: [], km: 0, cut: false };
    done[todo[0]] = 1; busy++;
    function step() {
      var c = todo.shift();
      if (!c || map !== m) return out;
      if (++count > 500) { out.cut = true; return out; }
      var x = c[0], y = c[1];
      return tile(tz, x, y).wait.then(function (d) {
        var on = {};
        if (!d) { out.cut = true; return step(); }
        d.trails.forEach(function (r) {
          if (r.t !== hit.t) return;
          r.lines.forEach(function (l) {
            var run = null;
            for (var i = 2; i < l.length; i += 2) {
              var s = clip(l[i - 2], l[i - 1], l[i], l[i + 1]);
              if (!s || (s[0] === s[2] && s[1] === s[3])) { run = null; continue; }
              var ax = (x + s[0] / 4096) / n, ay = (y + s[1] / 4096) / n, bx = (x + s[2] / 4096) / n, by = (y + s[3] / 4096) / n;
              if (!run || run[run.length - 2] !== ax || run[run.length - 1] !== ay) { run = [ax, ay]; out.lines.push(run); }
              run.push(bx, by);
              out.km += Math.sqrt(Math.pow(bx - ax, 2) + Math.pow(by - ay, 2)) * 40075.017 * Math.cos(toLat((ay + by) / 2) * Math.PI / 180);
              [[s[0], s[1]], [s[2], s[3]]].forEach(function (e) { if (e[0] < 1) on["-1,0"] = 1; if (e[0] > 4095) on["1,0"] = 1; if (e[1] < 1) on["0,-1"] = 1; if (e[1] > 4095) on["0,1"] = 1; });
            }
          });
        });
        Object.keys(on).forEach(function (k) { var v = k.split(","), next = [x + Number(v[0]), y + Number(v[1])]; if (!done[next]) { done[next] = 1; todo.push(next); } });
        return step();
      });
    }
    return Promise.resolve().then(step).then(function (r) { busy--; return r; }, function (e) { busy--; throw e; });
  }
  // --- Lines as text -----------------------------------------------------
  // Each part is an encoded polyline with five decimals, about a metre.
  function pack(lines) {
    return lines.map(function (l) {
      var t = "", a = 0, b = 0;
      function num(v) { v = v < 0 ? -v * 2 - 1 : v * 2; while (v >= 32) { t += String.fromCharCode(v % 32 + 95); v = Math.floor(v / 32); } t += String.fromCharCode(v + 63); }
      for (var i = 0; i < l.length; i += 2) { var y = Math.round(toLat(l[i + 1]) * 1e5), x = Math.round(toLon(l[i]) * 1e5); num(y - a); num(x - b); a = y; b = x; }
      return t;
    }).join(" ");
  }
  function unpack(t) {
    return String(t || "").split(" ").filter(Boolean).map(function (f) {
      var l = [], i = 0, a = 0, b = 0;
      function num() { var v = 0, m = 1, c; do { c = f.charCodeAt(i++) - 63; v += c % 32 * m; m *= 32; } while (c >= 32 && i < f.length); return v % 2 ? -(v + 1) / 2 : v / 2; }
      while (i < f.length) { a += num(); b += num(); l.push(toX(b / 1e5), toY(a / 1e5)); }
      return l;
    }).filter(function (l) { return l.length >= 4 && l.every(isFinite); });
  }
  function long(lines) {
    return lines.reduce(function (n, l) { for (var i = 2; i < l.length; i += 2) n += far({ lat: toLat(l[i - 1]), lon: toLon(l[i - 2]) }, { lat: toLat(l[i + 1]), lon: toLon(l[i]) }); return n; }, 0);
  }
  // join puts pieces that meet end to end together. A trail comes in many.
  function join(lines) {
    var ends = {}, used = [], key = function (l, end) { return (end ? l[l.length - 2] : l[0]).toFixed(8) + "," + (end ? l[l.length - 1] : l[1]).toFixed(8); }, out = [];
    lines.forEach(function (l, i) { [0, 1].forEach(function (e) { (ends[key(l, e)] = ends[key(l, e)] || []).push(i); }); });
    function flip(l) { var o = []; for (var i = l.length - 2; i >= 0; i -= 2) o.push(l[i], l[i + 1]); return o; }
    function grow(l) {
      for (;;) {
        var k = key(l, 1), all = ends[k], next = all && all.length === 2 ? all.filter(function (i) { return !used[i]; })[0] : undefined;
        if (next === undefined) return l;
        used[next] = true; var m = lines[next]; if (key(m, 0) !== k) m = flip(m); l = l.concat(m.slice(2));
      }
    }
    lines.forEach(function (l, i) { if (used[i]) return; used[i] = true; out.push(flip(grow(flip(grow(l.slice()))))); });
    return out;
  }
  function bounds(lines) {
    var o = { x0: 1, x1: 0, y0: 1, y1: 0 };
    lines.forEach(function (l) { for (var i = 0; i < l.length; i += 2) { o.x0 = Math.min(o.x0, l[i]); o.x1 = Math.max(o.x1, l[i]); o.y0 = Math.min(o.y0, l[i + 1]); o.y1 = Math.max(o.y1, l[i + 1]); } });
    return o;
  }
  function show(b, most) { view = { x: (b.x0 + b.x1) / 2, y: (b.y0 + b.y1) / 2, z: Math.min(most || 16, Math.log(Math.min(W / Math.max(1e-8, b.x1 - b.x0), H / Math.max(1e-8, b.y1 - b.y0)) * .85 / SIZE) / Math.LN2) }; fix(); }
  function xml(t) { return t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"); }
  function gpx(f) {
    return '<?xml version="1.0" encoding="UTF-8"?>\n<gpx version="1.1" creator="OpenOutpost" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>' + xml(f.t) + "</name>" + f.lines.map(function (l) {
      var s = "<trkseg>"; for (var i = 0; i < l.length; i += 2) s += '<trkpt lat="' + toLat(l[i + 1]).toFixed(6) + '" lon="' + toLon(l[i]).toFixed(6) + '"/>'; return s + "</trkseg>";
    }).join("") + "</trk></gpx>\n";
  }
  function asFile(f) { return el("a", "Save as .gpx", { className: "button", download: (f.t.replace(/[^\w -]+/g, "").trim() || "trail") + ".gpx", href: URL.createObjectURL(new Blob([gpx(f)], { type: "application/gpx+xml" })) }); }
  function showTrail(hit) {
    var top = el("div", "", { className: "trail" }), line = el("p", TRAILS[hit.kind] + "."), first = picked.firstChild;
    top.appendChild(el("strong", hit.t || "Trail without a name")); top.appendChild(line); picked.insertBefore(top, first);
    if (!hit.t) return;
    line.textContent += " Measuring…";
    follow(hit).then(function (f) {
      if (!top.parentNode) return;
      found = f; draw();
      line.textContent = TRAILS[hit.kind] + ". About " + km(f.km) + " in all" + (f.cut ? " on this map, and it goes on past the edge" : "") + ". Branches with the same name are counted.";
      var all = el("button", "Show all of it", { type: "button" });
      all.onclick = function () { show(bounds(f.lines)); };
      f.lines = join(f.lines);
      [all, asFile(f), api.reuse && el("button", "Use it in a route", { type: "button", onclick: function () { api.reuse(f); } })].forEach(function (b) { if (b) { top.appendChild(b); top.appendChild(doc.createTextNode(" ")); } });
    }).catch(function () { line.textContent = TRAILS[hit.kind] + ". It could not be measured, because part of the map did not load."; });
  }

  // --- Places --------------------------------------------------------------
  var pins = [], shown = null;
  function reveal(p) { if (p.lines) show(bounds(p.lines)); else go(p.lat, p.lon, Math.max(view.z, 14)); pick(p); }
  Array.prototype.forEach.call(doc.querySelectorAll("[data-places] li"), function (li) {
    var a = li.querySelector("a"), p = { lat: Number(li.getAttribute("data-lat")), lon: Number(li.getAttribute("data-lon")), name: a.textContent, url: a.getAttribute("href"), kind: li.querySelector(".cat").textContent };
    if (li.getAttribute("data-line")) { p.lines = unpack(li.getAttribute("data-line")); if (!p.lines.length) delete p.lines; }
    p.el = el("button", li.getAttribute("data-letter"), { type: "button", className: "pin k-" + li.getAttribute("data-kind"), title: p.name });
    p.el.setAttribute("aria-label", p.name + ", " + p.kind);
    p.el.onclick = function (e) { e.stopPropagation(); pick(p); };
    pins.push(p); marks.appendChild(p.el);
    var show = el("button", "Show on the map", { type: "button", className: "quiet" });
    show.onclick = function () { reveal(p); box.scrollIntoView({ block: "nearest" }); };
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
    picked.textContent = ""; picked.hidden = false; found = null; shown = p.lines ? p : null;
    spot = p.url ? null : p; cross.hidden = !spot;
    if (p.url) picked.appendChild(el("a", p.name, { href: p.url })); else picked.appendChild(el("strong", "This spot"));
    var from = me && p !== me ? { lat: me.lat, lon: me.lon, name: "you" } : last && last !== p ? last : null;
    picked.appendChild(el("p", (p.kind ? p.kind + ". " : "") + p.lat.toFixed(5) + ", " + p.lon.toFixed(5) + (from ? ". " + km(far(from, p)) + " " + way(from, p) + " of " + from.name + ", in a straight line" : "") + "."));
    if (p.lines) {
      picked.insertBefore(el("p", km(long(p.lines)) + " long. It starts here:"), picked.lastChild);
      var whole = el("button", "Show all of it", { type: "button" }); whole.onclick = function () { show(bounds(p.lines)); };
      picked.appendChild(whole); picked.appendChild(doc.createTextNode(" ")); picked.appendChild(asFile({ t: p.name, lines: p.lines }));
    }
    if (p.url) last = p;
    else {
      var b = el("button", "Mark a place here", { type: "button" });
      b.onclick = function () {
        var f = $("[data-place-form]");
        f.elements.lat.value = p.lat.toFixed(5); f.elements.lon.value = p.lon.toFixed(5);
        if (api.unline) api.unline();
        full(false, function () { f.scrollIntoView(); f.elements.title.focus({ preventScroll: true }); });
      };
      picked.appendChild(b);
    }
    // In full screen it takes room from the map.
    var shut = el("button", "Close", { type: "button" }); shut.setAttribute("data-pick-close", "");
    shut.onclick = function () { picked.hidden = true; spot = shown = found = null; cross.hidden = true; draw(); };
    picked.appendChild(doc.createTextNode(" ")); picked.appendChild(shut);
    draw();
  }

  // --- Moving about ----------------------------------------------------------
  function fix() {
    view.z = Math.max(0, Math.min(MAXZOOM, view.z)); view.x = Math.max(0, Math.min(1, view.x)); view.y = Math.max(0, Math.min(1, view.y));
    stirred = performance.now(); move(); clearTimeout(fix.t); if (!CUT) fix.t = setTimeout(function () { keep("mapview", view); }, 400);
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
    clearTimeout(hold); hold = setTimeout(function () { if (!moved && !api.tap) { moved = true; pick(at(p.x, p.y)); } }, 600);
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
  // What people added is on top, so it is found first.
  function routeNear(sx, sy) {
    var s = px(), ox = view.x * s - W / 2, oy = view.y * s - H / 2, best = null, near = 14;
    pins.forEach(function (p) {
      (p.lines || []).forEach(function (l) {
        for (var i = 2; i < l.length; i += 2) {
          var ax = l[i - 2] * s - ox, ay = l[i - 1] * s - oy, dx = l[i] * s - ox - ax, dy = l[i + 1] * s - oy - ay, q = dx * dx + dy * dy, u = q ? Math.max(0, Math.min(1, ((sx - ax) * dx + (sy - ay) * dy) / q)) : 0;
          var d = Math.sqrt(Math.pow(ax + u * dx - sx, 2) + Math.pow(ay + u * dy - sy, 2)); if (d < near) { near = d; best = p; }
        }
      });
    });
    return best;
  }
  function tapped(x, y) {
    if (api.tap) { api.tap(at(x, y)); return; }
    var own = routeNear(x, y), hit = !own && trailNear(x, y);
    pick(own || at(x, y)); if (hit) showTrail(hit);
  }
  function lift(e) {
    var f = fingers[e.pointerId]; if (!f) return;
    delete fingers[e.pointerId]; pinch = spread(); clearTimeout(hold);
    if (!moved && e.type === "pointerup") tapped(f.x, f.y);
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
    else if (k === "+" || k === "=") view.z += .5; else if (k === "-") view.z -= .5; else if (k === "Enter") { tapped(W / 2, H / 2); return; } else return;
    e.preventDefault(); fix();
  });
  Array.prototype.forEach.call(box.querySelectorAll("[data-zoom]"), function (b) { b.onclick = function () { zoomAt(Number(b.getAttribute("data-zoom")), W / 2, H / 2); }; });
  if (navigator.geolocation && window.isSecureContext) {
    var loc = $("[data-locate]"); loc.hidden = false;
    loc.onclick = function () {
      navigator.geolocation.getCurrentPosition(function (p) { me = { lat: p.coords.latitude, lon: p.coords.longitude }; go(me.lat, me.lon, Math.max(CUT ? 9 : 14, view.z)); if (api.located) api.located(me); },
        function () { picked.hidden = false; picked.textContent = "This device could not tell where it is."; }, { enableHighAccuracy: true, timeout: 30000 });
    };
  }
  var hint = $("[data-map-hint]"); if (hint) { hint.hidden = false; hint.textContent = "Tap the map and choose “Mark a place here” to fill in the position."; }

  // --- Saving a map on this device ---------------------------------------
  var save = $("[data-map-save]"), status = $("[data-map-status]");
  function mega(n) { return n < 1e6 ? Math.round(n / 1000) + " KB" : Math.round(n / 1e6) + " MB"; }
  function openFrom(m) { return "/files/" + m.path.split("/").map(encodeURIComponent).join("/"); }
  function saveState() {
    var give = $("[data-map-give]");
    if (give && map) {
      give.hidden = !!map.base; give.download = (map.title.replace(/[^\w -]+/g, "").trim() || "map") + ".pmtiles";
      if (give.href.indexOf("blob:") === 0) URL.revokeObjectURL(give.href);
      give.href = held && held.file ? URL.createObjectURL(held.file) : openFrom(map); if (map.own && !held) give.hidden = true;
    }
    if (map && map.own && save) { save.hidden = false; save.textContent = "Remove this map from this device"; return; }
    if (!save || !map || !window.isSecureContext || !("caches" in window) || !window.DecompressionStream) return;
    save.hidden = false;
    save.textContent = !held ? "Save this map on this device (" + mega(map.size) + ")" : held.version === map.version ? "Remove this map from this device" : "Update the saved map (" + mega(map.size) + ")";
  }
  if (save) save.onclick = function () {
    var m = map, l = load("maps", {});
    if (m.own || held && held.version === m.version) {
      window.outpost.cache("maps").then(function (c) { return c["delete"](heldKey(m)); }).then(function () {
        delete l[m.path]; keep("maps", l); held = null; status.textContent = "";
        if (m.own) { drop(m); location.hash = ""; location.reload(); return; }
        saveState();
      });
      return;
    }
    save.disabled = true; status.textContent = "Saving…";
    if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
    fetch(openFrom(m)).then(function (r) { if (!r.ok) throw 0; return window.outpost.cache("maps").then(function (c) { return c.put(heldKey(m), r); }); })
      .then(function () { var i = load("mapinfo", {}); i[m.path] = m; keep("mapinfo", i); l[m.path] = m.version; keep("maps", l); return openHeld(m); })
      .then(function (h) { return window.outpost.keepPage("/maps").then(function () { return h; }); })
      .then(function (h) { if (!h) throw 0; held = h; status.textContent = "Saved. It opens here without the outpost."; })
      .catch(function () { status.textContent = "The map could not be saved. This browser may be short of space, or the outpost is out of range."; })
      .then(function () { save.disabled = false; saveState(); });
  };

  // Maps that came from another phone, or out of a parcel.
  var other = $("[data-map-open]"), picker = $("[data-map-pick]");
  function option(m) { if (picker) { picker.appendChild(el("option", m.title, { value: m.path })); picker.parentNode.hidden = false; } }
  function drop(m) { keep("ownmaps", load("ownmaps", []).filter(function (x) { return x.path !== m.path; })); }
  // The page may have been kept before a map was made that is saved here.
  if (!CUT) Object.keys(load("mapinfo", {})).forEach(function (k) {
    if (!load("maps", {})[k] || maps.some(function (x) { return x.path === k; })) return;
    var m = load("mapinfo", {})[k]; maps.push(m); option(m);
  });
  if (!CUT) load("ownmaps", []).forEach(function (m) { maps.push(m); option(m); });
  if (other && window.isSecureContext && "caches" in window && window.DecompressionStream) {
    $("[data-map-open-box]").hidden = false;
    other.onchange = function () {
      var f = other.files[0]; if (!f) return;
      var name = f.name.replace(/\.pmtiles.*$/i, "").replace(/[-_]+/g, " ") || "Map", m = { path: "own/" + name, title: name + " (on this device)", own: true };
      status.textContent = "Saving…";
      openFile(f).then(function (h) {
        ["max", "box", "zoom", "lat", "lon"].forEach(function (k) { m[k] = h[k]; }); m.size = f.size; m.version = "own";
        if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
        return window.outpost.cache("maps").then(function (c) { return c.put(heldKey(m), new Response(f)); }).then(function () { return window.outpost.keepPage("/maps"); }).then(function () {
          keep("ownmaps", load("ownmaps", []).filter(function (x) { return x.path !== m.path; }).concat([m]));
          var known = maps.some(function (x) { return x.path === m.path; }); maps = maps.filter(function (x) { return x.path !== m.path; }).concat([m]); if (!known) option(m);
          status.textContent = "Saved. It opens here without the outpost."; choose(m.path);
        });
      }).catch(function (e) { status.textContent = e && e.message === "not a map" ? "This is not a map this app can show. It has to be a .pmtiles file." : "The map could not be saved. This browser may be short of space."; });
      other.value = "";
    };
  }

  function choose(path, stay) {
    map = maps.filter(function (m) { return m.path === path; })[0] || maps[0] || null;
    tiles = {}; held = null; found = null; forget();
    if (!map) { draw(); return; }
    if (map.own) map.credit = "© OpenStreetMap";
    $("[data-map-credit]").textContent = map.credit || "© OpenStreetMap";
    if ($("[data-map-pick]")) $("[data-map-pick]").value = map.path;
    if (!stay && map.box) go(map.lat, map.lon, Math.min(13, map.zoom || 11));
    var m = map; map = null; // nothing is fetched before it is known what is saved here
    openHeld(m).then(function (h) {
      if (m.own && !h) { drop(m); maps = maps.filter(function (x) { return x !== m; }); status.textContent = "That map is no longer on this device."; if (maps.length) choose(); return; }
      if (m.own && !m.box) { // out of a parcel, and opened for the first time
        ["max", "box", "zoom", "lat", "lon"].forEach(function (k) { m[k] = h[k]; });
        keep("ownmaps", load("ownmaps", []).map(function (x) { return x.path === m.path ? m : x; }));
        go(m.lat, m.lon, Math.min(13, m.zoom || 11));
      }
      map = m; held = h; saveState(); draw(); if (api.chosen) api.chosen(m);
    });
  }
  if ($("[data-map-pick]")) $("[data-map-pick]").onchange = function () { chosen = true; choose(this.value); };
  function fromHash() {
    var m = /^#at=(-?[\d.]+),(-?[\d.]+)/.exec(location.hash), s = /^#show=(\w+)/.exec(location.hash), f = /^#map=(.+)/.exec(location.hash);
    var route = s && pins.filter(function (p) { return p.url === "/maps/place/" + s[1]; })[0];
    if (route) {
      var over = maps.filter(function (x) { return x.box && route.lon >= x.box[0] && route.lon <= x.box[2] && route.lat >= x.box[1] && route.lat <= x.box[3]; })[0];
      reveal(route); if (!map || over) choose(over && over.path, true);
      return true;
    }
    if (m) {
      var lat = Number(m[1]), lon = Number(m[2]), on = maps.filter(function (x) { return x.box && lon >= x.box[0] && lon <= x.box[2] && lat >= x.box[1] && lat <= x.box[3]; })[0];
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
  var styles = $("[data-map-style]");
  if (CUT) style = "street";
  if (styles) { styles.value = style; styles.onchange = function () { style = this.value; keep("mapstyle", style); draw(); }; }
  var units = $("[data-map-units]");
  function lengths() { Array.prototype.forEach.call(doc.querySelectorAll("[data-km]"), function (e) { e.textContent = km(Number(e.getAttribute("data-km"))); }); }
  lengths();
  if (units) { units.value = metric ? "km" : "mi"; units.onchange = function () { metric = this.value === "km"; doc.cookie = "units=" + this.value + ";path=/;max-age=157680000;samesite=lax"; tiles = {}; lengths(); picked.hidden = true; if (api.units) api.units(); draw(); }; }
  // frame is a box on the map that can be moved and stretched. area gives its
  // sides on the square from 0 to 1, and may be changed here.
  function frame(area, changed) {
    var f = el("div", "", { className: "print-frame", hidden: true });
    f.cells = el("div", "", { className: "print-cells" }); f.appendChild(f.cells);
    [["move", "Move the area"], ["nw", "Top left corner"], ["ne", "Top right corner"], ["sw", "Bottom left corner"], ["se", "Bottom right corner"]].forEach(function (g) {
      var b = el("button", g[0] === "move" ? "✥" : "", { type: "button", className: "grip g-" + g[0] }), from = null;
      b.setAttribute("aria-label", g[1] + ". Drag it, or use the arrow keys."); f.appendChild(b);
      function shift(dx, dy) {
        var s = px(), a = area(), min = 40 / s; dx /= s; dy /= s;
        if (g[0] === "move") { a.x0 += dx; a.x1 += dx; a.y0 += dy; a.y1 += dy; }
        else {
          if (g[0].charAt(1) === "w") a.x0 = Math.min(a.x0 + dx, a.x1 - min); else a.x1 = Math.max(a.x1 + dx, a.x0 + min);
          if (g[0].charAt(0) === "n") a.y0 = Math.min(a.y0 + dy, a.y1 - min); else a.y1 = Math.max(a.y1 + dy, a.y0 + min);
        }
        a.y0 = Math.max(0, a.y0); a.y1 = Math.min(1, a.y1); changed();
      }
      b.addEventListener("pointerdown", function (e) { e.preventDefault(); e.stopPropagation(); b.focus(); from = { x: e.clientX, y: e.clientY }; try { b.setPointerCapture(e.pointerId); } catch (x) {} });
      b.addEventListener("pointermove", function (e) { if (!from) return; shift(e.clientX - from.x, e.clientY - from.y); from = { x: e.clientX, y: e.clientY }; });
      ["pointerup", "pointercancel"].forEach(function (t) { b.addEventListener(t, function () { from = null; }); });
      b.addEventListener("keydown", function (e) {
        var d = { ArrowLeft: [-12, 0], ArrowRight: [12, 0], ArrowUp: [0, -12], ArrowDown: [0, 12] }[e.key];
        if (d) { e.preventDefault(); shift(d[0], d[1]); }
      });
    });
    box.appendChild(f); return f;
  }
  // For the tools around the map, in files of their own.
  window.outpostMap = {
    api: api, frame: frame, km: km, metric: function () { return metric; }, far: far, pack: pack, unpack: unpack, long: long, bounds: bounds, show: show, course: course, routes: routes, gpx: gpx, asFile: asFile, paper: colours,
    choose: choose, go: go, clip: clip, resize: size,
    box: box, el: el, load: load, keep: keep, toX: toX, toY: toY, toLon: toLon, toLat: toLat, render: render, label: label, sign: sign, tile: tile, pins: pins,
    signs: SIGNS, trails: TRAILS, rules: RULES, colours: { colour: LIGHT, black: INK }, width: width, SIZE: SIZE, extra: extra, draw: move,
    now: function () { return { map: map, view: view, w: W, h: H }; }, hold: function (on) { busy += on ? 1 : -1; }
  };
  // --- Full screen -----------------------------------------------------------
  // The map fills the window, with what goes with it below. Where a browser
  // can, its own bars go too. Phones by Apple cannot.
  var stage = $("[data-map-stage]"), filler = $("[data-map-full]"), root = doc.documentElement, isFull = false;
  function settle() {
    var rest = 0;
    if (isFull) Array.prototype.forEach.call(stage.children, function (e) { if (e !== box) rest += e.offsetHeight; });
    box.style.height = isFull ? Math.max(120, window.innerHeight - rest) + "px" : ""; size();
  }
  // then runs once the page is back, as nothing else can be reached before.
  var after = null;
  function full(on, then) {
    if (!stage || on === isFull) { if (then) then(); return; }
    isFull = on; root.classList.toggle("map-full", on);
    var t = on ? "Leave full screen" : "Full screen"; filler.setAttribute("aria-label", t); filler.title = t;
    var now = doc.fullscreenElement;
    try {
      var p = on ? stage.requestFullscreen && stage.requestFullscreen() : now === stage && doc.exitFullscreen();
      if (p && p.catch) p.catch(function () {});
    } catch (e) {}
    settle(); if (!on) box.scrollIntoView({ block: "nearest" });
    if (then) { if (now) after = then; else then(); }
  }
  api.full = full;
  if (stage && filler) {
    filler.hidden = false; filler.onclick = function () { full(!isFull); };
    doc.addEventListener("fullscreenchange", function () { if (!doc.fullscreenElement) full(false); settle(); if (doc.fullscreenElement) return; var f = after; after = null; if (f) f(); else box.scrollIntoView({ block: "nearest" }); });
    doc.addEventListener("keydown", function (e) { if (e.key === "Escape" && isFull) full(false); });
    if (window.ResizeObserver) { var seen = new ResizeObserver(function () { if (isFull) settle(); }); Array.prototype.forEach.call(stage.children, function (e) { if (e !== box) seen.observe(e); }); }
  }
  size(); window.addEventListener("resize", function () { if (isFull) settle(); else size(); }); window.addEventListener("hashchange", fromHash);
  if (window.MutationObserver) new MutationObserver(draw).observe(doc.documentElement, { attributes: true });
  if (!CUT && !fromHash()) {
    var was = load("mapview", null);
    if (was && typeof was.x === "number") { view = was; choose(maps[0] && maps[0].path, true); }
    else { choose(maps[0] && maps[0].path); if (!maps.length) fit(); }
  }
})();
