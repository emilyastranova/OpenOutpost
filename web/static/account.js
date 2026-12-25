/* Accounts: passkeys and the profile form. Both work in a simpler way without this file. */
(function () {
  "use strict";
  // Usernames have no spaces or capitals, so show what will be used.
  var u = document.querySelector("[data-username]");
  if (u) u.addEventListener("input", function () {
    var at = u.selectionStart, v = u.value.toLowerCase().replace(/\s/g, "-");
    if (v !== u.value) { u.value = v; u.setSelectionRange(at, at); }
  });
  // Ways to reach someone: add and remove rows without saving in between.
  var more = document.querySelector("[data-way-more]");
  if (more) (function () {
    var set = more.parentNode, most = +set.getAttribute("data-ways");
    function rows() { return set.querySelectorAll(".way-row"); }
    function count() { more.hidden = rows().length >= most; }
    function removable(row) {
      var b = document.createElement("button"); b.type = "button"; b.className = "plain way-gone"; b.textContent = "Remove";
      b.onclick = function () {
        if (rows().length > 1) row.parentNode.removeChild(row);
        else Array.prototype.forEach.call(row.querySelectorAll("input,textarea"), function (e) { e.value = ""; });
        count(); more.focus();
      };
      row.appendChild(b);
    }
    var blank = rows()[0].cloneNode(true);
    Array.prototype.forEach.call(blank.querySelectorAll("input,textarea"), function (e) { e.value = ""; e.removeAttribute("value"); e.textContent = ""; });
    Array.prototype.forEach.call(rows(), removable);
    more.type = "button";
    more.onclick = function () { var r = blank.cloneNode(true); removable(r); set.insertBefore(r, more); count(); r.querySelector("input").focus(); };
  })();
  if (!window.PublicKeyCredential || !navigator.credentials || !window.fetch) return;
  var $ = function (s) { return document.querySelector(s); }, out = $("[data-passkey-status]");
  function say(t) { if (out) { out.hidden = !t; out.textContent = t; } }
  function each(s, f) { Array.prototype.forEach.call(document.querySelectorAll(s), f); }
  // A first guess at what to call this device.
  function device() {
    var a = navigator.userAgent, m = [[/iPhone/, "iPhone"], [/iPad/, "iPad"], [/Android/, "Android device"], [/CrOS/, "Chromebook"], [/Windows/, "Windows computer"], [/Mac OS/, "Mac"], [/Linux/, "Linux computer"]];
    for (var i = 0; i < m.length; i++) if (m[i][0].test(a)) return m[i][1];
    return "Passkey";
  }
  function b64(buf) {
    var s = "", b = new Uint8Array(buf);
    for (var i = 0; i < b.length; i++) s += String.fromCharCode(b[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }
  function bytes(s) {
    var t = atob(s.replace(/-/g, "+").replace(/_/g, "/")), b = new Uint8Array(t.length);
    for (var i = 0; i < t.length; i++) b[i] = t.charCodeAt(i);
    return b;
  }
  function text(s) { return new TextEncoder().encode(s); }
  function post(step, v) {
    return fetch("/account/passkey/" + step, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(v || {}) }).then(function (r) {
      return r.json().then(function (a) { if (!r.ok) throw new Error(a.error); return a; });
    });
  }
  function failed(e) {
    if (e.name === "NotAllowedError") say("Nothing was changed. If your device never asked you, accept this outpost's certificate on the Offline page first.");
    else if (e.name === "InvalidStateError") say("This device already has a passkey for this account.");
    else say(e.message.charAt(0).toUpperCase() + e.message.slice(1) + ".");
  }

  // Both ask the device, and resolve to what the outpost checks.
  function make(o) {
    say("Follow the steps your device shows.");
    return navigator.credentials.create({ publicKey: {
      challenge: bytes(o.challenge), rp: { id: o.site, name: o.outpost }, user: { id: text(o.id), name: o.username + " at " + o.outpost, displayName: o.name },
      pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -8 }, { type: "public-key", alg: -257 }],
      excludeCredentials: (o.have || []).map(function (id) { return { type: "public-key", id: bytes(id) }; }),
      authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" }, timeout: 120000
    } }).then(function (c) {
      var r = c.response;
      if (!r.getPublicKey || !r.getPublicKey()) throw new Error("this browser is too old for passkeys here. Use a password instead");
      return { id: b64(c.rawId), clientData: b64(r.clientDataJSON), authData: b64(r.getAuthenticatorData()), publicKey: b64(r.getPublicKey()) };
    });
  }
  function use() {
    say("");
    return post("start").then(function (o) {
      return navigator.credentials.get({ publicKey: { challenge: bytes(o.challenge), rpId: o.site, userVerification: "required", timeout: 120000 } });
    }).then(function (c) {
      var r = c.response;
      return { id: b64(c.rawId), clientData: b64(r.clientDataJSON), authData: b64(r.authenticatorData), signature: b64(r.signature) };
    });
  }

  var add = $("[data-passkey-add]");
  if (add) {
    add.hidden = false;
    add.elements.name.value = device();
    add.addEventListener("submit", function (ev) {
      ev.preventDefault();
      post("new").then(make).then(function (p) { p.name = add.elements.name.value; return post("add", p); }).then(function () { location.reload(); }).catch(failed);
    });
  }

  var confirm = $("[data-passkey-confirm]");
  if (confirm) {
    confirm.hidden = false;
    confirm.querySelector("button").addEventListener("click", function () {
      use().then(function (p) { return post("confirm", p); }).then(function () { location.hash = "security"; location.reload(); }).catch(failed);
    });
  }

  function enter(form) {
    return use().then(function (p) { p.long = form.elements.long.checked; return post("sign-in", p); }).then(function () { location.href = form.getAttribute("data-back") || "/account"; });
  }
  function join(form) {
    var name = form.elements.username, me;
    if (!name.reportValidity()) return Promise.resolve();
    return post("join", { username: name.value }).then(function (o) { me = o; return make(o); }).then(function (p) {
      p.user = me.id; p.username = me.username; p.name = device(); p.long = form.elements.long.checked;
      return post("create", p);
    }).then(function (a) {
      $("[data-receipt] [data-name]").textContent = a.username; $("[data-receipt] [data-code]").textContent = a.code;
      $("[data-entry]").hidden = true; $("[data-receipt]").hidden = false; window.scrollTo(0, 0);
    });
  }
  // Passkeys come first, and the password is one tap away.
  each("form[data-choice]", function (form) {
    var key = form.querySelector("[data-with-key]"), pass = form.querySelector("[data-with-password]"), other = form.querySelector("[data-switch]"), status = form.querySelector("[data-status]");
    var go = form.getAttribute("data-choice") === "create" ? join : enter, first, touched = false;
    function show(k) {
      first = k; key.hidden = !k; pass.hidden = k; other.hidden = false;
      other.textContent = k ? "Use a password instead" : "Use a passkey instead";
      // A hidden field must not hold up the form.
      Array.prototype.forEach.call(pass.querySelectorAll("input"), function (i) { i.disabled = k; });
    }
    function start() { touched = true; out = status; say(""); go(form).catch(failed); }
    other.addEventListener("click", function () { touched = true; out = status; say(""); show(!first); });
    key.querySelector("button").addEventListener("click", start);
    form.addEventListener("submit", function (ev) { if (first) { ev.preventDefault(); start(); } });
    show(!form.hasAttribute("data-password-first"));
    // Without a screen lock or a security key, a password is the way in.
    if (PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable) PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable().then(function (ok) { if (!ok && !touched) show(false); }).catch(function () {});
  });
})();
