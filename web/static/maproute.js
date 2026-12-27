/* Drawing a trail or route on the map: by tapping, by walking it, or from a
   .gpx file. The map itself is drawn by map.js. */
(function () {
  "use strict";
  var M = window.outpostMap, doc = document, panel = doc.querySelector("[data-route]"), open = doc.querySelector("[data-route-open]"), form = doc.querySelector("[data-place-form]");
  if (!M || !panel || !open || !form || !form.elements.line) return;
  function $(s) { return panel.querySelector(s); }
  var api = M.api, el = M.el, lines = [], back = [], busy = Promise.resolve(), waiting = 0, watch = null, lock = null, fresh = false, turn = 0;
  var field = form.elements.line, sum = form.querySelector("[data-line-sum]"), note = $("[data-route-note]"), record = $("[data-route-record]"), follow = $("[data-route-follow]");

  function say(t) { note.textContent = t || ""; }
  function whole() { return lines.filter(function (l) { return l.length >= 4; }); }
  function km() { return M.long(whole()); }
  function show() {
    var n = whole().length;
    $("[data-route-long]").textContent = n ? M.km(km()) + " so far." : lines.length ? "That is the start. Tap where it goes next." : "Tap the map where it starts.";
    ["undo", "clear"].forEach(function (k) { $("[data-route-" + k + "]").disabled = !lines.length; });
    $("[data-route-done]").disabled = !n;
    M.keep("route", n ? M.pack(whole()) : null);
    M.draw();
  }
  function step() { back.push(JSON.stringify(lines)); if (back.length > 60) back.shift(); }

  // --- Following what is on the map ----------------------------------------
  // The way between two points, along trails and roads, or null.
  function way(a, b) {
    var m = M.now().map; if (!m) return Promise.resolve(null);
    var z = m.max, n = Math.pow(2, z), scale = n * 4096, pad = Math.max(.35, (Math.abs(a.x - b.x) + Math.abs(a.y - b.y)) * n * .3);
    var x0 = Math.floor(Math.min(a.x, b.x) * n - pad), x1 = Math.floor(Math.max(a.x, b.x) * n + pad), y0 = Math.floor(Math.min(a.y, b.y) * n - pad), y1 = Math.floor(Math.max(a.y, b.y) * n + pad), wait = [];
    if ((x1 - x0 + 1) * (y1 - y0 + 1) > 90) return Promise.resolve(null);
    M.hold(true);
    for (var x = x0; x <= x1; x++) for (var y = y0; y <= y1; y++) (function (x, y) { wait.push(M.tile(z, x, y).wait.then(function (d) { return { x: x, y: y, d: d }; }, function () { return { d: null }; })); })(x, y);
    return Promise.all(wait).then(function (l) { M.hold(false); return search(l, a, b, scale); }, function () { M.hold(false); return null; });
  }
  function search(list, a, b, scale) {
    var X = [], Y = [], to = [], cells = {}, NEAR = 5, segs = [], grid = {}, BIG = 256;
    // Points within a metre or two are the same one.
    function point(x, y) {
      var cx = Math.floor(x / NEAR), cy = Math.floor(y / NEAR), best = -1, d = NEAR * NEAR;
      for (var i = cx - 1; i <= cx + 1; i++) for (var j = cy - 1; j <= cy + 1; j++) (cells[i + "," + j] || []).forEach(function (p) { var q = (X[p] - x) * (X[p] - x) + (Y[p] - y) * (Y[p] - y); if (q <= d) { d = q; best = p; } });
      if (best >= 0) return best;
      X.push(x); Y.push(y); to.push([]); (cells[cx + "," + cy] = cells[cx + "," + cy] || []).push(X.length - 1); return X.length - 1;
    }
    function link(p, q) { if (p === q) return; var d = Math.sqrt(Math.pow(X[p] - X[q], 2) + Math.pow(Y[p] - Y[q], 2)); to[p].push([q, d]); to[q].push([p, d]); }
    list.forEach(function (t) {
      if (!t.d) return;
      var ox = t.x * 4096, oy = t.y * 4096;
      t.d.ways.forEach(function (l) {
        for (var i = 2; i < l.length; i += 2) {
          var s = M.clip(l[i - 2], l[i - 1], l[i], l[i + 1]); if (!s) continue;
          var p = point(ox + s[0], oy + s[1]), q = point(ox + s[2], oy + s[3]); if (p !== q) segs.push([p, q]);
        }
      });
    });
    if (!segs.length) return null;
    segs.forEach(function (s, k) {
      for (var i = Math.floor(Math.min(X[s[0]], X[s[1]]) / BIG); i <= Math.floor(Math.max(X[s[0]], X[s[1]]) / BIG); i++) for (var j = Math.floor(Math.min(Y[s[0]], Y[s[1]]) / BIG); j <= Math.floor(Math.max(Y[s[0]], Y[s[1]]) / BIG); j++) (grid[i + "," + j] = grid[i + "," + j] || []).push(k);
    });
    // on finds the closest stretch of any line to a point.
    function on(x, y, reach, not) {
      var best = null, r = Math.ceil(reach / BIG), cx = Math.floor(x / BIG), cy = Math.floor(y / BIG);
      for (var i = cx - r; i <= cx + r; i++) for (var j = cy - r; j <= cy + r; j++) (grid[i + "," + j] || []).forEach(function (k) {
        var s = segs[k]; if (s[0] === not || s[1] === not) return;
        var ax = X[s[0]], ay = Y[s[0]], dx = X[s[1]] - ax, dy = Y[s[1]] - ay, u = Math.max(0, Math.min(1, ((x - ax) * dx + (y - ay) * dy) / (dx * dx + dy * dy))), d = Math.sqrt(Math.pow(ax + u * dx - x, 2) + Math.pow(ay + u * dy - y, 2));
        if (d <= reach && (!best || d < best.d)) best = { d: d, k: k, u: u, x: ax + u * dx, y: ay + u * dy };
      });
      return best;
    }
    var count = {}, splits = {};
    segs.forEach(function (s) { count[s[0]] = (count[s[0]] || 0) + 1; count[s[1]] = (count[s[1]] || 0) + 1; });
    function split(h) { X.push(h.x); Y.push(h.y); to.push([]); (splits[h.k] = splits[h.k] || []).push([h.u, X.length - 1]); return X.length - 1; }
    // An end that touches the middle of another line is a junction.
    var ends = Object.keys(count).filter(function (p) { return count[p] === 1; });
    ends.forEach(function (p) { p = Number(p); var h = on(X[p], Y[p], NEAR, p); if (h) { var q = split(h); link(p, q); if (!to[p].length) { to[p].push([q, .1]); to[q].push([p, .1]); } } });
    var reach = 26 / (M.SIZE * Math.pow(2, M.now().view.z)) * scale, from = on(a.x * scale, a.y * scale, a.snapped ? NEAR * 3 : reach), goal = on(b.x * scale, b.y * scale, reach);
    if (!goal) return null;
    var start = from ? split(from) : -1, end = split(goal);
    if (!from) return { snap: { x: X[end] / scale, y: Y[end] / scale } };
    segs.forEach(function (s, k) {
      var last = s[0]; (splits[k] || []).sort(function (p, q) { return p[0] - q[0]; }).forEach(function (p) { link(last, p[1]); last = p[1]; }); link(last, s[1]);
    });
    // Dijkstra's method, with a heap.
    var far = [], prev = [], heap = [[0, start]], straight = Math.sqrt(Math.pow(X[start] - X[end], 2) + Math.pow(Y[start] - Y[end], 2)), most = straight * 5 + 3000;
    far[start] = 0;
    function push(v) { var i = heap.length, p; heap.push(v); while (i && heap[p = (i - 1) >> 1][0] > v[0]) { heap[i] = heap[p]; i = p; } heap[i] = v; }
    function pop() { var top = heap[0], v = heap.pop(), i = 0, c; if (!heap.length) return top; while ((c = 2 * i + 1) < heap.length) { if (c + 1 < heap.length && heap[c + 1][0] < heap[c][0]) c++; if (heap[c][0] >= v[0]) break; heap[i] = heap[c]; i = c; } heap[i] = v; return top; }
    while (heap.length) {
      var h = pop(), p = h[1]; if (p === end) break;
      if (h[0] > far[p] || h[0] > most) continue;
      to[p].forEach(function (e) { var d = h[0] + e[1]; if (far[e[0]] === undefined || d < far[e[0]]) { far[e[0]] = d; prev[e[0]] = p; push([d, e[0]]); } });
    }
    if (far[end] === undefined || far[end] > most) return { snap: { x: X[end] / scale, y: Y[end] / scale } };
    var out = []; for (var c = end; c !== undefined; c = prev[c]) out.unshift(X[c] / scale, Y[c] / scale);
    return { path: out };
  }

  // --- Tapping -------------------------------------------------------------
  function add(p) {
    var mine = turn;
    waiting++; busy = busy.then(function () {
      if (mine !== turn) return;
      var l = lines[lines.length - 1], a = l && { x: l[l.length - 2], y: l[l.length - 1], snapped: true }, b = { x: M.toX(p.lon), y: M.toY(p.lat) };
      if (a && follow.checked) say("Finding the way…");
      return (follow.checked && M.now().map ? way(a || b, b) : Promise.resolve(null)).then(function (r) {
        if (mine !== turn) return;
        step(); say("");
        if (!a) { lines.push(r && (r.snap || r.path) ? r.snap ? [r.snap.x, r.snap.y] : r.path.slice(-2) : [b.x, b.y]); }
        else if (r && r.path) { l.push.apply(l, r.path.slice(2)); }
        else {
          l.push(r && r.snap ? r.snap.x : b.x, r && r.snap ? r.snap.y : b.y);
          if (follow.checked && M.now().map) say("No way was found on the map, so this part is a straight line. For a trail that is not on the map, add points closer together.");
        }
        show();
      });
    }).catch(function () { say("That part of the map could not be read. Try again."); }).then(function () { waiting--; });
  }
  function start(on) {
    panel.hidden = !on; open.setAttribute("aria-expanded", String(on)); api.tap = on ? add : null;
    if (on) { doc.querySelector("[data-map-picked]").hidden = true; show(); if (!doc.documentElement.classList.contains("map-full")) M.box.scrollIntoView(); } else if (watch !== null) stop();
    M.draw();
  }
  var tool = M.box.querySelector("[data-route-tool]"); tool.hidden = false; tool.onclick = function () { start(panel.hidden); };
  open.hidden = false; open.onclick = function () { start(panel.hidden); };
  $("[data-route-close]").onclick = function () { start(false); };
  $("[data-route-undo]").onclick = function () { if (waiting || !back.length) return; lines = JSON.parse(back.pop()); say(""); show(); };
  $("[data-route-clear]").onclick = function () { if (watch !== null) stop(); turn++; step(); lines = []; say("Cleared. Undo brings it back."); show(); $("[data-route-undo]").disabled = false; };
  function use(l, fit) { turn++; step(); lines = l; if (panel.hidden) start(true); show(); if (fit && whole().length) M.show(M.bounds(whole())); }
  api.reuse = function (f) { use(whole().concat(f.lines.map(function (l) { return l.slice(); })), true); if (!form.elements.title.value) form.elements.title.value = f.t; say("Added “" + f.t + "”. Go on from its end, or save it."); };

  // --- Walking it ------------------------------------------------------------
  function stop() {
    navigator.geolocation.clearWatch(watch); watch = null; record.textContent = "Record where I go"; record.className = "quiet";
    if (lock) { lock.release().catch(function () {}); lock = null; }
    say("Stopped."); show();
  }
  function awake() { if (navigator.wakeLock && watch !== null && !doc.hidden) navigator.wakeLock.request("screen").then(function (l) { lock = l; }).catch(function () {}); }
  doc.addEventListener("visibilitychange", awake);
  if (navigator.geolocation && window.isSecureContext) {
    record.hidden = false;
    record.onclick = function () {
      if (watch !== null) { stop(); return; }
      step(); fresh = true; record.textContent = "Stop recording"; record.className = "main"; say("Looking for your position. Keep this page open, and the screen on.");
      watch = navigator.geolocation.watchPosition(function (p) {
        var q = { lat: p.coords.latitude, lon: p.coords.longitude }, l = lines[lines.length - 1], x = M.toX(q.lon), y = M.toY(q.lat);
        if (p.coords.accuracy > 60) { say("The position is only good to " + M.km(p.coords.accuracy / 1000) + ", so it is not recorded yet. An open view of the sky helps."); return; }
        if (fresh) { lines = whole(); lines.push([x, y]); fresh = false; }
        else if (M.far({ lat: M.toLat(l[l.length - 1]), lon: M.toLon(l[l.length - 2]) }, q) * 1000 < Math.max(6, p.coords.accuracy / 2)) return;
        else l.push(x, y);
        say("Recording. Keep this page open, and the screen on.");
        M.go(q.lat, q.lon, Math.max(15, M.now().view.z)); show();
      }, function (e) { if (e.code === 1) { stop(); say("This browser may not use the position. Allow it in the settings for this page."); } else say("There is no position at the moment. Recording goes on when there is one."); }, { enableHighAccuracy: true, maximumAge: 0 });
      awake();
    };
  }
  window.addEventListener("beforeunload", function (e) { if (watch !== null) { e.preventDefault(); e.returnValue = ""; } });

  // --- Files ----------------------------------------------------------------
  $("[data-route-file]").onchange = function () {
    var f = this.files[0]; this.value = ""; if (!f) return;
    f.text().then(function (t) {
      var d = new DOMParser().parseFromString(t, "text/xml"), out = [], title = "";
      function all(n, s) { return Array.prototype.slice.call(n.getElementsByTagNameNS("*", s)); }
      all(d, "trkseg").concat(all(d, "rte")).forEach(function (s) {
        var l = []; all(s, s.localName === "rte" ? "rtept" : "trkpt").forEach(function (p) { var a = parseFloat(p.getAttribute("lat")), b = parseFloat(p.getAttribute("lon")); if (Math.abs(a) <= 85 && Math.abs(b) <= 180) l.push(M.toX(b), M.toY(a)); });
        if (l.length >= 4) out.push(l);
        var up = s.localName === "rte" ? s : s.parentNode, n = up && Array.prototype.filter.call(up.childNodes, function (c) { return c.localName === "name"; })[0]; if (n && !title) title = n.textContent.trim();
      });
      if (!out.length) { say("There is no track or route in that file."); return; }
      use(whole().concat(out), true); if (title && !form.elements.title.value) form.elements.title.value = title.slice(0, 140); say("Added from the file.");
    }).catch(function () { say("That file could not be read."); });
  };

  // --- Saving ----------------------------------------------------------------
  var pair = form.querySelector("[data-place-pair]"), kinds = form.elements.category.querySelectorAll("optgroup");
  function settle(line) {
    var on = !!line, l = on ? M.unpack(line) : [], was = form.elements.category.value;
    field.value = line; pair.hidden = form.querySelector("[data-place-hint]").hidden = on; sum.parentNode.hidden = !on; sum.textContent = on ? M.km(M.long(l)) : "";
    if (on) { form.elements.lat.value = M.toLat(l[0][1]).toFixed(5); form.elements.lon.value = M.toLon(l[0][0]).toFixed(5); }
    if (kinds[1].disabled === !on) return;
    kinds[0].hidden = kinds[0].disabled = on; kinds[1].hidden = kinds[1].disabled = !on;
    var same = kinds[on ? 1 : 0].querySelector('option[value="' + was + '"]') || kinds[on ? 1 : 0].firstElementChild; same.selected = true;
  }
  $("[data-route-done]").onclick = function () {
    if (watch !== null) stop();
    settle(M.pack(whole())); field.dispatchEvent(new Event("input", { bubbles: true }));
    start(false); api.full(false, function () { form.scrollIntoView(); form.elements.title.focus({ preventScroll: true }); });
  };
  form.querySelector("[data-line-drop]").onclick = function () { settle(""); field.dispatchEvent(new Event("input", { bubbles: true })); };
  form.querySelector("[data-line-edit]").onclick = function () { lines = M.unpack(field.value); start(true); M.box.scrollIntoView({ block: "nearest" }); };
  api.unline = function () { settle(""); };
  api.units = function () { show(); if (field.value) settle(field.value); };
  form.addEventListener("reset", function () { turn++; lines = []; back = []; M.keep("route", null); setTimeout(function () { settle(field.value); M.draw(); }, 0); });
  M.extra.push(function () {
    if (!lines.length || panel.hidden && !field.value) return;
    var n = M.now(), s = M.SIZE * Math.pow(2, n.view.z), r = { ox: n.view.x * s - n.w / 2, oy: n.view.y * s - n.h / 2, size: s }, g = M.box.querySelector("canvas").getContext("2d"), c = M.paper();
    M.course(g, r, c, whole(), true);
    lines.forEach(function (l) { [0, l.length - 2].forEach(function (i) { g.beginPath(); g.arc(l[i] * s - r.ox, l[i + 1] * s - r.oy, 6.5, 0, 7); g.fillStyle = i ? c.route : c.halo; g.fill(); g.strokeStyle = c.route; g.lineWidth = 3; g.setLineDash([]); g.stroke(); }); });
  });
  if (field.value) { settle(field.value); lines = M.unpack(field.value); if (whole().length) M.show(M.bounds(whole())); }
  else {
    var was = M.load("route", null);
    if (was) { lines = M.unpack(was); if (lines.length) { start(true); say("Here is the line you had before."); } }
  }
  if (/[?&]edit=/.test(location.search)) { if (field.value) start(true); else if (form.elements.lat.value) M.go(Number(form.elements.lat.value), Number(form.elements.lon.value), 15); }
})();
