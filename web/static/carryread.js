/* The page for reading parcels on a runner's own device. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  var box = $("[data-carry]");
  if (!box || !window.Carry || !window.Shelf || !window.indexedDB || !window.Promise || !window.TextDecoder || !Blob.prototype.arrayBuffer) return;
  box.hidden = false; $("[data-carry-none]").hidden = true;
  var status = $("[data-carry-status]"), find = $("[data-carry-find]"), list = $("[data-carry-list]"), more = $("[data-carry-more]"), names = {}, things = [], shown = 0, urls = [];
  function el(tag, text, cls) { var x = doc.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  function say(t) { status.textContent = t; }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }
  function day(t) { return new Date(t * 1000).toLocaleDateString(LOC, { day: "numeric", month: "short", year: "numeric" }); }
  function amount(n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB"; }

  var prose = Shelf.prose;

  // --- The list -------------------------------------------------------------------
  function gather() {
    return Promise.all([Carry.things(), Carry.cargo()]).then(function (x) {
      names = x[0].names; things = x[0].list;
      var waits = x[0].notes.filter(Carry.shareable).length, total = x[0].count + waits;
      $("[data-carry-count]").textContent = "You carry " + many(x[0].count, "thing", "things") + " from outposts" + (waits ? ", and " + many(waits, "thing that is", "things that are") + " waiting to be sent" : "") + ". " + (x[1].length ? (x[1].length === total ? "All" : x[1].length) + " can also go by sound or another link." : "None of it can go by sound or another link, because that is only for short news from the last two weeks.");
      $("[data-carry-have]").hidden = $("[data-carry-pass]").hidden = !total && !x[0].notes.length;
      $("[data-carry-waits]").hidden = !waits; leaf.hidden = !x[0].count; $("[data-leaf-none]").hidden = !!x[0].count;
      var from = $("[data-carry-from]"), keys = {}; from.textContent = "";
      things.forEach(function (t) { [t].concat(t.replies).forEach(function (y) { if (!y.note) keys[y.from.key] = (keys[y.from.key] || 0) + 1; }); });
      var u = el("ul", "", "list");
      Object.keys(keys).forEach(function (k) { var li = el("li", "", "item"); li.appendChild(el("strong", names[k])); li.appendChild(doc.createTextNode(" " + many(keys[k], "thing", "things"))); li.appendChild(el("p", Carry.code(k), "fp")); u.appendChild(li); });
      var de = el("details"); de.appendChild(el("summary", "From " + many(Object.keys(keys).length, "outpost", "outposts") + ", and their codes")); de.hidden = !Object.keys(keys).length; de.appendChild(el("p", "Compare a code with the one that someone there gave you, or that you find under Carry updates at that outpost.", "hint")); de.appendChild(u); from.appendChild(de);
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
  function meta(t) { if (t.note) return (t.who ? t.who + ", " : "") + "not posted yet, " + day(t.first); return (t.who && t.who !== names[t.from.key] ? t.who + (t.person && t.person.pronouns ? " (" + t.person.pronouns + ")" : "") + ", " : "") + (names[t.from.key] || "") + ", " + day(t.first || t.time) + (t.first && t.first < t.time ? ", changed " + day(t.time) : ""); }
  function fill(t, to) {
    to.appendChild(prose(t.body)); pictures(t, to);
    if (t.geo) to.appendChild(el("p", "At " + t.geo.lat.toFixed(5) + ", " + t.geo.lon.toFixed(5), "meta"));
    t.replies.forEach(function (r) { var q = el("div", "", "item"); q.appendChild(el("p", meta(r), "meta")); q.appendChild(prose(r.body)); pictures(r, q); to.appendChild(q); });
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
      if (t.from.ok === null && !t.note) li.appendChild(el("p", "This browser cannot check the signature.", "hint"));
      d.addEventListener("toggle", function () { if (d.open && !d.full) { d.full = true; fill(t, d); } });
      list.appendChild(li);
    });
    shown += 30; more.hidden = shown >= l.length;
    if (!l.length) list.appendChild(el("li", "Nothing found.", "item"));
  }
  find.onsubmit = function (e) { e.preventDefault(); draw(true); };
  find.q.oninput = find.kind.onchange = function () { draw(true); };
  more.onclick = function () { draw(false); };

  // shelve puts it all among the app's saved pages.
  function shelve() {
    var app = window.outpost && window.outpost.shelve, where = $("[data-carry-where]");
    if (!app) { where.hidden = true; return; }
    app(true).then(function (n) { where.hidden = !n; }, function () { where.hidden = true; });
  }

  // --- Making a parcel -------------------------------------------------------------
  var pack = $("[data-carry-make]"), told = $("[data-carry-made]");
  pack.onclick = function () {
    pack.disabled = true; told.textContent = "Packing.";
    Carry.makeParcel({ notes: $("[data-carry-with]").checked ? null : false }).then(function (p) {
      var saved = Carry.offer(p, "carried", $("[data-carry-out]"));
      told.textContent = "Packed " + many(p.count + p.notes, "thing", "things") + (p.pictures ? " and " + many(p.pictures, "picture", "pictures") : "") + ", " + amount(p.blob.size) + "." + (saved ? " The file is in your downloads." : "");
    }).catch(function (e) { told.textContent = "The parcel could not be made: " + (e && e.message || "unknown problem") + "."; }).then(function () { pack.disabled = false; });
  };

  // --- A page for people without the app ---------------------------------------------
  var leaf = $("[data-leaf]"), leafSaid = $("[data-leaf-said]"), leafBox = $("[data-leaf-out]");
  // An ordinary button, because those that send forms are off out of range.
  leaf.onsubmit = function (e) { e.preventDefault(); };
  leaf.querySelector("button").onclick = function () {
    var b = this, app = window.outpost;
    b.disabled = true; leafBox.textContent = ""; leafSaid.textContent = "Making the page.";
    Leaf.make({ days: Number(leaf.days.value), pictures: leaf.pictures.checked, trusted: leaf.getAttribute("data-trusted").split(" ").concat(app && app.load ? app.load("trusted", []) : []), hide: (doc.body.getAttribute("data-hide") || "").split(".").filter(Boolean) }).then(function (p) {
      var saved = Carry.offer(p, "news", leafBox);
      leafSaid.textContent = "The page has " + many(p.count, "thing", "things") + (p.pictures ? " and " + many(p.pictures, "picture", "pictures") : "") + ", " + amount(p.blob.size) + "." + (saved ? " The file is in your downloads." : "");
    }).catch(function (e) { leafSaid.textContent = "The page could not be made: " + (e && e.message || "unknown problem") + "."; }).then(function () { b.disabled = false; });
  };

  // --- Loading ---------------------------------------------------------------------
  function load(file) {
    say("Reading and checking the parcel.");
    return Carry.openParcel(file).then(function (p) {
      return Carry.keepParcel(p).then(function (n) {
        if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(function () {});
        say((n ? many(n, "new thing", "new things") : p.fresh ? "" : "Nothing new") + (p.fresh ? (n ? " and " : "") + many(p.fresh, "thing", "things") + " that people wrote, to pass on to an outpost," : "") + " from " + (p.key ? "the parcel of " + p.manifest.outpost : "a parcel") + ", made " + day(p.manifest.made) + "." + (p.bad ? " " + many(p.bad, "thing was", "things were") + " changed on the way and left out." : "") + (!p.key ? " Someone's device put this parcel together." : "") + (p.checked === null || p.key === "" && p.lines.length && p.lines[0].ok === null ? " This browser cannot check signatures, so an outpost has to do that." : ""));
        shelve(); if (window.outpost.arrived) window.outpost.arrived();
        if (p.fresh && window.outpost.flush && doc.documentElement.getAttribute("data-range") === "in") window.outpost.flush().catch(function () {});
        var out = $("[data-carry-files]"), l = p.left;
        out.textContent = "";
        if (l.length) {
          out.appendChild(el("h2", "Files that stay in the parcel")); out.appendChild(el("p", "Maps, archives, apps and very large files need an outpost to open them. Hand over the parcel file to bring them there, or save one here.", "hint"));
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
  $("[data-carry-clear]").onclick = function () { if (window.confirm("Delete everything you loaded here from this device?" + (/"on":true/.test(localStorage.getItem("runner")) ? " This also stops the app from carrying by itself." : ""))) Carry.clear().then(function () { say("Deleted from this device."); shelve(); return gather(); }); };
  if (window.launchQueue) window.launchQueue.setConsumer(function (l) { if (l.files && l.files[0]) l.files[0].getFile().then(load); });
  gather().catch(function () { say("This browser does not let the page keep anything. In a private window that is normal."); });
})();
