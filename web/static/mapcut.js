/* Choosing the area of a new map by sight. The map is drawn by map.js. */
(function () {
  "use strict";
  var M = window.outpostMap, doc = document, form = doc.querySelector("[data-cut]");
  if (!M || !form) return;
  function $(s) { return doc.querySelector(s); }
  var api = M.api, el = M.el, area = null, form_ = form.elements, size = $("[data-cut-size]"), found = $("[data-cut-found]"), timer = 0, asked = null, go = $("[data-cut-go]"), failed = false, named = !!form_.name.value;
  $("[data-cut-check]").hidden = true; $("[data-cut-map]").hidden = false; M.resize();

  // The choices for browsers without scripts make room for the map.
  var plain = $("[data-cut-plain]"); plain.parentNode.removeChild(plain);
  form.appendChild(el("input", "", { type: "hidden", name: "area", value: form.getAttribute("data-area") }));
  function text(a) { return [M.toLon(a.x0), M.toLat(a.y1), M.toLon(a.x1), M.toLat(a.y0)].map(function (v) { return v.toFixed(5); }).join(","); }
  function read(t) { var v = String(t).split(",").map(Number); return v.length === 4 && v.every(isFinite) ? { x0: M.toX(v[0]), x1: M.toX(v[2]), y0: M.toY(v[3]), y1: M.toY(v[1]) } : null; }
  function high(a) { return M.far({ lat: M.toLat(a.y0), lon: 0 }, { lat: M.toLat(a.y1), lon: 0 }); }
  function wide(a) { var y = M.toLat((a.y0 + a.y1) / 2); return M.far({ lat: y, lon: M.toLon(a.x0) }, { lat: y, lon: M.toLon((a.x0 + a.x1) / 2) }) * 2; }
  function round(lat, lon) { // as far each way as chosen
    var r = Number(form_.reach.value) * (M.metric() ? 1 : 1.609344), dy = r / 111.32, dx = dy / Math.max(.05, Math.cos(lat * Math.PI / 180));
    return { x0: Math.max(0, M.toX(lon - dx)), x1: Math.min(1, M.toX(lon + dx)), y0: M.toY(Math.min(85, lat + dy)), y1: M.toY(Math.max(-85, lat - dy)) };
  }
  function middle() { return { lat: M.toLat((area.y0 + area.y1) / 2), lon: M.toLon((area.x0 + area.x1) / 2) }; }
  var frame = M.frame(function () { return area; }, function () { changed(); });
  M.extra.push(function () {
    frame.hidden = !area; if (!area) return;
    var n = M.now(), s = M.SIZE * Math.pow(2, n.view.z), st = frame.style;
    st.left = area.x0 * s - n.view.x * s + n.w / 2 + "px"; st.top = area.y0 * s - n.view.y * s + n.h / 2 + "px"; st.width = (area.x1 - area.x0) * s + "px"; st.height = (area.y1 - area.y0) * s + "px";
  });
  function set(a, fit) { area = a; changed(); if (fit) M.show({ x0: a.x0, x1: a.x1, y0: a.y0, y1: a.y1 }, 14); }
  function changed() {
    M.draw(); form_.area.value = area ? text(area) : ""; go.disabled = true;
    clearTimeout(timer); if (asked) { asked.abort(); asked = null; }
    if (!area) { size.textContent = "Search for a place, or tap the map in the middle of the area."; return; }
    size.textContent = M.km(wide(area)) + " × " + M.km(high(area)) + ". Working out the size…"; timer = setTimeout(measure, 900);
  }
  function measure() {
    var stop = asked = window.AbortController ? new AbortController() : { abort: function () {} }, about = M.km(wide(area)) + " × " + M.km(high(area)) + ". ";
    fetch("/operator/content/map/size?area=" + encodeURIComponent(form_.area.value) + "&detail=" + form_.detail.value + "&from=" + encodeURIComponent(form_.from.value) + "&name=" + encodeURIComponent(form_.name.value), { signal: stop.signal }).then(function (r) {
      return r.json().then(function (a) {
        if (stop !== asked) return;
        if (!r.ok) { size.textContent = about + a.error.charAt(0).toUpperCase() + a.error.slice(1) + "."; return; }
        var lost = a.replaces && form_.from.value;
        size.textContent = about + "This map is " + a.size + "." + (lost ? " There is a map with this name already. Choose another name." : a.replaces ? " It takes the place of the one with this name." : !form_.name.value ? " Give it a name." : ""); go.disabled = !!lost || !form_.name.value;
      });
    }).catch(function (e) { if (stop === asked && e.name !== "AbortError") size.textContent = about + "The size could not be worked out. The outpost did not answer."; });
  }
  api.tap = function (p) { set(area ? { x0: M.toX(p.lon) - (area.x1 - area.x0) / 2, x1: M.toX(p.lon) + (area.x1 - area.x0) / 2, y0: M.toY(p.lat) - (area.y1 - area.y0) / 2, y1: M.toY(p.lat) + (area.y1 - area.y0) / 2 } : round(p.lat, p.lon)); if (M.now().view.z < 7) M.show(area, 14); };
  api.located = function (p) { set(round(p.lat, p.lon), true); };
  api.failed = function () {
    if (failed || form_.from.value) return;
    failed = true; found.textContent = "";
    found.appendChild(el("p", "The map of the world could not be reached. It needs the Internet. " + (form_.from.options.length > 1 ? "You can still cut a map out of one that is here: choose it under “Cut it out of”." : ""), { className: "notice" }));
  };
  form_.reach.onchange = function () { if (area) { var m = middle(); set(round(m.lat, m.lon), true); } };
  form_.detail.onchange = function () { if (area) changed(); };
  form_.name.oninput = function () { named = !!this.value; if (area) changed(); };
  form_.from.onchange = function () { M.choose(this.value, !!area); if (this.value && !area) return; if (area) changed(); };

  // --- By name ----------------------------------------------------------------
  function pick(f) { if (!named) form_.name.value = f.name; set(read(f.box.join(",")), true); }
  function find() {
    var q = form_.where.value.trim(), at = q.match(/^\s*(-?\d+(?:\.\d+)?)[\s,]+(-?\d+(?:\.\d+)?)\s*$/); if (!q) return;
    found.textContent = "";
    if (at) { set(round(Number(at[1]), Number(at[2])), true); return; }
    found.appendChild(el("p", "Searching…", {}));
    fetch("/operator/content/map/find?q=" + encodeURIComponent(q)).then(function (r) { return r.json().then(function (a) {
      found.textContent = "";
      if (!r.ok) { found.appendChild(el("p", a.error.charAt(0).toUpperCase() + a.error.slice(1) + ".", { className: "error" })); return; }
      if (!a.found.length) { found.appendChild(el("p", "Nothing was found. Try a larger place nearby, or move the map.")); return; }
      var ul = el("ul", "", { className: "list spots" });
      a.found.forEach(function (f) { var li = el("li", "", { className: "item" }), b = el("button", f.full, { type: "button", className: "quiet" }); b.onclick = function () { pick(f); M.box.scrollIntoView({ block: "nearest" }); }; li.appendChild(b); ul.appendChild(li); });
      found.appendChild(ul); pick(a.found[0]);
    }); }).catch(function () { found.textContent = ""; found.appendChild(el("p", "The search did not answer. Move the map to the area instead.", { className: "error" })); });
  }
  $("[data-cut-find]").onclick = function (e) { e.preventDefault(); find(); };
  form_.where.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); find(); } });
  M.choose(form_.from.value, true);
  var was = read(form_.area.value), here = read(form.getAttribute("data-here") || "");
  if (was) set(was, true);
  else { changed(); if (here) M.show(here, 9); else M.go(25, 0, 1.2); }
})();
