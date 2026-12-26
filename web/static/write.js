/* The page with what this device keeps until an outpost is in range. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  var box = $("[data-write]");
  if (!box || !window.Carry || !window.indexedDB || !window.Promise || !window.TextDecoder || !window.outpost) return;
  var edit = $("[data-write-edit]"), editing = null, off = {}, KIND = { post: "Post", page: "Page", collection: "Collection", place: "Place", reply: "Reply" };
  function el(tag, text, cls) { var x = doc.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  function say(t) { $("[data-write-status]").textContent = t; }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }
  function name(n) { return n.title || (n.body || "").replace(/[*#`]/g, "").slice(0, 60) || "Without text"; }
  function day(t) { return new Date(t * 1000).toLocaleString(LOC, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }); }
  function where(n) { var id = Carry.noteId(n.ref); return n.replaces ? "" : n.kind === "page" || n.kind === "collection" ? "/community/" + id : n.kind === "post" ? "/board/" + id : n.kind === "place" ? "/maps/place/" + id : n.kind === "reply" && n.parent ? "/board/" + n.parent : ""; }
  function button(to, text, f) { var b = el("button", text, "quiet"); b.type = "button"; b.onclick = f; to.appendChild(b); to.appendChild(doc.createTextNode(" ")); return b; }
  function shelve() { return window.outpost.shelve ? window.outpost.shelve(true).catch(function () {}) : Promise.resolve(); }

  function draw() {
    return Carry.notes().then(function (l) {
      var mine = $("[data-mine]"), theirs = $("[data-theirs]"), titles = {}, others = 0, give = 0, send = 0;
      mine.textContent = theirs.textContent = "";
      l.forEach(function (n) { titles[Carry.noteId(n.ref)] = name(n); });
      l.forEach(function (n) {
        var li = el("li", "", "item"), top = el("label", "", "radio"), can = Carry.shareable(n), acts = el("p", "", "moderate"), url = where(n), m;
        if (can) {
          var c = el("input"); c.type = "checkbox"; c.checked = !off[n.ref]; c.onchange = function () { if (c.checked) delete off[n.ref]; else off[n.ref] = 1; }; top.appendChild(c); top.appendChild(doc.createTextNode(" ")); give++;
          top.appendChild(el("strong", name(n))); li.appendChild(top);
        } else li.appendChild(el("strong", name(n)));
        if (!n.draft) send++;
        m = (n.replaces ? "Change to a " : "") + (n.replaces ? n.kind : KIND[n.kind]) + (n.author ? " by " + n.author : "") + ", " + day(n.written);
        if (n.parent && titles[n.parent]) m += n.kind === "reply" ? ", to " + titles[n.parent] : ", in " + titles[n.parent];
        if ((n.pictures || []).length) m += ", " + many(n.pictures.length, "picture", "pictures");
        li.appendChild(el("p", m, "meta"));
        if (n.draft) li.appendChild(el("p", "A draft. It is not sent or passed on until you say so."));
        if (n.error) li.appendChild(el("p", "Refused the last time: " + n.error + ".", "error"));
        if (n.mine && n.at !== window.outpost.id) li.appendChild(el("p", "Written at another outpost with the same address. It is sent there.", "hint"));
        if (url) { var a = el("a", "Read", "button"); a.href = url; acts.appendChild(a); acts.appendChild(doc.createTextNode(" ")); }
        if (n.kind === "collection") { a = el("a", "Add a page", "button"); a.href = "/community/new#in=" + Carry.noteId(n.ref); acts.appendChild(a); acts.appendChild(doc.createTextNode(" ")); }
        if (n.kind === "collection" && can) button(acts, "Give only this", function () { var id = Carry.noteId(n.ref); make(l.filter(function (x) { return x === n || x.parent === id; }).map(function (x) { return x.ref; }), n.title); });
        if (n.mine) {
          button(acts, "Change", function () { open(n); });
          button(acts, n.draft ? "Send it when in range" : "Keep as a draft", function () { n.draft = !n.draft; Carry.putNote(n).then(draw).then(function () { if (!n.draft && window.outpost.flush && doc.documentElement.getAttribute("data-range") === "in") window.outpost.flush(); }); });
        }
        button(acts, "Delete", function () { if (window.confirm("Delete “" + name(n) + "” from this device?" + (n.passed ? " Copies that you gave to others stay with them." : " It was not sent."))) Carry.dropNotes([n.ref]).then(shelve).then(draw); });
        li.appendChild(acts);
        if (n.mine) mine.appendChild(li); else { theirs.appendChild(li); others++; }
      });
      if (l.length === others) mine.appendChild(el("li", "Nothing is waiting.", "item"));
      $("[data-theirs-box]").hidden = !others; $("[data-give-box]").hidden = !give; $("[data-send-box]").hidden = !send;
    });
  }
  function open(n) {
    editing = n; $("[data-edit-box]").hidden = false; $("[data-edit-title]").hidden = n.kind === "reply";
    edit.title.value = n.title || ""; edit.body.value = n.body || ""; edit.elements.author.value = n.author || "";
    var p = $("[data-edit-passed]"); p.hidden = !n.passed; p.textContent = "You gave a copy of this to someone. If theirs gets to the outpost first, that one counts, and not what you change here.";
    $("[data-edit-box]").scrollIntoView(); edit.elements[n.kind === "reply" ? "body" : "title"].focus();
  }
  $("[data-edit-stop]").onclick = function () { $("[data-edit-box]").hidden = true; editing = null; };
  edit.onsubmit = function (e) {
    e.preventDefault();
    var n = editing, title = edit.elements.title.value.trim(), body = edit.elements.body.value;
    if (!n) return;
    if (n.kind !== "reply" && !title) { say("Not saved: add a title."); return; }
    n.title = title; n.body = body; n.author = edit.elements.author.value.trim(); n.changed = Math.max(Math.floor(Date.now() / 1000), n.changed + 1); delete n.error;
    Carry.putNote(n).then(function () { editing = null; $("[data-edit-box]").hidden = true; say("Saved on this device."); return shelve(); }).then(draw).catch(function () { say("There is no room left on this device."); });
  };
  $("[data-send]").onclick = function () {
    var b = this; b.disabled = true; say("Sending.");
    window.outpost.flush(true).then(function () { say(""); }, function () { say("The outpost is out of range. Everything stays here until later."); }).then(function () { b.disabled = false; return draw(); });
  };
  function make(refs, title) {
    var st = $("[data-give-status]"), out = $("[data-give-out]");
    out.textContent = "";
    if (!refs.length) { st.textContent = "Tick something first."; return; }
    st.textContent = "Packing."; $("[data-give-box]").scrollIntoView();
    Carry.makeParcel({ news: false, notes: refs }).then(function (p) {
      var saved = Carry.offer(p, (title || "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "written", out);
      st.textContent = "Packed " + many(p.notes, "thing", "things") + "." + (saved ? " The file is in your downloads." : "");
    }).catch(function (e) { st.textContent = "The file could not be made: " + (e && e.message || "unknown problem") + "."; });
  }
  $("[data-give]").onclick = function () { Carry.notes().then(function (l) { make(l.filter(function (n) { return Carry.shareable(n) && !off[n.ref]; }).map(function (n) { return n.ref; })); }); };
  window.outpost.onsent = draw;
  draw().then(function () { box.hidden = false; $("[data-write-none]").hidden = true; }).catch(function () { $("[data-write-none]").textContent = "This browser does not let the page keep anything. In a private window that is normal."; });
})();
