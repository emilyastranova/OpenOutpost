/* The page for reading parcels on a runner's own device. */
(function () {
  "use strict";
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  var box = $("[data-carry]");
  if (!box || !window.Carry || !window.indexedDB || !window.Promise || !window.TextDecoder || !Blob.prototype.arrayBuffer) return;
  box.hidden = false; $("[data-carry-none]").hidden = true;
  var status = $("[data-carry-status]"), find = $("[data-carry-find]"), list = $("[data-carry-list]"), more = $("[data-carry-more]"), names = {}, things = [], shown = 0, urls = [];
  function el(tag, text, cls) { var x = doc.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  function say(t) { status.textContent = t; }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }
  function day(t) { return new Date(t * 1000).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }); }
  function amount(n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; }

  // --- Text ---------------------------------------------------------------------
  // Enough of Markdown to read by. It only ever makes text and plain elements.
  function inline(p, s) {
    var m, re = /\*\*([^*]+)\*\*|\*([^*\s][^*]*)\*|`([^`]+)`|!?\[([^\]]*)\]\((\S+?)\)|(https?:\/\/[^\s<>)]+)/;
    while ((m = re.exec(s))) {
      if (m.index) p.appendChild(doc.createTextNode(s.slice(0, m.index)));
      if (m[1]) inline(p.appendChild(el("strong")), m[1]);
      else if (m[2]) inline(p.appendChild(el("em")), m[2]);
      else if (m[3]) p.appendChild(el("code", m[3]));
      else {
        var to = m[5] || m[6], a = /^https?:\/\//.test(to) ? el("a", m[4] || to) : el("span", m[4] || to);
        if (a.href !== undefined) { a.href = to; a.rel = "noopener nofollow"; }
        p.appendChild(a);
      }
      s = s.slice(m.index + m[0].length);
    }
    if (s) p.appendChild(doc.createTextNode(s));
  }
  function prose(text) {
    var out = el("div", "", "prose"), code = null, l = null, p = null;
    text.replace(/\r/g, "").split("\n").forEach(function (s) {
      var m;
      if (/^```/.test(s)) { if (code) code = null; else { code = out.appendChild(el("pre")); l = p = null; } return; }
      if (code) { code.appendChild(doc.createTextNode(s + "\n")); return; }
      if (!s.trim()) { p = null; if (l && !/^\s/.test(s)) l = null; return; }
      if ((m = /^#{1,6}\s+(.*)/.exec(s))) { l = p = null; inline(out.appendChild(el("h4")), m[1]); return; }
      if ((m = /^\s*(?:[-*]|(\d+)\.)\s+(.*)/.exec(s))) {
        var tag = m[1] ? "OL" : "UL";
        if (!l || l.nodeName !== tag) l = out.appendChild(el(tag));
        p = l.appendChild(el("li")); inline(p, m[2].replace(/^\[ \]/, "\u2610").replace(/^\[[xX]\]/, "\u2611"));
        return;
      }
      if (/^(-{3,}|\*{3,})$/.test(s.trim())) { l = p = null; out.appendChild(el("hr")); return; }
      if (p) p.appendChild(el("br")); else { l = null; p = out.appendChild(el("p")); }
      inline(p, s.replace(/^>\s?/, ""));
    });
    return out;
  }

  // --- The list -------------------------------------------------------------------
  function gather() {
    return Promise.all([Carry.all("items"), Carry.all("outposts")]).then(function (x) {
      var by = {}, newest = {};
      names = {}; x[1].forEach(function (o) { names[o.key] = o.name; });
      things = [];
      x[0].forEach(function (i) {
        var v = JSON.parse(i.data), r = v.record;
        if (!names[i.key]) names[i.key] = v.outpost;
        if (v.type === "contribution") {
          if (r.kind === "key" || r.expires && r.expires * 1000 < Date.now()) return;
          var t = { id: r.id, root: r.replaces || r.id, kind: r.kind, title: r.title || "", body: r.body || "", who: r.author || "", time: r.time, parent: r.parent, images: r.images || [], geo: r.geo, from: i, replies: [], first: r.time };
          var k = i.key + t.root, old = newest[k];
          if (old) { t.first = Math.min(t.first, old.first); if (old.time > t.time) { old.first = t.first; return; } }
          newest[k] = t;
        } else if (v.type === "entry" && v.value) {
          var o = v.value, f = [];
          Object.keys(o).forEach(function (n) { if (/^(string|number)$/.test(typeof o[n]) && !/^(id|title|name|item|owner|user|sample|time|changed|created|code|key|type|lat|lon)$/.test(n) && String(o[n]).trim()) f.push(n.charAt(0).toUpperCase() + n.slice(1).replace(/_/g, " ") + ": " + o[n]); });
          things.push({ id: v.target, kind: "entry", title: String(o.title || o.name || o.item || v.plugin), body: f.join("\n"), who: "", time: v.time > 1e11 ? v.time / 1000 : v.time || i.stamp, images: [], from: i, replies: [], first: 0, tag: v.plugin });
        }
      });
      Object.keys(newest).forEach(function (k) { by[newest[k].root] = newest[k]; });
      Object.keys(newest).forEach(function (k) {
        var t = newest[k], up = t.kind === "reply" && by[t.parent];
        if (up) up.replies.push(t); else things.push(t);
      });
      things.sort(function (a, b) { return (b.kind === "bulletin") - (a.kind === "bulletin") || (b.first || b.time) - (a.first || a.time); });
      $("[data-carry-have]").hidden = !x[0].length;
      var from = $("[data-carry-from]"), keys = {}; from.textContent = "";
      things.forEach(function (t) { [t].concat(t.replies).forEach(function (y) { keys[y.from.key] = (keys[y.from.key] || 0) + 1; }); });
      var u = el("ul", "", "list");
      Object.keys(keys).forEach(function (k) { var li = el("li", "", "item"); li.appendChild(el("strong", names[k])); li.appendChild(doc.createTextNode(" " + many(keys[k], "thing", "things"))); li.appendChild(el("p", Carry.code(k), "fp")); u.appendChild(li); });
      var de = el("details"); de.appendChild(el("summary", "From " + many(Object.keys(keys).length, "outpost", "outposts") + ", and their codes")); de.appendChild(el("p", "Compare a code with the one that the operator gave you, or that you find under Carry updates at that outpost.", "hint")); de.appendChild(u); from.appendChild(de);
      draw(true);
    });
  }
  function pictures(t, to) {
    t.images.forEach(function (im) {
      Carry.picture("pictures/" + im.id + ".jpg").then(function (b) {
        if (!b) { to.appendChild(el("p", "Picture not carried" + (im.caption ? ": " + im.caption : "") + ".", "meta")); return; }
        var f = el("figure"), i = el("img"), u = URL.createObjectURL(new Blob([b], { type: "image/jpeg" }));
        urls.push(u); i.src = u; i.alt = im.caption || ""; f.appendChild(i); if (im.caption) f.appendChild(el("figcaption", im.caption)); to.appendChild(f);
      }).catch(function () {});
    });
  }
  function meta(t) { return (t.who ? t.who + ", " : "") + (names[t.from.key] || "") + ", " + day(t.first || t.time) + (t.first && t.first < t.time ? ", changed " + day(t.time) : ""); }
  function fill(t, to) {
    to.appendChild(prose(t.body)); pictures(t, to);
    if (t.geo) to.appendChild(el("p", "At " + t.geo.lat.toFixed(5) + ", " + t.geo.lon.toFixed(5), "meta"));
    t.replies.sort(function (a, b) { return a.first - b.first; }).forEach(function (r) { var q = el("div", "", "item"); q.appendChild(el("p", meta(r), "meta")); q.appendChild(prose(r.body)); pictures(r, q); to.appendChild(q); });
  }
  var KIND = { bulletin: "Bulletin", page: "Page", place: "Place", reply: "Reply" };
  function draw(anew) {
    var q = find.q.value.trim().toLowerCase(), k = find.kind.value;
    if (anew) { list.textContent = ""; shown = 0; urls.forEach(function (u) { URL.revokeObjectURL(u); }); urls = []; }
    var l = things.filter(function (t) {
      return (!k || t.kind === k || k === "post" && t.kind === "reply") && (!q || (t.title + " " + t.body + " " + t.who + " " + t.replies.map(function (r) { return r.body; }).join(" ")).toLowerCase().indexOf(q) >= 0);
    });
    l.slice(shown, shown + 30).forEach(function (t) {
      var li = el("li", "", "item"), d = el("details"), s = el("summary"), text = t.title || t.body.replace(/[*#`]/g, "").slice(0, 80);
      s.appendChild(el("strong", text)); d.appendChild(s); li.appendChild(d);
      var tag = KIND[t.kind] || t.tag && t.tag.charAt(0).toUpperCase() + t.tag.slice(1);
      if (tag) li.insertBefore(el("span", tag, "tag"), d);
      li.appendChild(el("p", meta(t) + (t.replies.length ? ", " + many(t.replies.length, "reply", "replies") : ""), "meta"));
      if (t.from.ok === null) li.appendChild(el("p", "This browser cannot check the signature.", "hint"));
      d.addEventListener("toggle", function () { if (d.open && !d.full) { d.full = true; fill(t, d); } });
      list.appendChild(li);
    });
    shown += 30; more.hidden = shown >= l.length;
    if (!l.length) list.appendChild(el("li", "Nothing found.", "item"));
  }
  find.onsubmit = function (e) { e.preventDefault(); draw(true); };
  find.q.oninput = find.kind.onchange = function () { draw(true); };
  more.onclick = function () { draw(false); };

  // --- Loading ---------------------------------------------------------------------
  function load(file) {
    say("Reading and checking the parcel.");
    return Carry.openParcel(file).then(function (p) {
      return Carry.keepParcel(p).then(function (n) {
        if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(function () {});
        say((n ? many(n, "new thing", "new things") : "Nothing new") + " from the parcel of " + p.manifest.outpost + ", made " + day(p.manifest.made) + "." + (p.bad ? " " + many(p.bad, "thing was", "things were") + " changed on the way and left out." : "") + (p.checked === null ? " This browser cannot check signatures, so an outpost has to do that." : ""));
        var out = $("[data-carry-files]"), l = Object.keys(p.files).filter(function (f) { return /^(library|program)\//.test(f); });
        out.textContent = "";
        if (l.length) {
          out.appendChild(el("h2", "Files in this parcel")); out.appendChild(el("p", "These stay in the parcel, because they can be large. Save the ones you want.", "hint"));
          var u = out.appendChild(el("ul", "", "list"));
          l.forEach(function (f) { var li = el("li", "", "item"), a = el("a", f.split("/").pop()); a.href = "#"; a.onclick = function () { if (a.done) return; a.done = true; a.href = URL.createObjectURL(p.files[f]); a.download = f.split("/").pop(); }; li.appendChild(a); li.appendChild(doc.createTextNode(" " + amount(p.files[f].size))); u.appendChild(li); });
        }
        return gather();
      });
    }).catch(function (e) { say(e && e.name === "QuotaExceededError" ? "There is no room left on this device." : "This file could not be read: " + (e && e.message || "unknown problem") + "."); });
  }
  $("[data-carry-open]").onsubmit = function (e) { e.preventDefault(); };
  $("[data-carry-file]").onchange = function () { if (this.files[0]) load(this.files[0]); };
  var here = $("[data-carry-here]");
  here.onclick = function () {
    here.disabled = true; say("Loading. This can take a while if there are many pictures.");
    fetch("/carry/parcel?pictures=1", { credentials: "omit", cache: "no-store" }).then(function (r) { if (!r.ok) throw new Error("the outpost did not answer"); return r.blob(); }).then(load, function () { say("The outpost is out of range."); }).then(function () { here.disabled = false; });
  };
  $("[data-carry-clear]").onclick = function () { if (window.confirm("Delete everything you loaded here from this device?")) Carry.clear().then(function () { say("Deleted from this device."); return gather(); }); };
  if (window.launchQueue) window.launchQueue.setConsumer(function (l) { if (l.files && l.files[0]) l.files[0].getFile().then(load); });
  gather().catch(function () { say("This browser does not let the page keep anything. In a private window that is normal."); });
})();
