/* Brings the numbers on the Load page up to date while someone looks. */
(function () {
  "use strict";
  var doc = document, timer = 0;
  // A screen that flickers is only drawn again when asked.
  if (!window.fetch || !window.DOMParser || doc.documentElement.classList.contains("eink")) return;
  function next() { clearTimeout(timer); if (!doc.hidden) timer = setTimeout(ask, 3000); }
  function ask() {
    fetch(location.pathname, { cache: "no-store", headers: { "X-Live": "1" } }).then(function (r) { if (!r.ok) throw 0; return r.text(); }).then(function (t) {
      var a = doc.querySelector("[data-load]"), b = new DOMParser().parseFromString(t, "text/html").querySelector("[data-load]");
      if (a && b) a.parentNode.replaceChild(doc.importNode(b, true), a);
    }).then(next, next); // out of range, the last numbers stay
  }
  doc.addEventListener("visibilitychange", next);
  next();
})();
