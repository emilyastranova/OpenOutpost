/* Choosing, cropping and turning a profile picture. Without this file, the
   outpost uses the middle of the picture. */
(function () {
  "use strict";
  var form = document.querySelector("[data-crop]");
  if (!form || !window.FormData || !window.fetch || !HTMLCanvasElement.prototype.toBlob) return;
  var $ = function (s) { return form.querySelector(s); };
  var pick = $("[type=file]"), box = $("[data-crop-box]"), view = $("canvas"), zoom = $("[data-zoom]"), tilt = $("[data-tilt]"), out = $("[data-crop-status]"), send = $("[data-plain]");
  var SIZE = 512, ctx = view.getContext("2d"), img = null;
  // The square being kept: its centre and side in the picture's own pixels.
  var x, y, side, quarter;

  function say(t) { out.textContent = t; }
  function angle() { return (quarter * 90 + Number(tilt.value)) * Math.PI / 180; }
  function spread() { var a = angle(); return Math.abs(Math.cos(a)) + Math.abs(Math.sin(a)); }
  function widest() { return Math.min(img.width, img.height) / spread(); }
  function clamp(v, half, all) { return Math.max(half, Math.min(all - half, v)); }
  function show() {
    side = widest() / Number(zoom.value);
    // A turned square reaches further, and must not leave the picture.
    var half = side * spread() / 2;
    x = clamp(x, half, img.width); y = clamp(y, half, img.height);
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.fillStyle = "#fff"; ctx.fillRect(0, 0, SIZE, SIZE);
    ctx.imageSmoothingQuality = "high";
    ctx.translate(SIZE / 2, SIZE / 2); ctx.rotate(angle()); ctx.scale(SIZE / side, SIZE / side);
    ctx.drawImage(img, -x, -y);
  }
  function move(dx, dy) { // in parts of the view
    var a = -angle();
    x -= (dx * Math.cos(a) - dy * Math.sin(a)) * side; y -= (dx * Math.sin(a) + dy * Math.cos(a)) * side;
    show();
  }
  function closer(by) { zoom.value = Math.max(1, Math.min(Number(zoom.max), Number(zoom.value) * by)); show(); }
  function close() { box.hidden = true; send.hidden = false; img = null; pick.value = ""; }

  pick.addEventListener("change", function () {
    var f = pick.files[0];
    if (!f) return;
    say("");
    var i = new Image(), u = URL.createObjectURL(f);
    i.onerror = function () { URL.revokeObjectURL(u); close(); say("This browser cannot open that file. Try a JPEG or PNG."); };
    i.onload = function () {
      // A smaller copy keeps dragging smooth, and spares phones' memory.
      var most = 2048 / Math.max(i.naturalWidth, i.naturalHeight), k = Math.min(1, most), c = document.createElement("canvas");
      c.width = Math.max(1, Math.round(i.naturalWidth * k)); c.height = Math.max(1, Math.round(i.naturalHeight * k));
      c.getContext("2d").drawImage(i, 0, 0, c.width, c.height);
      URL.revokeObjectURL(u);
      img = c; x = c.width / 2; y = c.height / 2; quarter = 0; zoom.value = 1; tilt.value = 0;
      box.hidden = false; send.hidden = true; show(); view.focus();
    };
    i.src = u;
  });

  // One finger moves, two fingers zoom.
  var down = {};
  function gap() { var k = Object.keys(down); return k.length < 2 ? 0 : Math.sqrt(Math.pow(down[k[0]].x - down[k[1]].x, 2) + Math.pow(down[k[0]].y - down[k[1]].y, 2)); }
  view.addEventListener("pointerdown", function (e) { view.setPointerCapture(e.pointerId); down[e.pointerId] = { x: e.clientX, y: e.clientY }; });
  view.addEventListener("pointermove", function (e) {
    var p = down[e.pointerId], n = Object.keys(down).length, w = view.clientWidth;
    if (!p || !img) return;
    var before = gap(), dx = e.clientX - p.x, dy = e.clientY - p.y;
    p.x = e.clientX; p.y = e.clientY;
    if (n > 1 && before) closer(gap() / before);
    move(dx / w / n, dy / w / n);
  });
  ["pointerup", "pointercancel"].forEach(function (k) { view.addEventListener(k, function (e) { delete down[e.pointerId]; }); });
  view.addEventListener("wheel", function (e) { e.preventDefault(); closer(e.deltaY < 0 ? 1.08 : 1 / 1.08); }, { passive: false });
  view.addEventListener("keydown", function (e) {
    var step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    if (step) move(step[0] * 0.03, step[1] * 0.03);
    else if (e.key === "+" || e.key === "=") closer(1.08);
    else if (e.key === "-") closer(1 / 1.08);
    else return;
    e.preventDefault();
  });
  zoom.addEventListener("input", show); tilt.addEventListener("input", show);
  Array.prototype.forEach.call(form.querySelectorAll("[data-turn-by]"), function (b) {
    b.addEventListener("click", function () { quarter += Number(b.getAttribute("data-turn-by")); show(); });
  });
  $("[data-crop-cancel]").addEventListener("click", function () { close(); say(""); });

  form.addEventListener("submit", function (ev) {
    if (!img) return;
    ev.preventDefault(); say("Saving…");
    view.toBlob(function (b) {
      var d = new FormData(); d.append("picture", b, "picture.jpg");
      fetch(form.action, { method: "POST", body: d, headers: { Accept: "application/json" } }).then(function (r) {
        return r.json().then(function (a) { if (!r.ok) throw new Error(a.error); location.href = "/account?saved=1"; });
      }).catch(function (e) { say("Not saved: " + e.message + "."); });
    }, "image/jpeg", 0.92);
  });
})();
