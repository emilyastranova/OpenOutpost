/* Lets the app carry parcels between outposts. A web app belongs to the
   outpost it came from and cannot reach another one directly. So it opens a
   page on the other outpost and hands the parcel over from window to window.
   That needs no certificate and no network between the two. */
(function () {
  "use strict";
  var doc = document;
  function $(s) { return doc.querySelector(s); }
  function load(k, d) { try { return JSON.parse(localStorage.getItem(k)) || d; } catch (e) { return d; } }
  function keep(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch (e) {} }
  function el(tag, text, props) { var e = doc.createElement(tag); if (text) e.textContent = text; for (var k in props || {}) e[k] = props[k]; return e; }
  function size(n) { return n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : n < 1e9 ? (n / 1e6).toFixed(1) + " MB" : (n / 1e9).toFixed(1) + " GB"; }
  if (!window.fetch || !window.Promise) return;

  function words(r) {
    var l = [];
    [[r.added, "new"], [r.updated, "updated"], [r.withdrawn, "taken back"], [r.known, "already there"], [r.refused, "refused"], [r.waiting, "waiting for the operator"], [(r.files || []).length, "files added"]].forEach(function (x) { if (x[0]) l.push(x[0] + " " + x[1]); });
    if (r.program) l.push("OpenOutpost " + r.program + " ready to install");
    return (l.join(", ") || "Nothing new") + ". " + (r.trust === "trusted" ? "The signature is genuine." : "Nobody there has confirmed " + r.outpost + " yet (code " + r.code + ").") + (r.skipped && r.skipped.length ? " " + r.skipped.join(". ") + "." : "");
  }

  // --- The receiving side ----------------------------------------------
  var here = $("[data-receive]");
  if (here) {
    var from = window.opener, say = function (t) { $("[data-receive-status]").textContent = t; };
    if (!from) { say("This page is opened by another outpost's app. To hand over a file, use the link below."); return; }
    var got = false;
    window.addEventListener("message", function (ev) {
      if (ev.source !== from || !ev.data || ev.data.openoutpost !== "parcel" || got || !(ev.data.blob instanceof Blob)) return;
      got = true;
      say("Receiving " + size(ev.data.blob.size) + "…");
      fetch("/api/v1/parcels?runner=" + encodeURIComponent(String(ev.data.runner || "")), { method: "POST", body: ev.data.blob }).then(function (r) {
        return r.json().then(function (a) {
          if (!r.ok) { say("The parcel was refused: " + a.error + "."); from.postMessage({ openoutpost: "refused", error: a.error }, ev.origin); got = false; return; }
          say("Parcel received from " + a.outpost + ".");
          $("[data-receive-result]").appendChild(el("p", words(a)));
          from.postMessage({ openoutpost: "receipt", id: ev.data.id, receipt: a }, ev.origin);
          var back = $("[data-receive-return]"), b = back.querySelector("button");
          back.hidden = false;
          b.onclick = function () {
            b.disabled = true; say("Packing…");
            fetch("/carry/parcel?pictures=1&for=" + encodeURIComponent(ev.data.key || "")).then(function (r) { if (!r.ok) throw 0; return r.blob(); }).then(function (blob) {
              from.postMessage({ openoutpost: "return", blob: blob, name: doc.title.split(" – ").pop(), key: here.getAttribute("data-key") }, ev.origin);
              say("Handed over. You can close this window and carry on.");
            }).catch(function () { b.disabled = false; say("The parcel could not be packed. Try again."); });
          };
        });
      }).catch(function () { got = false; say("The connection dropped. Send it again from the other window."); });
    });
    from.postMessage({ openoutpost: "ready", key: here.getAttribute("data-key") }, "*");
    return;
  }

  // --- The carrying side ------------------------------------------------
  var form = $("[data-carry-form]");
  if (!form || !window.isSecureContext || !("caches" in window)) return;
  var take = $("[data-carry-take]"), note = $("[data-carry-status]");
  take.hidden = false;

  function put(blob, about) {
    about.id = String(Date.now()) + Math.floor(Math.random() * 1000); about.time = Date.now(); about.size = blob.size;
    return caches.open("carry").then(function (c) { return c.put("/carry/held/" + about.id, new Response(blob)); }).then(function () {
      var l = load("carrying", []); l.push(about); keep("carrying", l);
      if (navigator.storage && navigator.storage.persist) navigator.storage.persist();
      show();
    });
  }
  function blobOf(p) { return caches.match("/carry/held/" + p.id).then(function (r) { if (!r) throw new Error("this browser no longer has that parcel"); return r.blob(); }); }
  function fileOf(p, b) { return new File([b], p.name.replace(/[^A-Za-z0-9]+/g, "-") + ".parcel", { type: "application/x-openoutpost-parcel" }); }

  take.onclick = function () {
    var q = new URLSearchParams(new FormData(form)), to = form.elements["for"];
    take.disabled = true; note.textContent = "Packing…";
    fetch("/carry/parcel?" + q).then(function (r) { if (!r.ok) throw 0; return r.blob(); }).then(function (b) {
      return put(b, { name: $("[data-carry-form]").getAttribute("data-name"), key: form.getAttribute("data-key"), to: to.value ? to.options[to.selectedIndex].text : "" });
    }).then(function () { note.textContent = "Ready to go. Open this app at the next outpost."; })
      .catch(function () { note.textContent = "The parcel could not be saved. This browser may be short of space, or the outpost is out of range."; })
      .then(function () { take.disabled = false; });
  };

  function hand(p, address, status) {
    if (!/^https?:\/\//.test(address)) address = "http://" + address;
    var origin;
    try { origin = new URL(address).origin; } catch (e) { status.textContent = "That is not an address."; return; }
    keep("lastoutpost", address);
    var win = window.open(origin + "/carry/receive");
    if (!win) { status.textContent = "The browser blocked the new window. Allow it, or save the parcel as a file."; return; }
    status.textContent = "Connecting…";
    var slow = setTimeout(function () { status.textContent = "No answer from that address. Check that you are on that outpost's Wi-Fi, or save the parcel as a file and upload it there."; }, 15000);
    window.addEventListener("message", function (ev) {
      if (ev.source !== win || ev.origin !== origin || !ev.data) return;
      var m = ev.data;
      if (m.openoutpost === "ready") {
        clearTimeout(slow); status.textContent = "Handing it over…";
        blobOf(p).then(function (b) { win.postMessage({ openoutpost: "parcel", id: p.id, blob: b, key: form.getAttribute("data-key"), runner: form.elements.runner.value }, origin); })
          .catch(function (e) { status.textContent = "Could not read the parcel: " + e.message + "."; });
      } else if (m.openoutpost === "receipt") {
        var l = load("carrying", []);
        l.forEach(function (x) { if (x.id === p.id) x.done = (x.done || []).concat([{ at: origin, time: Date.now(), text: words(m.receipt) }]); });
        keep("carrying", l); show();
      } else if (m.openoutpost === "refused") status.textContent = "Refused: " + m.error + ".";
      else if (m.openoutpost === "return" && m.blob instanceof Blob) put(m.blob, { name: String(m.name || "Another outpost"), key: String(m.key || ""), to: form.getAttribute("data-name") });
    });
  }

  function show() {
    var l = load("carrying", []), ul = $("[data-carried]");
    $("[data-carrying]").hidden = !l.length; ul.textContent = "";
    l.forEach(function (p) {
      var li = el("li", "", { className: "item" }), tools = el("div", "", { className: "moderate" }), status = el("p", "", { className: "hint" });
      li.appendChild(el("strong", "From " + p.name + (p.to ? " to " + p.to : "")));
      li.appendChild(el("p", size(p.size) + ", packed " + new Date(p.time).toLocaleString(), { className: "meta" }));
      (p.done || []).forEach(function (d) { li.appendChild(el("p", "Delivered to " + d.at + ", " + new Date(d.time).toLocaleString() + ". " + d.text)); });
      if (p.key !== form.getAttribute("data-key")) li.appendChild(el("p", "It is handed over by itself when you open this app back at " + form.getAttribute("data-name") + "."));
      else {
        var label = el("label", "Address of the next outpost"), where = el("input", "", { value: load("lastoutpost", ""), placeholder: "outpost.local:8080", autocomplete: "off" }), go = el("button", "Hand it over", { type: "button", className: "main" });
        label.appendChild(where); li.appendChild(label);
        go.onclick = function () { hand(p, where.value.trim(), status); };
        tools.appendChild(go);
      }
      var save = el("button", "Save as a file", { type: "button" });
      save.onclick = function () { blobOf(p).then(function (b) { var a = el("a", "", { href: URL.createObjectURL(b), download: fileOf(p, b).name }); a.click(); }); };
      tools.appendChild(save);
      if (navigator.canShare && navigator.canShare({ files: [new File(["x"], "x.parcel")] })) {
        var share = el("button", "Share", { type: "button" });
        share.onclick = function () { blobOf(p).then(function (b) { return navigator.share({ files: [fileOf(p, b)] }); }).catch(function () {}); };
        tools.appendChild(share);
      }
      var del = el("button", "Throw away", { type: "button" });
      del.onclick = function () { caches.open("carry").then(function (c) { return c["delete"]("/carry/held/" + p.id); }).then(function () { keep("carrying", load("carrying", []).filter(function (x) { return x.id !== p.id; })); show(); }); };
      tools.appendChild(del); li.appendChild(tools); li.appendChild(status); ul.appendChild(li);
    });
  }
  show();
  window.addEventListener("storage", show);
})();
