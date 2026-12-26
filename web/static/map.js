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
  var LIGHT = { back: "#dfe5e6", land: "#f6f3ec", green: "#d8e6cd", built: "#efeae0", health: "#f3dcd8", sand: "#f2e8c6", water: "#a9cbdc", building: "#dfd6c8", quiet: "#7fa3b5", path: "#a08a6a", foot: "#b0361f", track: "#7a4f12", bike: "#1f63ad", horse: "#7a3f98", shut: "#8d8d8d", sign: "#2f4d3a", drop: "#1f63ad", glow: "#ffd23f", rail: "#8d8d8d", edge: "#c9bda8", minor: "#ffffff", major: "#fdf0c4", highway: "#f4c77c", border: "#8c7a99", text: "#2d2a26", halo: "#fffdf8", sea: "#2f6076" };
  var DARK = { back: "#151a1c", land: "#1d2122", green: "#22302a", built: "#25282a", health: "#3a2826", sand: "#33301f", water: "#1b3a4a", building: "#33383a", quiet: "#3d6275", path: "#7d6d53", foot: "#ff9478", track: "#d9a55a", bike: "#7ab5f5", horse: "#d39cf0", shut: "#7d7d7d", sign: "#a9d3b8", drop: "#7ab5f5", glow: "#8a6d00", rail: "#6b6b6b", edge: "#15181a", minor: "#4a5053", major: "#6b6346", highway: "#94703a", border: "#8877a0", text: "#e8e6e1", halo: "#15181a", sea: "#8fc1d8" };
  var PAPER = { back: "#ffffff", land: "#ffffff", green: "#ffffff", built: "#ffffff", health: "#eeeeee", sand: "#ffffff", water: "#cccccc", building: "#dddddd", quiet: "#888888", path: "#555555", foot: "#000000", track: "#000000", bike: "#000000", horse: "#000000", shut: "#888888", sign: "#000000", drop: "#000000", glow: "#bbbbbb", rail: "#555555", edge: "#000000", minor: "#ffffff", major: "#ffffff", highway: "#ffffff", border: "#000000", text: "#000000", halo: "#ffffff", sea: "#000000" };
  var INK = {}; Object.keys(PAPER).forEach(function (k) { INK[k] = PAPER[k]; }); INK.green = "#f4f4f4"; INK.water = "#d0d0d0"; INK.edge = "#777777"; INK.building = "#c4c4c4"; INK.border = "#777777"; INK.shut = "#777777";
  function colours() {
    if (doc.querySelector('link[href*="eink.css"]')) return PAPER;
    var t = doc.documentElement.getAttribute("data-theme");
    return t === "dark" ? DARK : LIGHT;
  }

  function decode(buf) {
    var out = { ext: 4096, paths: [], names: [], trails: [] };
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
        if (type > 1) RULES.forEach(function (rule, i) {
          if (rule[0] !== name || !rule[3] !== (type === 3) || (rule[1] && rule[1].indexOf(trail || tags.kind) < 0)) return;
          var p = out.paths[i] || (out.paths[i] = new Path2D());
          lines.forEach(function (l) {
            for (var j = 0; j < l.length; j += 2) if (j) p.lineTo(l[j] * k, l[j + 1] * k); else p.moveTo(l[0] * k, l[1] * k);
            if (l.closed) p.closePath();
          });
        });
        if ((!label && !sign) || !lines.length) return;
        if (type === 1 && (name === "places" || name === "pois" || name === "water" || name === "earth")) {
          var high = sign && sign[0] === "peak" && Number(tags.elevation);
          out.names.push({ t: String(label || "") + (high ? (label ? ", " : "") + Math.round(high / .3048).toLocaleString(LOC) + " ft" : ""), sign: sign && sign[0], x: lines[0][0] * k, y: lines[0][1] * k, layer: name, min: Number(tags.min_zoom) || 0, rank: name === "places" ? 100 + (Number(tags.population_rank) || 0) : name === "pois" ? (sign ? sign[1] : 1) : 30, big: tags.kind === "locality" });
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
  // A saved map is one large blob. Its parts are read as they are needed.
  function openHeld(m) {
    if (!("caches" in window)) return Promise.resolve(null);
    return window.outpost.cache("maps").then(function (c) { return c.match(heldKey(m)); }).then(function (r) { return r ? r.blob() : null; }).then(function (b) {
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
      t.wait = fetchTile(z, x, y).then(function (b) { t.state = "ready"; t.data = b && b.byteLength ? decode(b) : null; draw(); return t.data; });
      t.wait.catch(function () { t.state = "failed"; setTimeout(function () { if (tiles[k] === t) { delete tiles[k]; draw(); } }, 5000); });
    }
    t.used = Date.now();
    return t;
  }
  function tidy() {
    var l = Object.keys(tiles);
    if (l.length > 220 && !busy) l.sort(function (a, b) { return tiles[a].used - tiles[b].used; }).slice(0, 80).forEach(function (k) { delete tiles[k]; });
  }

  // --- Drawing -------------------------------------------------------------
  var busy = 0, style = load("mapstyle", "street"), found = null, extra = [];
  function width(w, z) {
    return z <= 10 ? w[0] : z <= 14 ? w[0] + (w[1] - w[0]) * (z - 10) / 4 : Math.min(w[2] * 1.5, w[1] * Math.pow(w[2] / w[1], (z - 14) / 4));
  }
  // Trails, and above all trailheads, are only in the most detailed tiles, so
  // the trail style reads further ahead than a street map needs to.
  function depth(z) { return Math.max(0, Math.min(map.max, Math.floor(z + .01) + (style === "trail" && z >= 11.5 ? 2 : 0))); }
  var due = false;
  function draw() { if (!due) { due = true; requestAnimationFrame(function () { due = false; paint(); }); } }
  // render draws a stretch of map: x and y are its middle, z the zoom, w and h
  // its size, tz the tiles to use. Paper uses it too, at a higher density.
  function render(g, o) {
    var c = o.colours, size = SIZE * Math.pow(2, o.z), W = o.w, H = o.h, ox = o.x * size - W / 2, oy = o.y * size - H / 2, names = [], tz = o.tz, n = Math.pow(2, tz), side = size / n;
    g.fillStyle = c.back; g.fillRect(0, 0, W, H);
    var x0 = Math.max(0, Math.floor(ox / side)), x1 = Math.min(n - 1, Math.floor((ox + W) / side)), y0 = Math.max(0, Math.floor(oy / side)), y1 = Math.min(n - 1, Math.floor((oy + H) / side));
    for (var x = x0; x <= x1; x++) for (var y = y0; y <= y1; y++) {
      var t = tile(tz, x, y), d = t.data, z = tz, X = x, Y = y;
      // Until a tile is here, or past the edge of the detail, a coarser one stands in.
      while (!d && z > 0) { z--; X >>= 1; Y >>= 1; var up = tiles[z + "/" + X + "/" + Y]; if (t.state === "ready" && !up && z >= tz - 6) up = tile(z, X, Y); d = up && up.data; }
      if (!d) continue;
      var s = size / Math.pow(2, z), k = s / 4096, left = X * s - ox, top = Y * s - oy;
      g.save();
      g.beginPath(); g.rect(x * side - ox - .3, y * side - oy - .3, side + .6, side + .6); g.clip();
      g.translate(left, top); g.scale(k, k);
      g.lineJoin = "round";
      for (var i = 0; i < RULES.length; i++) {
        var p = d.paths[i], r = RULES[i];
        if (!p) continue;
        if (!r[3]) { g.fillStyle = c[r[2]]; g.fill(p); continue; }
        var w = width(o.trail && r[5] || r[3], o.z);
        if (w < .3) continue;
        g.strokeStyle = c[r[2]]; g.lineWidth = w / k; g.lineCap = r[4] ? "butt" : "round";
        g.setLineDash(r[4] ? r[4].map(function (v) { return v / k; }) : []);
        g.stroke(p);
      }
      g.restore();
      d.names.forEach(function (l) {
        var lx = left + l.x * k, ly = top + l.y * k;
        if (lx < x * side - ox || lx >= (x + 1) * side - ox || ly < y * side - oy || ly >= (y + 1) * side - oy) return;
        if (l.layer === "pois" && (l.sign && o.trail ? !o.all && o.z < 12 : o.z < Math.max(15, l.min))) return;
        if (l.layer === "roads" && ((!o.all && o.z < 13) || l.long * k < l.t.length * 6)) return;
        if (l.layer === "trails" && ((!o.all && o.z < (o.trail ? 12.5 : 14)) || l.long * k < l.t.length * (o.trail ? 3.5 : 5))) return;
        names.push({ l: l, x: lx, y: ly });
      });
    }
    return { ox: ox, oy: oy, size: size, names: names };
  }
  function paint() {
    var c = colours(), size = px(), ox = view.x * size - W / 2, oy = view.y * size - H / 2;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.fillStyle = c.back; ctx.fillRect(0, 0, W, H);
    if (map) {
      var r = render(ctx, { colours: c, x: view.x, y: view.y, z: view.z, w: W, h: H, tz: depth(view.z), trail: style === "trail" });
      if (found) glow(ctx, r, c);
      label(ctx, r.names, c);
    }
    place(size, ox, oy);
    var lat = toLat(view.y), per = 40075 * Math.cos(lat * Math.PI / 180) / size, nice = [.01, .02, .05, .1, .2, .5, 1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000].filter(function (v) { return v / per <= 110; }).pop() || .01, bar = $("[data-map-scale]");
    bar.textContent = km(nice); bar.style.width = nice / per + "px";
    extra.forEach(function (fn) { fn(); });
    tidy();
  }
  // glow marks the trail that was picked.
  function glow(g, r, c) {
    g.save(); g.globalAlpha = .65; g.strokeStyle = c.glow; g.lineWidth = 9; g.lineCap = g.lineJoin = "round"; g.setLineDash([]); g.beginPath();
    found.lines.forEach(function (l) { for (var i = 0; i < l.length; i += 2) g[i ? "lineTo" : "moveTo"](l[i] * r.size - r.ox, l[i + 1] * r.size - r.oy); });
    g.stroke(); g.restore();
  }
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
  function label(g, names, c, edge) {
    var taken = [], seen = {};
    function free(x, y, w, h) {
      if (edge && (x - w / 2 < 0 || y - h / 2 < 0 || x + w / 2 > edge.w || y + h / 2 > edge.h)) return false;
      if (taken.some(function (o) { return Math.abs(o.x - x) * 2 < o.w + w && Math.abs(o.y - y) * 2 < o.h + h; })) return false;
      return true;
    }
    names.sort(function (a, b) { return b.l.rank - a.l.rank; });
    g.textBaseline = "middle"; g.lineJoin = "round"; g.setLineDash([]);
    names.forEach(function (n) {
      var l = n.l, size = l.layer === "places" ? (l.big ? 15 : 12.5) : l.layer === "trails" ? 12 : 11.5, x = n.x, y = n.y;
      if (l.pin || l.sign) {
        if (!l.pin && !free(x, y, 15, 15)) return;
        if (l.pin) l.pin(g, x, y); else sign(g, l.sign, x, y, c);
        n.shown = true; taken.push({ x: x, y: y, w: 17, h: 17 }); y += 18;
        if (!l.t) return;
      }
      g.textAlign = "center";
      g.font = (l.big || l.pin ? "600 " : l.layer === "trails" ? "italic 600 " : "") + size + "px system-ui, sans-serif";
      var w = g.measureText(l.t).width + 8, a = l.angle || 0, bw = Math.abs(Math.cos(a)) * w + Math.abs(Math.sin(a)) * size, bh = Math.abs(Math.sin(a)) * w + Math.abs(Math.cos(a)) * size * 1.4, near = seen[l.t] || [];
      if (!l.pin && near.some(function (o) { return Math.abs(o.x - x) + Math.abs(o.y - y) < 260; })) return;
      if (l.pin || l.sign) { // below it, or else above, right or left
        var spots = [[x, y], [x, y - 36], [x + bw / 2 + 10, y - 18], [x - bw / 2 - 10, y - 18]].filter(function (o) { return free(o[0], o[1], bw, bh); });
        if (spots.length) { x = spots[0][0]; y = spots[0][1]; }
      }
      if (!free(x, y, bw, bh)) return;
      taken.push({ x: x, y: y, w: bw, h: bh }); near.push({ x: x, y: y }); seen[l.t] = near;
      g.save(); g.translate(x, y); g.rotate(a); if (l.layer === "trails") g.translate(0, -10); // beside the line
      g.strokeStyle = c.halo; g.lineWidth = 3; g.strokeText(l.t, 0, 0);
      g.fillStyle = l.layer === "water" ? c.sea : l.layer === "trails" ? c[l.kind] : c.text; g.fillText(l.t, 0, 0);
      g.restore();
    });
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
  function both(n) { return km(n) + " (" + (n / 1.609344).toFixed(n < 16 ? 1 : 0) + " miles)"; }
  function xml(t) { return t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"); }
  function gpx(f) {
    return '<?xml version="1.0" encoding="UTF-8"?>\n<gpx version="1.1" creator="OpenOutpost" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>' + xml(f.t) + "</name>" + f.lines.map(function (l) {
      var s = "<trkseg>"; for (var i = 0; i < l.length; i += 2) s += '<trkpt lat="' + toLat(l[i + 1]).toFixed(6) + '" lon="' + toLon(l[i]).toFixed(6) + '"/>'; return s + "</trkseg>";
    }).join("") + "</trk></gpx>\n";
  }
  function showTrail(hit) {
    var top = el("div", "", { className: "trail" }), line = el("p", TRAILS[hit.kind] + "."), first = picked.firstChild;
    top.appendChild(el("strong", hit.t || "Trail without a name")); top.appendChild(line); picked.insertBefore(top, first);
    if (!hit.t) return;
    line.textContent += " Measuring…";
    follow(hit).then(function (f) {
      if (!top.parentNode) return;
      found = f; draw();
      line.textContent = TRAILS[hit.kind] + ". About " + both(f.km) + " in all" + (f.cut ? " on this map, and it goes on past the edge" : "") + ". Branches with the same name are counted.";
      var all = el("button", "Show all of it", { type: "button" });
      all.onclick = function () {
        var a = 1, b = 0, c = 1, d = 0; f.lines.forEach(function (l) { for (var i = 0; i < l.length; i += 2) { a = Math.min(a, l[i]); b = Math.max(b, l[i]); c = Math.min(c, l[i + 1]); d = Math.max(d, l[i + 1]); } });
        view = { x: (a + b) / 2, y: (c + d) / 2, z: Math.min(16, Math.log(Math.min(W / Math.max(1e-8, b - a), H / Math.max(1e-8, d - c)) * .85 / SIZE) / Math.LN2) }; fix();
      };
      var save = el("a", "Save as .gpx", { className: "button", download: (f.t.replace(/[^\w -]+/g, "").trim() || "trail") + ".gpx", href: URL.createObjectURL(new Blob([gpx(f)], { type: "application/gpx+xml" })) });
      top.appendChild(all); top.appendChild(doc.createTextNode(" ")); top.appendChild(save);
    }).catch(function () { line.textContent = TRAILS[hit.kind] + ". It could not be measured, because part of the map did not load."; });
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
    picked.textContent = ""; picked.hidden = false; found = null;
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
    if (!moved && e.type === "pointerup") { var hit = trailNear(f.x, f.y); pick(at(f.x, f.y)); if (hit) showTrail(hit); }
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
    else if (k === "+" || k === "=") view.z += .5; else if (k === "-") view.z -= .5; else if (k === "Enter") { var hit = trailNear(W / 2, H / 2); pick(at(W / 2, H / 2)); if (hit) showTrail(hit); return; } else return;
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
      window.outpost.cache("maps").then(function (c) { return c["delete"](heldKey(m)); }).then(function () { delete l[m.path]; keep("maps", l); held = null; status.textContent = ""; saveState(); });
      return;
    }
    save.disabled = true; status.textContent = "Saving…";
    if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
    fetch("/maps/pack/" + m.path.split("/").map(encodeURIComponent).join("/")).then(function (r) { if (!r.ok) throw 0; return window.outpost.cache("maps").then(function (c) { return c.put(heldKey(m), r); }); })
      .then(function () { l[m.path] = m.version; keep("maps", l); return openHeld(m); })
      .then(function (h) { if (!h) throw 0; held = h; status.textContent = "Saved. It opens here without the outpost."; })
      .catch(function () { status.textContent = "The map could not be saved. This browser may be short of space, or the outpost is out of range."; })
      .then(function () { save.disabled = false; saveState(); });
  };

  function choose(path, stay) {
    map = maps.filter(function (m) { return m.path === path; })[0] || maps[0] || null;
    tiles = {}; held = null; found = null;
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
  var styles = $("[data-map-style]");
  if (styles) { styles.value = style; styles.onchange = function () { style = this.value; keep("mapstyle", style); draw(); }; }
  // For the printed sheets, in mapprint.js.
  window.outpostMap = {
    box: box, el: el, load: load, keep: keep, toX: toX, toY: toY, toLon: toLon, toLat: toLat, render: render, label: label, sign: sign, tile: tile, pins: pins,
    signs: SIGNS, trails: TRAILS, rules: RULES, colours: { colour: LIGHT, black: INK }, width: width, SIZE: SIZE, extra: extra, draw: draw,
    now: function () { return { map: map, view: view, w: W, h: H }; }, hold: function (on) { busy += on ? 1 : -1; }
  };
  size(); window.addEventListener("resize", size); window.addEventListener("hashchange", fromHash);
  if (window.MutationObserver) new MutationObserver(draw).observe(doc.documentElement, { attributes: true });
  if (!fromHash()) {
    var was = load("mapview", null);
    if (was && typeof was.x === "number") { view = was; choose(maps[0] && maps[0].path, true); }
    else { choose(maps[0] && maps[0].path); if (!maps.length) fit(); }
  }
})();
