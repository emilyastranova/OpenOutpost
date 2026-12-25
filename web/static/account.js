/* Passkeys. Signing in with a username and password works without this file. */
(function () {
  "use strict";
  // Usernames have no spaces or capitals, so show what will be used.
  var u = document.querySelector("[data-username]");
  if (u) u.addEventListener("input", function () {
    var at = u.selectionStart, v = u.value.toLowerCase().replace(/\s/g, "-");
    if (v !== u.value) { u.value = v; u.setSelectionRange(at, at); }
  });
  if (!window.PublicKeyCredential || !navigator.credentials || !window.fetch) return;
  var $ = function (s) { return document.querySelector(s); }, out = $("[data-passkey-status]");
  function say(t) { if (out) out.textContent = t; }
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

  var add = $("[data-passkey-add]");
  if (add) {
    add.hidden = false;
    add.addEventListener("submit", function (ev) {
      ev.preventDefault(); say("Follow the steps your device shows.");
      post("new").then(function (o) {
        return navigator.credentials.create({ publicKey: {
          challenge: bytes(o.challenge), rp: { id: o.site, name: o.outpost }, user: { id: text(o.id), name: o.username + " at " + o.outpost, displayName: o.name },
          pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -8 }, { type: "public-key", alg: -257 }],
          excludeCredentials: (o.have || []).map(function (id) { return { type: "public-key", id: bytes(id) }; }),
          authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" }, timeout: 120000
        } });
      }).then(function (c) {
        var r = c.response;
        if (!r.getPublicKey || !r.getPublicKey()) throw new Error("this browser is too old for passkeys here");
        return post("add", { id: b64(c.rawId), clientData: b64(r.clientDataJSON), authData: b64(r.getAuthenticatorData()), publicKey: b64(r.getPublicKey()), name: add.elements.name.value });
      }).then(function () { location.reload(); }).catch(failed);
    });
  }

  var enter = $("[data-passkey-in]");
  if (enter) {
    enter.hidden = false;
    enter.querySelector("button").addEventListener("click", function () {
      say("");
      post("start").then(function (o) {
        return navigator.credentials.get({ publicKey: { challenge: bytes(o.challenge), rpId: o.site, userVerification: "required", timeout: 120000 } });
      }).then(function (c) {
        var r = c.response, long = $("form[action='/account/sign-in'] [name=long]");
        return post("sign-in", { id: b64(c.rawId), clientData: b64(r.clientDataJSON), authData: b64(r.authenticatorData), signature: b64(r.signature), long: !!(long && long.checked) });
      }).then(function () { location.href = enter.getAttribute("data-back") || "/account"; }).catch(failed);
    });
  }
})();
