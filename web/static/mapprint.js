/* Turns a stretch of the map into sheets of paper at a true scale. The map
   itself is drawn by map.js. Sizes here are in CSS pixels, 96 to the inch. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var M = window.outpostMap, doc = document, form = doc.querySelector("[data-map-print]"), open = doc.querySelector("[data-map-print-open]");
  if (!M || !form || !open || !HTMLCanvasElement.prototype.toBlob || !M.now) return;
  function $(s) { return form.querySelector(s); }
  var el = M.el, box = M.box, EARTH = 40075016.69, DPI = 200, area = null, urls = [], working = false;
  // Paper sizes in inches.
  var PAPER = { letter: [8.5, 11], legal: [8.5, 14], tabloid: [11, 17], a4: [8.268, 11.693], a3: [11.693, 16.535] };
  // Around the map: the paper's edge, room for grid numbers, a title and a key.
  var EDGE = 38, NUM = 15, HEAD = 30, KEY = 122, MOST = 30;

  // --- The UTM grid ------------------------------------------------------
  // Krüger's series, good to well under a metre inside a zone.
  var A = 6378137, F = 1 / 298.257223563, N = F / (2 - F), R = A / (1 + N) * (1 + N * N / 4 + N * N * N * N / 64), K0 = .9996, E0 = 500000;
  var al = [N / 2 - 2 * N * N / 3 + 5 * N * N * N / 16, 13 * N * N / 48 - 3 * N * N * N / 5, 61 * N * N * N / 240], be = [N / 2 - 2 * N * N / 3 + 37 * N * N * N / 96, N * N / 48 + N * N * N / 15, 17 * N * N * N / 480], de = [2 * N - 2 * N * N / 3 - 2 * N * N * N, 7 * N * N / 3 - 8 * N * N * N / 5, 56 * N * N * N / 15];
  function zoneOf(lon) { return Math.max(1, Math.min(60, Math.floor((lon + 180) / 6) + 1)); }
  function atanh(x) { return Math.log((1 + x) / (1 - x)) / 2; }
  function utm(lat, lon, zone) {
    var p = lat * Math.PI / 180, l = (lon - (zone * 6 - 183)) * Math.PI / 180, e = 2 * Math.sqrt(N) / (1 + N), t = Math.sinh(atanh(Math.sin(p)) - e * atanh(e * Math.sin(p)));
    var x = Math.atan2(t, Math.cos(l)), y = atanh(Math.sin(l) / Math.sqrt(1 + t * t)), n = x, m = y;
    al.forEach(function (a, i) { var j = 2 * (i + 1); m += a * Math.cos(j * x) * Math.sinh(j * y); n += a * Math.sin(j * x) * Math.cosh(j * y); });
    return { e: E0 + K0 * R * m, n: K0 * R * n };
  }
  function unUtm(e, n, zone) {
    var x = n / (K0 * R), y = (e - E0) / (K0 * R), a = x, b = y;
    be.forEach(function (c, i) { var j = 2 * (i + 1); a -= c * Math.sin(j * x) * Math.cosh(j * y); b -= c * Math.cos(j * x) * Math.sinh(j * y); });
    var q = Math.asin(Math.sin(a) / Math.cosh(b)), lat = q;
    de.forEach(function (c, i) { lat += c * Math.sin(2 * (i + 1) * q); });
    return { lat: lat * 180 / Math.PI, lon: zone * 6 - 183 + Math.atan2(Math.sinh(b), Math.cos(a)) * 180 / Math.PI };
  }

  // --- What to print --------------------------------------------------------
  function val(n) { return form.elements[n].value; }
  function commas(n) { return String(Math.round(n)).replace(/\B(?=(\d{3})+$)/g, ","); }
  function lay(paper, across) {
    var p = PAPER[paper], w = p[across ? 1 : 0] * 96, h = p[across ? 0 : 1] * 96;
    return { w: w, h: h, across: across, mw: w - 2 * EDGE - 2 * NUM, mh: h - 2 * EDGE - HEAD - KEY - 2 * NUM };
  }
  // One CSS pixel on paper is this much of the map's square, at a scale.
  function unit(scale, y) { return .0254 / 96 * scale / (EARTH * Math.cos(M.toLat(y) * Math.PI / 180)); }
  function plan() {
    var cy = (area.y0 + area.y1) / 2, w = area.x1 - area.x0, h = area.y1 - area.y0, best = null;
    (val("turn") === "auto" ? [false, true] : [val("turn") === "across"]).forEach(function (across) {
      var l = lay(val("paper"), across), one = unit(1, cy), s = Number(val("scale"));
      if (!s) { // the largest scale that shows it all, in round numbers
        s = Math.max(1000, w / one / l.mw, h / one / l.mh);
        var step = Math.pow(10, Math.floor(Math.log(s) / Math.LN10) - 1) * 5; s = Math.ceil(s / step - 1e-9) * step;
      }
      var u = one * s, cols = Math.max(1, Math.ceil(w / u / l.mw - .03)), rows = Math.max(1, Math.ceil(h / u / l.mh - .03));
      var p = { lay: l, scale: s, u: u, cols: cols, rows: rows, x: (area.x0 + area.x1) / 2 - cols * l.mw * u / 2, y: cy - rows * l.mh * u / 2, sw: l.mw * u, sh: l.mh * u };
      if (!best || cols * rows < best.cols * best.rows || (cols * rows === best.cols * best.rows && s < best.scale)) best = p;
    });
    return best;
  }

  // --- The frame on the map ----------------------------------------------
  var frame = el("div", "", { className: "print-frame", hidden: true }), grips = {};
  var cells = el("div", "", { className: "print-cells" }); frame.appendChild(cells);
  [["move", "Move the area"], ["nw", "Top left corner"], ["ne", "Top right corner"], ["sw", "Bottom left corner"], ["se", "Bottom right corner"]].forEach(function (g) {
    var b = el("button", g[0] === "move" ? "✥" : "", { type: "button", className: "grip g-" + g[0] }), from = null;
    b.setAttribute("aria-label", g[1] + ". Drag it, or use the arrow keys."); grips[g[0]] = b; frame.appendChild(b);
    function shift(dx, dy) {
      var s = M.SIZE * Math.pow(2, M.now().view.z), a = area, min = 40 / s; dx /= s; dy /= s;
      if (g[0] === "move") { a.x0 += dx; a.x1 += dx; a.y0 += dy; a.y1 += dy; }
      else {
        if (g[0].charAt(1) === "w") a.x0 = Math.min(a.x0 + dx, a.x1 - min); else a.x1 = Math.max(a.x1 + dx, a.x0 + min);
        if (g[0].charAt(0) === "n") a.y0 = Math.min(a.y0 + dy, a.y1 - min); else a.y1 = Math.max(a.y1 + dy, a.y0 + min);
      }
      a.y0 = Math.max(0, a.y0); a.y1 = Math.min(1, a.y1); show();
    }
    b.addEventListener("pointerdown", function (e) { e.preventDefault(); e.stopPropagation(); b.focus(); from = { x: e.clientX, y: e.clientY }; try { b.setPointerCapture(e.pointerId); } catch (x) {} });
    b.addEventListener("pointermove", function (e) { if (!from) return; shift(e.clientX - from.x, e.clientY - from.y); from = { x: e.clientX, y: e.clientY }; });
    ["pointerup", "pointercancel"].forEach(function (t) { b.addEventListener(t, function () { from = null; }); });
    b.addEventListener("keydown", function (e) {
      var d = { ArrowLeft: [-12, 0], ArrowRight: [12, 0], ArrowUp: [0, -12], ArrowDown: [0, 12] }[e.key];
      if (d) { e.preventDefault(); shift(d[0], d[1]); }
    });
  });
  box.appendChild(frame);
  function around() {
    var n = M.now(), s = M.SIZE * Math.pow(2, n.view.z), w = Math.min(n.w * .34, Math.max(60, n.w / 2 - 80)) / s, h = n.h * .34 / s;
    area = { x0: n.view.x - w, x1: n.view.x + w, y0: Math.max(0, n.view.y - h), y1: Math.min(1, n.view.y + h) };
  }
  function put(e, l, t, w, h) { e.style.left = l + "px"; e.style.top = t + "px"; e.style.width = w + "px"; e.style.height = h + "px"; }
  function placeFrame() {
    if (form.hidden || !area) { frame.hidden = true; return; }
    var n = M.now(), s = M.SIZE * Math.pow(2, n.view.z), ox = n.view.x * s - n.w / 2, oy = n.view.y * s - n.h / 2, p = plan();
    frame.hidden = false;
    put(frame, area.x0 * s - ox, area.y0 * s - oy, (area.x1 - area.x0) * s, (area.y1 - area.y0) * s);
    cells.textContent = "";
    if (p.cols * p.rows <= MOST) for (var r = 0; r < p.rows; r++) for (var c = 0; c < p.cols; c++) {
      var d = el("span", p.cols * p.rows > 1 ? name(p, c, r) : ""); put(d, (p.x + c * p.sw - area.x0) * s, (p.y + r * p.sh - area.y0) * s, p.sw * s, p.sh * s); cells.appendChild(d);
    }
  }
  M.extra.push(placeFrame);
  function name(p, c, r) { return p.cols === 1 && p.rows === 1 ? "" : p.rows === 1 ? String(c + 1) : p.cols === 1 ? String(r + 1) : String.fromCharCode(65 + r) + (c + 1); }
  function dist(m) { var k = m / 1000; return (k < 10 ? k.toFixed(1) : Math.round(k)) + " km"; }
  function miles(m) { var k = m / 1609.344; return k < 10 ? k.toFixed(1) : String(Math.round(k)); }
  function show() {
    var p = plan(), n = p.cols * p.rows, map = M.now().map, b = map && map.box, note = [], w = p.lay.mw / 96 * .0254 * p.scale, h = p.lay.mh / 96 * .0254 * p.scale;
    note.push((n === 1 ? "One sheet" : commas(n) + " sheets, " + p.cols + " across and " + p.rows + " down") + " at 1:" + commas(p.scale) + ". " + (n === 1 ? "It covers " : "Each covers ") + dist(w) + " by " + dist(h) + " (" + miles(w) + " by " + miles(h) + " miles).");
    if (n > MOST) note.push("That is too many. Make the area smaller, or choose a scale with a larger number.");
    if (b && (M.toLon(area.x0) < b[0] || M.toLon(area.x1) > b[2] || M.toLat(area.y0) > b[3] || M.toLat(area.y1) < b[1])) note.push("Part of this is outside the map, and will be blank or rough.");
    if (map && map.max < 14) note.push("This map was saved without trails and small streets. For those, the operator can get it again with more detail.");
    else if (p.scale > 150000) note.push("At this scale, trails run together. For walking, use 1:50,000 or closer.");
    $("[data-print-plan]").textContent = note.join(" ");
    $("[data-print-make]").disabled = working || n > MOST;
    placeFrame();
  }

  // --- Drawing a sheet --------------------------------------------------------
  function text(g, t, x, y, font, align, colour) { g.font = font + " system-ui, sans-serif"; g.textAlign = align || "left"; g.textBaseline = "alphabetic"; g.fillStyle = colour || "#000"; g.fillText(t, x, y); }
  function line(g, x0, y0, x1, y1) { g.beginPath(); g.moveTo(x0, y0); g.lineTo(x1, y1); g.stroke(); }
  // grid draws lines from a list of points each, and puts numbers where they
  // meet the edge of the map.
  function grid(g, s, kind) {
    var W = s.lay.mw, H = s.lay.mh, west = M.toLon(s.x), east = M.toLon(s.x + s.sw), north = M.toLat(s.y), south = M.toLat(s.y + s.sh), info = "";
    function at(p) { return { x: (M.toX(p.lon) - s.x) / s.u, y: (M.toY(p.lat) - s.y) / s.u }; }
    function draw(points, num, upright) {
      g.save(); g.beginPath(); g.rect(0, 0, W, H); g.clip(); g.beginPath();
      points.forEach(function (p, i) { g[i ? "lineTo" : "moveTo"](p.x, p.y); }); g.stroke(); g.restore();
      for (var i = 1; i < points.length; i++) {
        var a = points[i - 1], b = points[i];
        (upright ? [0, H] : [0, W]).forEach(function (edge) {
          var p = upright ? a.y : a.x, q = upright ? b.y : b.x; if ((p - edge) * (q - edge) > 0 || p === q || q === edge) return;
          var u = (edge - p) / (q - p), v = upright ? a.x + u * (b.x - a.x) : a.y + u * (b.y - a.y);
          if (v < 14 || v > (upright ? W : H) - 14) return;
          if (upright) text(g, num, v, edge ? H + 11 : -4, "9px", "center"); else { g.save(); g.translate(edge ? W + 11 : -4, v); g.rotate(-Math.PI / 2); text(g, num, 0, 0, "9px", "center"); g.restore(); }
        });
      }
    }
    g.setLineDash([]); g.strokeStyle = s.black ? "rgba(0,0,0,.35)" : "rgba(30,70,140,.38)"; g.lineWidth = .6;
    var i, j, pts, v;
    if (kind === "utm") {
      var zone = zoneOf((west + east) / 2), c = [utm(north, west, zone), utm(north, east, zone), utm(south, west, zone), utm(south, east, zone), utm(north, (west + east) / 2, zone), utm(south, (west + east) / 2, zone)];
      var e0 = Math.min.apply(0, c.map(function (p) { return p.e; })), e1 = Math.max.apply(0, c.map(function (p) { return p.e; })), n0 = Math.min.apply(0, c.map(function (p) { return p.n; })), n1 = Math.max.apply(0, c.map(function (p) { return p.n; }));
      var step = [1000, 2000, 5000, 10000, 20000, 50000, 100000, 200000].filter(function (x) { return x / s.scale / .0254 * 96 >= 55; })[0] || 500000, off = north < 0 ? 10000 : 0;
      for (v = Math.ceil(e0 / step) * step; v <= e1; v += step) { pts = []; for (j = 0; j <= 24; j++) pts.push(at(unUtm(v, n0 + (n1 - n0) * j / 24, zone))); draw(pts, String(v / 1000), true); }
      for (v = Math.ceil(n0 / step) * step; v <= n1; v += step) { pts = []; for (j = 0; j <= 24; j++) pts.push(at(unUtm(e0 + (e1 - e0) * j / 24, v, zone))); draw(pts, String(v / 1000 + off), false); }
      info = "Grid: UTM zone " + zone + (north < 0 ? " south" : " north") + ", every " + step / 1000 + " km. Numbers are in km.";
    } else if (kind === "degrees") {
      var one = 1 / 60 / 360 / s.u, st = [.5, 1, 2, 5, 10, 15, 30, 60, 120, 300].filter(function (m) { return m * one >= 85; })[0] || 600;
      var name = function (d, a, b) { var m = Math.round(Math.abs(d) * 600) / 10; return Math.floor(m / 60) + "°" + (m % 60 ? (m % 60).toFixed(m % 1 ? 1 : 0) + "′" : "") + (d < 0 ? b : a); };
      for (i = Math.ceil(west * 60 / st); i * st / 60 <= east; i++) draw([at({ lat: north + .01, lon: i * st / 60 }), at({ lat: south - .01, lon: i * st / 60 })], name(i * st / 60, "E", "W"), true);
      for (i = Math.ceil(south * 60 / st); i * st / 60 <= north; i++) draw([at({ lat: i * st / 60, lon: west - .01 }), at({ lat: i * st / 60, lon: east + .01 })], name(i * st / 60, "N", "S"), false);
      info = "Grid: latitude and longitude, every " + (st < 1 ? "30 seconds" : st < 60 ? st + (st === 1 ? " minute" : " minutes") : st / 60 + (st === 60 ? " degree" : " degrees")) + ".";
    }
    return info;
  }
  function bars(g, s, x, y) {
    var per = 96 / .0254 / s.scale; // pixels to the metre
    [[1609.344, "miles", [.1, .25, .5, 1, 2, 5, 10, 20, 50, 100, 200]], [1000, "km", [.1, .2, .5, 1, 2, 5, 10, 20, 50, 100, 200, 500]]].forEach(function (b, i) {
      var n = b[2].filter(function (v) { return v * b[0] * per <= 165; }).pop() || b[2][0], w = n * b[0] * per, Y = y + i * 27;
      g.strokeStyle = "#000"; g.lineWidth = 1; g.setLineDash([]);
      for (var k = 0; k < 4; k++) { g.fillStyle = k % 2 ? "#fff" : "#000"; g.fillRect(x + w * k / 4, Y, w / 4, 5); }
      g.strokeRect(x, Y, w, 5);
      text(g, "0", x, Y + 15, "9px", "center"); text(g, String(n / 2), x + w / 2, Y + 15, "9px", "center"); text(g, n + " " + b[1], x + w - 4, Y + 15, "9px", "left");
    });
  }
  function key(g, s, used, x, y, w) {
    var c = s.colours, list = [], col = 0, row = 0, wide = 138, most = Math.max(1, Math.floor(w / wide));
    ["foot", "track", "bike", "horse", "shut"].forEach(function (k) { if (used.trails[k]) list.push({ t: M.trails[k], trail: k }); });
    ["trailhead", "camp", "water", "spring", "shelter", "peak", "view", "ranger", "wc", "picnic", "parking"].forEach(function (k) {
      if (!used.signs[k]) return;
      Object.keys(M.signs).some(function (n) { var v = M.signs[n]; if (v[0] === k && v[2]) { list.push({ t: v[2], sign: k }); return true; } });
    });
    if (used.pins) list.push({ t: "Marked by people here", pin: true });
    list.slice(0, most * 5).forEach(function (i) {
      var X = x + col * wide, Y = y + row * 16;
      if (i.trail) { var r = M.rules.filter(function (q) { return q[1] && q[1][0] === i.trail && q[0] === "roads"; })[0]; g.strokeStyle = c[r[2]]; g.lineWidth = 2.2; g.lineCap = "butt"; g.setLineDash(r[4]); line(g, X, Y, X + 24, Y); g.setLineDash([]); }
      else if (i.sign) { g.save(); g.translate(X + 12, Y); g.scale(.85, .85); M.sign(g, i.sign, 0, 0, c); g.restore(); }
      else pin(g, X + 12, Y, "A", .7);
      text(g, i.t, X + 29, Y + 3.5, "9.5px");
      if (++row === 5) { row = 0; col++; }
    });
  }
  function pin(g, x, y, letter, k) {
    g.save(); g.translate(x, y); g.scale(k || 1, k || 1); g.beginPath(); g.arc(0, 0, 8.5, 0, 7); g.fillStyle = "#000"; g.fill(); g.strokeStyle = "#fff"; g.lineWidth = 1.5; g.stroke();
    g.fillStyle = "#fff"; g.font = "700 10.5px system-ui, sans-serif"; g.textAlign = "center"; g.textBaseline = "middle"; g.fillText(letter, 0, .6); g.restore();
  }
  function sheet(p, c, r, tz) {
    var l = p.lay, k = DPI / 96, cv = doc.createElement("canvas"), g = cv.getContext("2d"), black = form.elements.black.checked;
    var s = { lay: l, scale: p.scale, u: p.u, x: p.x + c * p.sw, y: p.y + r * p.sh, sw: p.sw, sh: p.sh, black: black, colours: M.colours[black ? "black" : "colour"] };
    cv.width = Math.round(l.w * k); cv.height = Math.round(l.h * k); g.setTransform(k, 0, 0, k, 0, 0); g.fillStyle = "#fff"; g.fillRect(0, 0, l.w, l.h);
    var X = EDGE + NUM, Y = EDGE + HEAD + NUM, W = l.mw, H = l.mh, id = name(p, c, r), used = { trails: {}, signs: {}, pins: false };
    // The map
    g.save(); g.translate(X, Y); g.save(); g.beginPath(); g.rect(0, 0, W, H); g.clip();
    var z = Math.log(1 / p.u / M.SIZE) / Math.LN2, m = M.render(g, { colours: s.colours, x: s.x + p.sw / 2, y: s.y + p.sh / 2, z: z, w: W, h: H, tz: tz, trail: true, all: true });
    g.restore();
    var info = grid(g, s, val("grid"));
    if (form.elements.places.checked) M.pins.forEach(function (q) {
      var x = (M.toX(q.lon) - s.x) / p.u, y = (M.toY(q.lat) - s.y) / p.u; if (x < 5 || y < 5 || x > W - 5 || y > H - 5) return;
      used.pins = true; m.names.push({ x: x, y: y, l: { t: q.name, rank: 1000, layer: "pins", pin: function (g, x, y) { pin(g, x, y, q.el.textContent); } } });
    });
    M.label(g, m.names, s.colours, { w: W, h: H });
    m.names.forEach(function (n) { if (n.l.sign && n.shown) used.signs[n.l.sign] = true; });
    eachTile(s, tz, function (x, y) { var t = M.tile(tz, x, y); if (!t.data) return;
      var n = Math.pow(2, tz);
      t.data.trails.forEach(function (q) {
        if (!used.trails[q.kind]) used.trails[q.kind] = q.lines.some(function (l) { for (var i = 0; i < l.length; i += 2) { var a = (x + l[i] / 4096) / n, b = (y + l[i + 1] / 4096) / n; if (a > s.x && a < s.x + s.sw && b > s.y && b < s.y + s.sh) return true; } return false; });
      });
    });
    g.strokeStyle = "#000"; g.lineWidth = 1.2; g.setLineDash([]); g.strokeRect(0, 0, W, H); g.restore();
    // The title, and which sheets lie next to this one
    var title = val("title").trim() || "Map";
    text(g, title, EDGE + NUM, EDGE + 18, "700 17px"); g.textAlign = "right";
    text(g, (id ? "Sheet " + id + " of " + p.cols * p.rows + "    " : "") + "1:" + commas(p.scale), l.w - EDGE - NUM, EDGE + 18, "600 13px", "right");
    if (id) [[0, -1, X + W / 2, EDGE + HEAD - 1], [0, 1, X + W / 2, Y + H + NUM + 9], [-1, 0, EDGE - 6, Y + H / 2], [1, 0, l.w - EDGE + 12, Y + H / 2]].forEach(function (d) {
      var a = c + d[0], b = r + d[1]; if (a < 0 || b < 0 || a >= p.cols || b >= p.rows) return;
      g.save(); g.translate(d[2], d[3]); if (d[0]) g.rotate(-Math.PI / 2); text(g, "Sheet " + name(p, a, b), 0, 0, "600 9.5px", "center"); g.restore();
    });
    // The key
    var y0 = Y + H + NUM + 20;
    bars(g, s, X, y0);
    key(g, s, used, X + 235, y0 + 2, W - 235 - 50);
    var nx = X + W - 14; g.fillStyle = "#000"; g.beginPath(); g.moveTo(nx, y0 - 4); g.lineTo(nx + 7, y0 + 22); g.lineTo(nx, y0 + 16); g.lineTo(nx - 7, y0 + 22); g.closePath(); g.fill(); text(g, "N", nx, y0 + 35, "700 12px", "center");
    if (id) for (var i = 0; i < p.rows; i++) for (var j = 0; j < p.cols; j++) { var q = Math.min(8, 34 / p.cols, 28 / p.rows); g.strokeStyle = "#000"; g.lineWidth = .6; g.fillStyle = i === r && j === c ? "#000" : "#fff"; g.fillRect(nx - q * p.cols / 2 + j * q, y0 + 44 + i * q, q, q); g.strokeRect(nx - q * p.cols / 2 + j * q, y0 + 44 + i * q, q, q); }
    var map = M.now().map, foot = l.h - EDGE - 4;
    text(g, info + (info ? " " : "") + "WGS 84. Up is true north, so allow for the difference to magnetic north.", X, foot - 12, "8.5px");
    text(g, "© OpenStreetMap contributors" + (map.date ? ", map downloaded " + map.date : "") + ". Printed " + new Date().toLocaleDateString(LOC) + " by " + doc.querySelector(".brand").textContent.trim() + ". Trails may have closed or moved since.", X, foot, "8.5px");
    return cv;
  }
  function eachTile(s, tz, fn) {
    var n = Math.pow(2, tz);
    for (var x = Math.max(0, Math.floor(s.x * n)); x <= Math.min(n - 1, Math.floor((s.x + s.sw) * n)); x++) for (var y = Math.max(0, Math.floor(s.y * n)); y <= Math.min(n - 1, Math.floor((s.y + s.sh) * n)); y++) fn(x, y);
  }
  // fetchAll loads the tiles of a sheet, a few at a time, and coarser ones for gaps.
  function fetchAll(s, tz) {
    var todo = []; eachTile(s, tz, function (x, y) { todo.push([tz, x, y]); });
    function next() {
      var t = todo.shift(); if (!t) return Promise.resolve();
      function get(tries) { return M.tile(t[0], t[1], t[2]).wait.catch(function (e) { if (!tries) throw e; return new Promise(function (ok) { setTimeout(ok, 5500); }).then(function () { return get(tries - 1); }); }); }
      return get(1).then(function (d) { if (!d && t[0] > Math.max(0, tz - 6)) todo.push([t[0] - 1, t[1] >> 1, t[2] >> 1]); return next(); });
    }
    return Promise.all([next(), next(), next(), next(), next(), next()]);
  }

  // --- Making and printing them -------------------------------------------------
  var out = $("[data-print-sheets]"), say = $("[data-print-status]"), pages = el("div", "", { className: "print-pages" }), rule = null;
  pages.setAttribute("aria-hidden", "true"); doc.body.appendChild(pages);
  function paper(l) { // the paper's size has to be in a style sheet
    var css = doc.querySelector("link[rel=stylesheet][data-v]").sheet;
    try { if (rule !== null) css.deleteRule(rule); rule = null; if (l) rule = css.insertRule("@page{size:" + l.w / 96 + "in " + l.h / 96 + "in;margin:0}", css.cssRules.length); } catch (e) {}
  }
  function clear() {
    urls.forEach(function (u) { URL.revokeObjectURL(u); }); urls = []; out.textContent = ""; pages.textContent = ""; paper(null);
    doc.documentElement.removeAttribute("data-sheets"); $("[data-print-go]").hidden = true; say.textContent = "";
  }
  function make() {
    clear();
    var p = plan(), total = p.cols * p.rows, i = 0, map = M.now().map, l = p.lay, tz = map.max;
    // The finest tiles have every trail, but at small scales there are too many.
    while (tz > 0 && p.sw * p.sh * Math.pow(4, tz) > 220) tz--;
    var file = (val("title").replace(/[^\w -]+/g, "").trim() || "map").replace(/\s+/g, "-");
    working = true; show(); M.hold(true);
    function next() {
      if (i >= total) return Promise.resolve();
      var c = i % p.cols, r = Math.floor(i / p.cols), id = name(p, c, r); i++;
      say.textContent = "Drawing sheet " + i + " of " + total + "…";
      return fetchAll({ x: p.x + c * p.sw, y: p.y + r * p.sh, sw: p.sw, sh: p.sh }, tz).then(function () {
        var cv = sheet(p, c, r, tz);
        return new Promise(function (ok, no) { cv.toBlob(function (b) { cv.width = cv.height = 0; if (b) ok(b); else no(new Error("memory")); }, "image/png"); });
      }).then(function (b) {
        var u = URL.createObjectURL(b), f = el("figure"), pg = el("div"), im = el("img", "", { src: u, alt: "Sheet " + (id || "1") }), cap = el("figcaption"); urls.push(u);
        f.appendChild(im); cap.appendChild(el("a", "Save " + (id ? "sheet " + id : "as a picture"), { href: u, download: file + (id ? "-" + id : "") + ".png" })); f.appendChild(cap); out.appendChild(f);
        var im2 = el("img", "", { src: u, alt: "" }); pg.style.width = im2.style.width = l.w / 96 + "in"; pg.style.height = im2.style.height = l.h / 96 + "in"; pg.appendChild(im2); pages.appendChild(pg);
        return next();
      });
    }
    next().then(function () {
      paper(l); doc.documentElement.setAttribute("data-sheets", ""); $("[data-print-go]").hidden = false;
      say.textContent = total === 1 ? "Your sheet is ready." : "Your " + total + " sheets are ready.";
      $("[data-print-go]").focus();
    }).catch(function (e) { clear(); say.textContent = e && e.message === "memory" ? "This device ran out of memory. Try smaller paper or fewer sheets." : "Part of the map did not load. Try again in range, or save the map on this device first."; })
      .then(function () { working = false; M.hold(false); show(); });
  }

  open.hidden = !M.now().map && !JSON.parse(box.getAttribute("data-maps") || "[]").length;
  var was = M.load("mapprint", {});
  form.elements.paper.value = PAPER[was.paper] ? was.paper : /-(US|CA|MX)$/.test(navigator.language || "") ? "letter" : "a4";
  ["turn", "scale", "grid"].forEach(function (k) { if (was[k]) form.elements[k].value = was[k]; if (!form.elements[k].value) form.elements[k].selectedIndex = 0; });
  form.elements.black.checked = was.black || !!doc.querySelector('link[href*="eink.css"]');
  open.onclick = function () {
    form.hidden = !form.hidden; open.setAttribute("aria-expanded", String(!form.hidden)); open.textContent = form.hidden ? "Print a map" : "Close printing";
    if (form.hidden) clear();
    else { around(); if (!val("title") && M.now().map) form.elements.title.value = M.now().map.title; show(); }
    M.draw();
  };
  $("[data-print-here]").onclick = function () { around(); show(); box.scrollIntoView({ block: "nearest" }); };
  form.addEventListener("change", function () {
    M.keep("mapprint", { paper: val("paper"), turn: val("turn"), scale: val("scale"), grid: val("grid"), black: form.elements.black.checked }); show();
  });
  form.addEventListener("submit", function (e) { e.preventDefault(); if (!working) make(); });
  $("[data-print-go]").onclick = function () { window.print(); };
})();
