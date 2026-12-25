// outpost.owner: who may change an entry a plugin keeps. It works on plain
// objects, and stores what it needs in the entry itself: "owner" and "helpers"
// are account IDs, "code" is the hash of a guest's code, and "staff" marks
// what the operator added without an account.
(function (o, host) {
  "use strict";
  var e = o.escape;
  function typed(form, field) { return String((form || {})[field || "code"] || "").replace(/\s+/g, "").toLowerCase().slice(0, 40); }
  // entered: they gave the code on the page for guest codes.
  function entered(req, x) { return !!(x.code && req.guest && req.guest === x.code); }
  function byCode(req, x, field) { if (entered(req, x)) return true; var c = typed(req.form, field); return !!(x.code && c && o.hash(c) === x.code); }
  function owns(req, x) { return !!(req.user && x.owner && req.user.id === x.owner); }
  function helps(req, x) { return !!(req.user && (x.helpers || []).indexOf(req.user.id) >= 0); }
  var own = {
    // claim marks who added x. A guest's code is returned, to be shown once.
    claim: function (req, x) {
      delete x.owner; delete x.helpers; delete x.code; delete x.staff;
      if (req.user) { x.owner = req.user.id; return ""; }
      if (req.operator) { x.staff = true; return ""; }
      var c = o.token(); x.code = o.hash(c); return c;
    },
    keep: function (from, to) { ["owner", "helpers", "code", "staff", "sample"].forEach(function (k) { if (from[k] !== undefined) to[k] = from[k]; else delete to[k]; }); return to; },
    // may: change it. controls: also remove it or choose helpers.
    may: function (req, x, field) { return !!(req.operator || owns(req, x) || helps(req, x) || byCode(req, x, field)); },
    controls: function (req, x, field) { return !!(req.operator || owns(req, x) || byCode(req, x, field)); },
    // known: allowed already, without typing a code.
    known: function (req, x) { return !!(req.operator || owns(req, x) || helps(req, x) || entered(req, x)); },
    possible: function (req, x) { return own.may(req, x); },
    refusal: function (x) { return x.code ? "That code does not belong to this." : "Only the person who added this, their helpers and the operator can change it."; },
    only: function (x, who) { return '<p class="hint">Only ' + (who || "the person who added this") + ", their helpers and the operator can change it." + (x.owner ? " If that is you, sign in." : x.code ? ' If that is you, <a href="/code">use your code</a>.' : "") + "</p>"; },
    field: function (req, x, label, name) {
      if (own.known(req, x) || !x.code) return "";
      return "<label>" + (label || "Code") + ' <span class="hint">given when it was added. If it is lost, ask the operator.</span><input name="' + (name || "code") + '" maxlength="40" autocomplete="off" required></label>';
    },
    receipt: function (code, what) {
      if (!code) return "<p>It belongs to your account, so you can change it whenever you are signed in.</p>";
      return "<p>Write down this code. You need it to change " + (what || "this") + ', and it is shown only once.</p><p class="code">' + code + "</p>" +
        '<p class="hint"><a href="/code">Use the code</a> when you want to change something. With an <a href="/account">account</a> you do not need codes.</p>';
    },
    guest: function (x) { return !x.owner && !x.staff && !x.sample; },
    // label is the name to show. Guests can type any name, so they are marked.
    label: function (x, name) {
      if (x.owner) { var p = host.person(x.owner); return p ? p.name : name || "Someone who has left"; }
      if (!own.guest(x)) return name || "The operator";
      return name ? name + " (guest)" : "A guest";
    },
    // person is the same as HTML, with a link to their page unless plain.
    person: function (x, name, plain) {
      var p = x.owner && host.person(x.owner);
      if (!p) return e(own.label(x, name));
      return (plain ? e(p.name) : (p.picture ? '<img class="face" src="' + e(p.picture) + '" alt="" width="24" height="24" loading="lazy"> ' : "") + '<a href="/people/' + e(p.username) + '">' + e(p.name) + "</a>") + (p.pronouns ? " (" + e(p.pronouns) + ")" : "");
    },
    nameError: function (req, name) { return host.nameFree(String(name || ""), !!req.user, !!req.operator); },
    settings: function (req, x) {
      if (!own.possible(req, x) || (helps(req, x) && !own.controls(req, x))) return "";
      var out = '<details><summary>Who can change this</summary><form method="post" class="form"><input type="hidden" name="action" value="owner"><label>Helpers <span class="hint">usernames, separated by commas</span><input name="helpers" maxlength="400" value="' +
        e(host.usernames(x.helpers || [])) + '"></label>' + (req.operator ? '<label>Owner <span class="hint">a username</span><input name="owner" maxlength="60" value="' + e(x.owner ? host.usernames([x.owner]) : "") + '"></label>' : "") +
        own.field(req, x) + (req.user && x.code && !owns(req, x) ? '<label class="radio"><input type="checkbox" name="adopt" value="1" checked> <span>Move it to my account, so I no longer need the code</span></label>' : "") + "<button>Save</button></form></details>";
      return out;
    },
    // save applies that form. It returns what is wrong, or "".
    save: function (req, x) {
      if (!own.controls(req, x)) return own.refusal(x);
      var h = host.find(String(req.form.helpers || ""));
      if (h.error) return h.error;
      var who = String(req.form.owner || "").trim(), other = null;
      if (req.operator && who) { other = host.find(who); if (other.error) return other.error; }
      if (h.ids.length) x.helpers = h.ids; else delete x.helpers;
      if (other && other.ids[0] !== x.owner) { x.owner = other.ids[0]; delete x.code; delete x.staff; }
      else if (req.form.adopt && req.user && byCode(req, x)) { x.owner = req.user.id; delete x.code; }
      return "";
    },
    // open is a copy that is safe to show or send to anyone.
    open: function (x) { var c = {}; Object.keys(x).forEach(function (k) { if (["owner", "helpers", "code", "staff", "sample"].indexOf(k) < 0) c[k] = x[k]; }); return c; }
  };
  o.owner = own;
})
