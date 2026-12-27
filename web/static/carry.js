/* What a runner's device needs to carry news by itself: reading parcels and
   what came over a link, checking signatures, keeping it all on the device, and
   the exchange that docs/LINKS.md describes, from the runner's side. Pages of
   plugins may use it too. */
(function () {
  "use strict";
  // --- Bytes ----------------------------------------------------------------
  var utf = window.TextEncoder ? new TextEncoder() : null, text = window.TextDecoder ? new TextDecoder() : null;
  function bytes(s) { return utf.encode(s); }
  function join() {
    var n = 0, i, a = arguments, out;
    for (i = 0; i < a.length; i++) n += a[i].length;
    out = new Uint8Array(n);
    for (i = 0, n = 0; i < a.length; i++) { out.set(a[i], n); n += a[i].length; }
    return out;
  }
  function hex(b) { return Array.prototype.map.call(b, function (x) { return (x < 16 ? "0" : "") + x.toString(16); }).join(""); }
  function unhex(s) { var o = new Uint8Array(s.length / 2); for (var i = 0; i < o.length; i++) o[i] = parseInt(s.substr(i * 2, 2), 16); return o; }
  function to64(b) { return btoa(String.fromCharCode.apply(null, b)).replace(/=+$/, ""); }
  function from64(s) { s = atob(s); var o = new Uint8Array(s.length); for (var i = 0; i < o.length; i++) o[i] = s.charCodeAt(i); return o; }
  function random(n) { return crypto.getRandomValues(new Uint8Array(n)); }

  var K = [], START = [];
  (function () { // the constants are digits of roots of the first primes
    function part(x) { return (x - Math.floor(x)) * 4294967296 | 0; }
    for (var n = 2; K.length < 64; n++) {
      for (var d = 2; d * d <= n && n % d; d++);
      if (d * d <= n) continue;
      if (START.length < 8) START.push(part(Math.sqrt(n)));
      K.push(part(Math.pow(n, 1 / 3)));
    }
  })();
  function sha256(m) {
    var h = START.slice(), n = (m.length + 72) >> 6 << 6, b = new Uint8Array(n), v = new DataView(b.buffer), w = new Int32Array(64), i, j;
    b.set(m); b[m.length] = 128;
    v.setUint32(n - 8, Math.floor(m.length / 536870912)); v.setUint32(n - 4, m.length << 3);
    function r(x, k) { return x >>> k | x << 32 - k; }
    for (j = 0; j < n; j += 64) {
      for (i = 0; i < 16; i++) w[i] = v.getInt32(j + i * 4);
      for (; i < 64; i++) w[i] = (r(w[i - 2], 17) ^ r(w[i - 2], 19) ^ w[i - 2] >>> 10) + w[i - 7] + (r(w[i - 15], 7) ^ r(w[i - 15], 18) ^ w[i - 15] >>> 3) + w[i - 16] | 0;
      var s = h.slice();
      for (i = 0; i < 64; i++) {
        var t = s[7] + (r(s[4], 6) ^ r(s[4], 11) ^ r(s[4], 25)) + (s[4] & s[5] ^ ~s[4] & s[6]) + K[i] + w[i] | 0, u = (r(s[0], 2) ^ r(s[0], 13) ^ r(s[0], 22)) + (s[0] & s[1] ^ s[0] & s[2] ^ s[1] & s[2]) | 0;
        s = [t + u | 0, s[0], s[1], s[2], s[3] + t | 0, s[4], s[5], s[6]];
      }
      for (i = 0; i < 8; i++) h[i] = h[i] + s[i] | 0;
    }
    var out = new DataView(new ArrayBuffer(32));
    for (i = 0; i < 8; i++) out.setInt32(i * 4, h[i]);
    return new Uint8Array(out.buffer);
  }
  function hmac(key, m) {
    var a = new Uint8Array(64), b = new Uint8Array(64), i;
    if (key.length > 64) key = sha256(key);
    for (i = 0; i < 64; i++) { a[i] = (key[i] || 0) ^ 54; b[i] = (key[i] || 0) ^ 92; }
    return sha256(join(b, sha256(join(a, m))));
  }

  // --- Names ------------------------------------------------------------------
  function secret(words, purpose) {
    return sha256(bytes("openoutpost " + purpose + " v1\n" + words.split(/\s+/).filter(Boolean).join(" ").toLowerCase()));
  }
  function peerOf(key) { return hex(sha256(bytes("openoutpost peer v1\n" + key)).subarray(0, 4)); }
  function versionOf(item, key) {
    return hex(sha256(bytes(item.type + "\n" + key + "\n" + (item.record ? item.record.id : item.target) + "\n" + item.stamp)).subarray(0, 6));
  }
  function code(key) {
    var h = sha256(join(bytes("openoutpost code\n"), from64(key))), out = "", acc = 0, bits = 0, i = 0;
    while (out.length < 23) {
      if (bits < 5) { acc = acc << 8 | h[i++]; bits += 8; }
      bits -= 5;
      if (out.length % 6 === 5) out += "-";
      out += "23456789ABCDEFGHJKLMNPQRSTUVWXYZ".charAt(acc >> bits & 31); acc &= 255;
    }
    return out;
  }

  // --- Unpacking ----------------------------------------------------------------
  var WORDS = " the and for you with that this have from are will can not your please bring there was they all any but our out who when where what need offer notice news water food help road bridge clinic school meeting power radio market tomorrow today morning evening Monday Tuesday Wednesday Thursday Friday Saturday Sunday January February March April May June July August September October November December \\n\\n- **\",\"expires\":1\",\"geo\":{\"lat\":,\"lon\":,\"images\":[{\"id\":\"\",\"width\":1600,\"height\":1200,\"bytes\":,\"caption\":\"\",\"full\":\"jpg\",\"full_size\":[{\"key\":\"\",\"outpost\":\"\",\"time\":17}]{\"type\":\"withdraw\",\"outpost\":\"\",\"stamp\":,\"target\":\"{\"type\":\"contribution\",\"outpost\":\"\",\"stamp\":1,\"endorsed\":true,\"record\":{\"id\":\"\",\"kind\":\"bulletin\",\"time\":17,\"author\":\"\",\"kind\":\"reply\",\"time\":17,\"author\":\"Anonymous\",\"user\":\"\",\"member\":true,\"body\":\"\",\"parent\":\"\",\"replaces\":\"\",\"kind\":\"post\",\"time\":17,\"author\":\"\",\"title\":\"\",\"body\":\"\",\"category\":\"notice\",\"category\":\"news\",\"category\":\"need\",\"category\":\"offer\",\"category\":\"note\"}}";
  var LEN = [], DIST = [];
  (function () {
    var i, b = 3;
    for (i = 0; i < 28; i++) { var e = i < 8 ? 0 : (i >> 2) - 1; LEN.push([b, e]); b += 1 << e; }
    LEN.push([258, 0]);
    for (i = 0, b = 1; i < 30; i++) { var f = i < 4 ? 0 : (i >> 1) - 1; DIST.push([b, f]); b += 1 << f; }
  })();
  function huffman(lengths) { // count of codes by length, and symbols in order
    var c = new Uint16Array(16), at = new Uint16Array(16), s = [], i;
    for (i = 0; i < lengths.length; i++) c[lengths[i]]++;
    c[0] = 0;
    for (i = 1; i < 16; i++) at[i] = at[i - 1] + c[i - 1];
    for (i = 0; i < lengths.length; i++) if (lengths[i]) s[at[lengths[i]]++] = i;
    return { c: c, s: s };
  }
  function inflate(b, before, most) {
    var out = new Uint8Array(before.length + most), n = before.length, at = 0, bit = 0;
    out.set(before);
    function take(k) {
      var v = 0;
      for (var i = 0; i < k; i++) { if (at >= b.length) throw new Error("cut off"); v |= (b[at] >> bit & 1) << i; if (++bit === 8) { bit = 0; at++; } }
      return v;
    }
    function symbol(h) {
      for (var code = 0, first = 0, index = 0, l = 1; l < 16; l++) {
        code |= take(1);
        if (code - first < h.c[l]) return h.s[index + code - first];
        index += h.c[l]; first = first + h.c[l] << 1; code <<= 1;
      }
      throw new Error("damaged");
    }
    function room(k) { if (n + k > out.length) throw new Error("too long"); }
    for (var last = 0; !last;) {
      last = take(1);
      var type = take(2), lit, dist, i, l, k;
      if (type === 0) {
        if (bit) { bit = 0; at++; }
        l = b[at] | b[at + 1] << 8; at += 4; room(l);
        if (at + l > b.length) throw new Error("cut off");
        out.set(b.subarray(at, at + l), n); n += l; at += l;
        continue;
      }
      if (type === 3) throw new Error("damaged");
      if (type === 1) {
        for (l = [], i = 0; i < 288; i++) l.push(i < 144 ? 8 : i < 256 ? 9 : i < 280 ? 7 : 8);
        lit = huffman(l); for (l = [], i = 0; i < 30; i++) l.push(5); dist = huffman(l);
      } else {
        var a = take(5) + 257, d = take(5) + 1, c = take(4) + 4, order = [16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15];
        for (l = [], i = 0; i < 19; i++) l.push(0);
        for (i = 0; i < c; i++) l[order[i]] = take(3);
        var h = huffman(l);
        for (l = []; l.length < a + d;) {
          var s = symbol(h);
          if (s < 16) l.push(s);
          else for (k = s === 16 ? 3 + take(2) : s === 17 ? 3 + take(3) : 11 + take(7), s = s === 16 ? l[l.length - 1] : 0; k; k--) l.push(s);
        }
        lit = huffman(l.slice(0, a)); dist = huffman(l.slice(a, a + d));
      }
      for (;;) {
        var x = symbol(lit);
        if (x === 256) break;
        if (x < 256) { room(1); out[n++] = x; continue; }
        x = LEN[x - 257]; k = x[0] + take(x[1]);
        var y = DIST[symbol(dist)], back = y[0] + take(y[1]);
        if (back > n) throw new Error("damaged");
        for (room(k); k; k--, n++) out[n] = out[n - back];
      }
    }
    return out.slice(before.length, n);
  }
  // expand undoes the compact form. sender is the key of the outpost that
  // sent it.
  function expand(b, sender) {
    var passed = !!(b[0] & 16), whole = b, line = { key: sender };
    if ((b[0] & ~16) !== 1) throw new Error("unknown form");
    if (passed) b = b.subarray(0, b.length - 64);
    line.sig = to64(b.subarray(1, 65)); b = b.subarray(65);
    if (passed) {
      line.key = to64(b.subarray(0, 32)); b = b.subarray(32);
      line.by = { key: sender, what: whole.subarray(0, whole.length - 64), sig: whole.subarray(whole.length - 64) };
    }
    b = inflate(b, bytes(WORDS), 262144);
    for (var n = 0, k = 0, i = 0; ; i++) { n |= (b[i] & 127) << k; k += 7; if (!(b[i] & 128)) break; }
    i++;
    if (n) line.path = JSON.parse(text.decode(b.subarray(i, i + n)));
    line.data = text.decode(b.subarray(i + n));
    return line;
  }
  // pack makes the compact form of a line. The outpost that wrote it counts as
  // the sender, so nobody has to sign it once more.
  function pack(line) {
    return squeeze(join([0], bytes(line.data))).then(function (b) { return join([1], from64(line.sig), b); });
  }
  // check says whether a signature is right, or null if this browser cannot tell.
  function verify(key, sig, purpose, data) {
    if (!window.crypto || !crypto.subtle) return Promise.resolve(null);
    return crypto.subtle.importKey("raw", from64(key), { name: "Ed25519" }, false, ["verify"]).then(function (k) {
      return crypto.subtle.verify({ name: "Ed25519" }, k, typeof sig === "string" ? from64(sig) : sig, join(bytes("openoutpost " + purpose + " v1\n"), data));
    }).then(function (ok) { return ok; }, function () { return null; });
  }
  // --- What people wrote out of range ---------------------------------------------
  // A note is something no outpost has yet. Its reference is random, and decides
  // the address it will have at every outpost, whoever brings it there.
  function squeeze(b) { // DEFLATE, for links
    if (!window.CompressionStream) return Promise.reject(new Error("this browser cannot pack"));
    var z;
    try { z = new CompressionStream("deflate-raw"); } catch (e) { return Promise.reject(e); }
    var w = z.writable.getWriter();
    w.write(b); w.close();
    return new Response(z.readable).arrayBuffer().then(function (x) { return new Uint8Array(x); });
  }
  function noteId(ref) { return hex(sha256(bytes("openoutpost note v1\n" + ref)).subarray(0, 10)); }
  function noteVersion(n) { return hex(sha256(bytes("note\n" + n.ref + "\n" + n.changed)).subarray(0, 6)); }
  // proof lets an outpost know the writer's code later, without having seen it.
  function proof(ref, code) { return hex(sha256(bytes("thing " + noteId(ref) + "\0" + code.toLowerCase()))); }
  function newCode() {
    var l = "abcdefghjkmnpqrstuvwxyz23456789", s = "", b;
    while (s.length < 11) { if (s.length === 5) s += "-"; b = random(1)[0]; if (b < 248) s += l.charAt(b % 31); }
    return s;
  }
  // mark gives something that is about to be sent its reference and its code.
  function mark(p) {
    if (!p.ref) { p.ref = hex(random(16)); p.mycode = newCode(); p.proof = proof(p.ref, p.mycode); }
    return p;
  }
  var KINDS = { collection: 0, page: 1, post: 2, place: 3, reply: 4 };
  function inOrder(l) { return l.sort(function (a, b) { return KINDS[a.kind] - KINDS[b.kind] || a.written - b.written; }); }
  // wire is a note as it travels.
  function wire(n) {
    var o = {};
    ["ref", "kind", "title", "body", "author", "category", "parent", "lat", "lon", "line", "days", "written", "changed", "proof"].forEach(function (k) { if (n[k]) o[k] = n[k]; });
    if (n.pictures && n.pictures.length) o.pictures = n.pictures.map(function (p) { return { file: "notes/" + p.id + ".jpg", caption: p.caption || "" }; });
    return o;
  }
  // A note that someone else made is only text, but it has to make sense.
  function sound(o) {
    if (!o || !/^[0-9a-f]{32}$/.test(o.ref) || !(o.kind in KINDS) || o.parent && !/^([0-9a-f]{20}|none)$/.test(o.parent)) return null;
    var n = { ref: o.ref, kind: o.kind, written: Number(o.written) || 0, changed: Number(o.changed) || 0, pictures: [] };
    ["title", "body", "author", "category", "parent", "lat", "lon", "line", "days", "proof"].forEach(function (k) { if (typeof o[k] === "string") n[k] = o[k].slice(0, 102400); });
    (Array.isArray(o.pictures) ? o.pictures : []).slice(0, 6).forEach(function (p) { var m = /^notes\/([0-9a-f]{20})\.jpg$/.exec(p && p.file); if (m) n.pictures.push({ id: m[1], caption: String(p.caption || "").slice(0, 200) }); });
    return n;
  }
  function notes() { return all("notes").then(inOrder); }
  function shareable(n) { return !n.draft && !n.replaces; }
  // putNote keeps a note, with pictures as [{b: ArrayBuffer, caption}] if there
  // are new ones.
  function putNote(n, pics) {
    var now = Math.floor(Date.now() / 1000);
    n.written = n.written || now; n.pictures = n.pictures || [];
    return Promise.all((pics || []).map(function (p) { return digest(new Uint8Array(p.b)).then(function (h) { n.pictures.push({ id: h.slice(0, 20), caption: p.caption || "" }); return ["pictures/" + h.slice(0, 20) + ".jpg", p.b]; }); })).then(function (l) {
      return work(["notes", "pictures"], "readwrite", function (s, t) { l.forEach(function (x) { t.put(x[1], x[0]); }); s.put(n); });
    }).then(changed).then(function () { return n; });
  }
  // takeNotes keeps what others wrote. Newer copies replace older ones, but
  // never what was written on this device.
  function takeNotes(list, how) {
    var fresh = 0;
    return work(["notes"], "readwrite", function (s) {
      list.forEach(function (n) {
        var q = s.get(n.ref);
        q.onsuccess = function () {
          if (q.result && (q.result.mine || q.result.changed >= n.changed)) return;
          fresh++; n.how = how; n.got = Date.now(); s.put(n);
        };
      });
    }).then(function () { if (fresh) changed(); return fresh; });
  }
  function dropNotes(refs) {
    return all("notes").then(function (l) {
      var gone = l.filter(function (n) { return refs.indexOf(n.ref) >= 0; }), used = {};
      l.forEach(function (n) { if (refs.indexOf(n.ref) < 0) (n.pictures || []).forEach(function (p) { used[p.id] = 1; }); });
      return work(["notes", "pictures"], "readwrite", function (s, t) {
        gone.forEach(function (n) { s["delete"](n.ref); (n.pictures || []).forEach(function (p) { if (!used[p.id]) t["delete"]("pictures/" + p.id + ".jpg"); }); });
      });
    }).then(changed);
  }
  // settle lets go of notes that have come back as news from an outpost, and
  // leaves word for app.js to tell.
  function settle() {
    return Promise.all([all("notes"), all("items")]).then(function (x) {
      var at = {}, done = [];
      if (!x[0].length) return;
      x[1].forEach(function (i) { var v = JSON.parse(i.data); if (v.record) at[v.record.id] = v; });
      x[0].forEach(function (n) { var v = at[noteId(n.ref)]; if (v) { done.push(n.ref); if (n.mine) tell({ title: n.title, kind: n.kind, id: v.record.id, code: n.mycode, at: n.at, outpost: v.outpost }); } });
      return done.length ? dropNotes(done) : null;
    });
    function tell(x) { try { var l = JSON.parse(localStorage.getItem("arrived")) || []; l.push(x); localStorage.setItem("arrived", JSON.stringify(l)); } catch (e) {} }
  }

  function check(line) { return verify(line.key, line.sig, "item", bytes(line.data)); }

  // --- Parcels ------------------------------------------------------------------
  // open reads a parcel, which is a tar file, without loading all of it.
  function openParcel(file) {
    var files = {}, count = 0;
    function get(from, n) {
      var b = file.slice(from, from + n);
      return b.arrayBuffer ? b.arrayBuffer() : new Promise(function (ok, bad) { var r = new FileReader(); r.onload = function () { ok(r.result); }; r.onerror = bad; r.readAsArrayBuffer(b); });
    }
    function next(at, long) {
      return get(at, 512).then(function (x) {
        var b = new Uint8Array(x);
        if (b.length < 512 || !b[0]) return;
        function str(from, n) { for (var s = "", i = from; i < from + n && b[i]; i++) s += String.fromCharCode(b[i]); return s; }
        var size = b[124] & 128 ? b.subarray(128, 136).reduce(function (a, c) { return a * 256 + c; }, 0) : parseInt(str(124, 12), 8) || 0, type = str(156, 1) || "0", name = str(345, 155), end = at + 512 + Math.ceil(size / 512) * 512;
        if (str(257, 5) !== "ustar" || ++count > 100000) throw new Error("this is not a parcel");
        name = (name ? name + "/" : "") + str(0, 100);
        if (type === "x") return get(at + 512, size).then(function (t) {
          var l = {}; text.decode(new Uint8Array(t)).split("\n").forEach(function (s) { var m = /^\d+ (\w+)=(.*)$/.exec(s); if (m) l[m[1]] = m[2]; });
          return next(end, l);
        });
        if (long && long.size) { size = +long.size; end = at + 512 + Math.ceil(size / 512) * 512; }
        files[(long && long.path) || name] = file.slice(at + 512, at + 512 + size);
        return next(end);
      });
    }
    function read(name) {
      if (!files[name]) throw new Error("this is not a parcel");
      return new Response(files[name]).text();
    }
    return next(0).then(function () { return read("manifest.json"); }).then(function (t) {
      var s = JSON.parse(t), p = { manifest: JSON.parse(s.data), key: s.key, files: files };
      // A runner's own parcel is not signed as a whole, only the things in it.
      return (s.key ? verify(s.key, s.sig, "parcel", bytes(s.data)) : Promise.resolve(true)).then(function (ok) { if (ok === false) throw new Error("it was changed on the way"); p.checked = ok; return read("items.jsonl"); })
        .then(function (t) { p.lines = t.split("\n").filter(Boolean).map(function (l) { return JSON.parse(l); }); return !p.key && files["notes.jsonl"] ? read("notes.jsonl") : ""; })
        .then(function (t) {
          p.notes = t.split("\n").filter(Boolean).slice(0, 500).map(function (l) { return sound(JSON.parse(l)); }).filter(Boolean);
          return p;
        });
    });
  }

  // --- What is on this device -------------------------------------------------
  var opened = null;
  function db() {
    return opened || (opened = new Promise(function (ok, bad) {
      var r = indexedDB.open("carry", 3);
      r.onupgradeneeded = function (e) {
        var d = r.result;
        if (e.oldVersion < 1) { d.createObjectStore("items", { keyPath: "id" }); d.createObjectStore("pictures"); d.createObjectStore("outposts", { keyPath: "key" }); }
        if (e.oldVersion < 2) d.createObjectStore("files", { keyPath: "id" });
        d.createObjectStore("notes", { keyPath: "ref" });
      };
      r.onsuccess = function () { r.result.onversionchange = function () { r.result.close(); opened = null; }; ok(r.result); }; r.onerror = function () { opened = null; bad(r.error); };
    }));
  }
  function work(stores, how, f) {
    return db().then(function (d) {
      return new Promise(function (ok, bad) {
        var t = d.transaction(stores, how), out = f.apply(null, stores.map(function (s) { return t.objectStore(s); }));
        t.oncomplete = function () { ok(out && "result" in out ? out.result : out); }; t.onerror = t.onabort = function () { bad(t.error); };
      });
    });
  }
  // changed tells the app that its saved pages no longer match what is carried.
  function changed() { try { localStorage.setItem("carried", String(Date.now())); } catch (e) {} }
  // keep stores lines that were checked: {key, sig, data, path, ok}. Newer
  // versions replace older ones. It says how many were new.
  function keep(lines) {
    var fresh = 0;
    return work(["items"], "readwrite", function (s) {
      lines.forEach(function (l) {
        var i = JSON.parse(l.data), id = l.key + "\n" + (i.type === "person" ? "@" + i.person.username : i.record ? i.record.id : i.target || l.sig);
        var q = s.get(id);
        q.onsuccess = function () {
          if (q.result && q.result.stamp >= i.stamp) return;
          fresh++;
          s.put({ id: id, stamp: i.stamp, type: i.type, key: l.key, sig: l.sig, data: l.data, path: l.path, ok: l.ok, got: Date.now(), blob: l.blob, sender: l.sender, how: l.how || "sound" });
        };
      });
    }).then(function () { if (fresh) changed(); return settle(); }).then(function () { return fresh; });
  }
  function name(key, called, how) { return work(["outposts"], "readwrite", function (s) { s.put({ key: key, name: called, how: how, at: Date.now() }); }); }
  function all(store) { return work([store], "readonly", function (s) { return s.getAll(); }); }
  function picture(id) { return work(["pictures"], "readonly", function (s) { return s.get(id); }); }
  // checkAll drops lines whose signature is wrong.
  function checkAll(lines) {
    return Promise.all(lines.map(function (l) { return check(l).then(function (ok) { l.ok = ok; return l; }); })).then(function (l) { return l.filter(function (x) { return x.ok !== false; }); });
  }
  function keepParcel(p) {
    var pics = Object.keys(p.files).filter(function (f) { return /^(pictures|faces)\/[\w-]+\.(jpg|png)$/.test(f); });
    p.notes.forEach(function (n) { n.pictures = n.pictures.filter(function (x) { return p.files["notes/" + x.id + ".jpg"]; }); n.pictures.forEach(function (x) { pics.push("notes/" + x.id + ".jpg"); }); });
    p.lines.forEach(function (l) {
      l.how = "parcel";
      if (p.key && l.key !== p.key) l.path = (l.path || []).concat({ key: p.key, outpost: p.manifest.outpost, time: p.manifest.made });
      if (l.via) { l.sender = l.via.key; l.blob = from64(l.via.blob); delete l.via; }
    });
    return checkAll(p.lines).then(function (l) { p.bad = p.lines.length - l.length; return keep(l); }).then(function (n) {
      return Promise.all(pics.map(function (f) { return new Response(p.files[f]).arrayBuffer().then(function (b) { return [f, b]; }); })).then(function (l) {
        return work(["pictures"], "readwrite", function (s) { l.forEach(function (x) { s.put(x[1], x[0].replace(/^notes/, "pictures")); }); });
      }).then(tidyFaces).then(function () { return takeNotes(p.notes, "parcel"); }).then(function (m) { p.fresh = m; return settle(); }).then(function () { return p.key && name(p.key, p.manifest.outpost, "parcel"); }).then(function () { return keepFiles(p); }).then(function () { changed(); return n; });
    });
  }
  // Files that a browser can open by itself, as the outpost would send them.
  var OPENS = { pdf: "application/pdf", mp4: "video/mp4", m4v: "video/mp4", webm: "video/webm", ogv: "video/ogg", mp3: "audio/mpeg", ogg: "audio/ogg", opus: "audio/ogg", m4a: "audio/mp4", wav: "audio/wav", jpg: "image/jpeg", jpeg: "image/jpeg", png: "image/png", gif: "image/gif", webp: "image/webp", txt: "text/plain; charset=utf-8", md: "text/plain; charset=utf-8", epub: "application/epub+zip", pmtiles: "application/octet-stream", html: "text/html; charset=utf-8", htm: "text/html; charset=utf-8" };
  // keepFiles puts them with the saved pages. p.kept and p.left say which.
  function keepFiles(p) {
    p.kept = []; p.left = [];
    var o = window.outpost, can = window.isSecureContext && "caches" in window && o && o.cache && window.crypto && crypto.subtle;
    return (p.manifest.files || []).reduce(function (before, f) {
      if (f.kind !== "library" && f.kind !== "program" || !p.files[f.path]) return before;
      return before.then(function () {
        var name = f.path.split("/").pop(), type = OPENS[(/\.(\w+)$/.exec(name) || [])[1]], blob = p.files[f.path], info = {};
        if (f.kind === "program" || !type || !can || f.size > 3e8) { p.left.push(f.path); return; }
        try { info = JSON.parse(f.proof.data).info || {}; } catch (e) {}
        return (navigator.storage && navigator.storage.estimate ? navigator.storage.estimate() : Promise.resolve(null)).then(function (e) {
          if (e && e.quota - e.usage < f.size * 1.2 + 2e7) throw new Error("room");
          return blob.arrayBuffer();
        }).then(function (b) {
          return crypto.subtle.digest("SHA-256", b).then(function (h) {
            if (hex(new Uint8Array(h)) !== f.sha256) throw new Error("damaged");
            var id = f.sha256.slice(0, 20), url = "/carry/file/" + id + "/" + encodeURIComponent(name), head = { "Content-Type": type, "X-Carried": "1", "X-Content-Type-Options": "nosniff" };
            if (/html/.test(type)) head["Content-Security-Policy"] = "sandbox allow-scripts allow-popups allow-forms allow-modals"; // like at an outpost
            return o.cache("saved").then(function (c) { return c.put(url, new Response(b, { headers: head })); }).then(function () {
              return work(["files"], "readwrite", function (s) { s.put({ id: id, url: url, name: name, title: info.title || name.replace(/\.\w+$/, ""), origin: info.origin || "", license: info.license || "", size: f.size, type: type, key: p.key, from: p.manifest.outpost, got: Date.now() }); });
            }).then(function () {
              if (!/\.pmtiles$/.test(name)) return;
              var m = { path: "own/" + id, title: (info.title || name.replace(/\.\w+$/, "")) + " (you carry it)", own: true, url: url, size: f.size, version: "own" };
              o.keep("ownmaps", o.load("ownmaps", []).filter(function (x) { return x.path !== m.path; }).concat([m]));
            });
          });
        }).then(function () { p.kept.push(f.path); }, function () { p.left.push(f.path); });
      });
    }, Promise.resolve());
  }
  // over reports whether an entry has reached the end that its outpost gave it.
  function over(i) { var m = /"until":(\d+)/.test(i.data) && JSON.parse(i.data).until; return !!m && m < Date.now(); }
  function dropEnded(items) {
    var old = items.filter(over);
    return old.length ? work(["items"], "readwrite", function (s) { old.forEach(function (i) { s["delete"](i.id); }); }) : Promise.resolve();
  }
  // tidyFaces lets go of pictures that people have replaced or taken down.
  function tidyFaces() {
    return Promise.all([all("items"), pictureNames()]).then(function (x) {
      var used = {}, old;
      x[0].forEach(function (i) { var p = i.type === "person" && JSON.parse(i.data).person; if (p && !p.gone && p.picture) used["faces/" + p.picture + ".jpg"] = 1; });
      old = x[1].filter(function (n) { return n.indexOf("faces/") === 0 && !used[n]; });
      return old.length && work(["pictures"], "readwrite", function (s) { old.forEach(function (n) { s["delete"](n); }); });
    });
  }
  function clear() { // but not what is still waiting to be sent
    return notes().then(function (l) {
      var used = {}; l.forEach(function (n) { n.pictures.forEach(function (p) { used["pictures/" + p.id + ".jpg"] = 1; }); });
      return work(["items", "pictures", "outposts", "files"], "readwrite", function (a, b, c, d) {
        a.clear(); c.clear(); d.clear();
        var q = b.getAllKeys(); q.onsuccess = function () { q.result.forEach(function (k) { if (!used[k]) b["delete"](k); }); };
      });
    }).then(function () {
      // Otherwise it would all come back by itself.
      try { var r = JSON.parse(localStorage.getItem("runner")); if (r) { r.on = false; localStorage.setItem("runner", JSON.stringify(r)); } localStorage.removeItem("runner-seen"); } catch (e) {}
      changed();
    });
  }
  // forget lets go of single things, by the names they are stored under.
  function forget(ids) { return work(["items", "files"], "readwrite", function (a, b) { ids.forEach(function (i) { a["delete"](i); b["delete"](i); }); }).then(changed); }
  function pictureNames() { return work(["pictures"], "readonly", function (s) { return s.getAllKeys(); }); }

  // things puts together what the items say: the newest version of everything,
  // with its replies.
  function things() {
    return Promise.all([all("items"), all("outposts"), notes()]).then(function (x) {
      dropEnded(x[0]).catch(function () {});
      var by = {}, newest = {}, names = {}, out = [];
      x[1].forEach(function (o) { names[o.key] = o.name; });
      // What outposts say about the people there. It counts for all that they
      // wrote since they have their account, so a new name is on older posts too.
      var people = {};
      x[0].forEach(function (i) {
        var p = i.type === "person" && JSON.parse(i.data).person;
        if (p && !p.gone) people[i.key + "/" + p.username] = { key: i.key, username: p.username, name: p.name || p.username, pronouns: p.pronouns || "", face: /^[0-9a-f]{40}$/.test(p.picture || "") ? p.picture : "", since: p.since || 0, stamp: i.stamp };
      });
      x[0].forEach(function (i) {
        var v = JSON.parse(i.data), r = v.record;
        if (!names[i.key]) names[i.key] = v.outpost;
        if (v.type === "contribution") {
          if (![r.id, r.replaces || r.id, r.parent || r.id].every(function (y) { return /^[0-9a-f]{20}$/.test(y); })) return; // it becomes part of an address
          if (r.kind === "key" || r.expires && r.expires * 1000 < Date.now()) return;
          var t = { id: r.id, root: r.replaces || r.id, kind: r.kind, title: r.title || "", body: r.body || "", who: r.author || "", category: r.category || "", expires: r.expires, time: r.time, parent: r.parent, images: r.images || [], geo: r.geo, line: r.line || "", from: i, replies: [], first: r.time, ids: [i.id] };
          var one = r.kind !== "bulletin" && !r.fingerprint && r.user && people[i.key + "/" + r.user];
          if (one && one.since <= r.time) { t.who = one.name; t.person = one; }
          var k = i.key + t.root, old = newest[k];
          if (old) {
            old.ids = t.ids = old.ids.concat(t.ids); t.first = Math.min(t.first, old.first);
            if (old.time > t.time) { old.first = t.first; return; }
          }
          newest[k] = t;
        } else if (v.type === "entry" && v.value && /^[a-z][\w-]*$/.test(v.plugin)) {
          if (over(i)) return;
          var o = v.value, f = [];
          Object.keys(o).forEach(function (n) { if (/^(string|number)$/.test(typeof o[n]) && !/^(id|title|name|item|owner|user|sample|time|changed|created|ends|code|key|type|lat|lon)$/.test(n) && String(o[n]).trim()) f.push(n.charAt(0).toUpperCase() + n.slice(1).replace(/_/g, " ") + ": " + o[n]); });
          out.push({ id: v.target, root: v.target, kind: "entry", title: String(o.title || o.name || o.item || v.plugin), body: f.join("\n"), who: "", time: v.time > 1e11 ? v.time / 1000 : v.time || i.got / 1000, images: [], from: i, replies: [], first: 0, tag: v.plugin, ids: [i.id] });
        }
      });
      x[2].forEach(function (n) {
        if (n.replaces) return; // the page it changes is at the outpost
        var id = noteId(n.ref), lat = parseFloat(n.lat), lon = parseFloat(n.lon), page = n.kind === "collection";
        newest["note" + id] = { id: id, root: id, kind: page ? "page" : n.kind, title: n.title || "", body: n.body || "", who: n.author || "", category: page ? "collection" : n.category || "", time: n.changed || n.written, first: n.written, parent: n.parent, images: n.pictures || [], line: n.line || "", geo: isFinite(lat) && isFinite(lon) ? { lat: lat, lon: lon } : null, from: { key: "", ok: null, stamp: n.changed, got: n.got || n.written * 1000 }, replies: [], ids: [n.ref], note: n };
      });
      Object.keys(newest).forEach(function (k) { by[newest[k].root] = newest[k]; });
      Object.keys(newest).forEach(function (k) {
        var t = newest[k], up = t.kind === "reply" && by[t.parent];
        if (up) up.replies.push(t); else out.push(t);
      });
      out.sort(function (a, b) { return (b.kind === "bulletin") - (a.kind === "bulletin") || (b.first || b.time) - (a.first || a.time); });
      out.forEach(function (t) { t.replies.sort(function (a, b) { return a.first - b.first; }); });
      return { list: out, names: names, people: people, count: x[0].length, notes: x[2] };
    });
  }

  // --- Making a parcel ----------------------------------------------------------
  function digest(b) {
    if (window.crypto && crypto.subtle) return crypto.subtle.digest("SHA-256", b).then(function (h) { return hex(new Uint8Array(h)); });
    return Promise.resolve(hex(sha256(b)));
  }
  function tarHead(name, size) {
    var b = new Uint8Array(512), sum = 0, i;
    function put(at, s) { b.set(bytes(s), at); }
    function octal(n, w) { n = n.toString(8); while (n.length < w) n = "0" + n; return n; }
    put(0, name); put(100, "0000644\0"); put(108, "0000000\0"); put(116, "0000000\0"); put(124, octal(size, 11) + "\0"); put(136, "00000000000\0"); put(148, "        "); put(156, "0"); put(257, "ustar\x0000");
    for (i = 0; i < 512; i++) sum += b[i];
    put(148, octal(sum, 6) + "\0 ");
    return b;
  }
  // makeParcel packs everything carried here into one file, whichever way it
  // came. The device has no key that outposts know, so the parcel as a whole is
  // not signed, only each item in it. o chooses: news false leaves out what has
  // come from outposts, pick chooses among it, notes lists the references of those to take, or is
  // false for none.
  function makeParcel(o) {
    o = o || {};
    return Promise.all([o.news === false ? [] : all("items"), pictureNames(), o.notes === false ? [] : notes()]).then(function (x) {
      var mine = x[2].filter(function (n) { return shareable(n) && (!o.notes || o.notes.indexOf(n.ref) >= 0); }), had = {}, drawn = [];
      x[1].forEach(function (n) { had[n] = 1; });
      mine.forEach(function (n) { n.pictures.forEach(function (p) { if (had["pictures/" + p.id + ".jpg"] && drawn.indexOf(p.id) < 0) drawn.push(p.id); }); });
      var used = {}, lines = x[0].filter(function (i) {
        var v = JSON.parse(i.data), r = v.record;
        if (i.ok === false || over(i) || o.pick && !o.pick(i) || r && r.expires && r.expires * 1000 < Date.now()) return false;
        if (r) (r.images || []).forEach(function (im) { used["pictures/" + im.id] = 1; });
        if (v.person && v.person.picture) used["faces/" + v.person.picture] = 1;
        return true;
      }).map(function (i) {
        var l = { data: i.data, key: i.key, sig: i.sig };
        if (i.path && i.path.length) l.path = i.path;
        // What an outpost passed on by a link has that outpost's signature too.
        if (i.blob && i.sender && i.sender !== i.key) l.via = { key: i.sender, blob: btoa(String.fromCharCode.apply(null, i.blob)) };
        return JSON.stringify(l) + "\n";
      });
      if (!lines.length && !mine.length) throw new Error("there is nothing to pack");
      var text = bytes(lines.join("")), names = x[1].filter(function (n) { return used[n.replace(/(-full)?\.(jpg|png)$/, "")]; });
      return Promise.all([{ path: "items.jsonl", kind: "items", b: text }].concat(names.map(function (n) { return picture(n).then(function (b) { return { path: n, kind: n.indexOf("faces/") === 0 ? "face" : "picture", b: new Uint8Array(b) }; }); }), drawn.map(function (id) {
        return picture("pictures/" + id + ".jpg").then(function (b) { return { path: "notes/" + id + ".jpg", kind: "note-picture", b: new Uint8Array(b) }; });
      }))).then(function (files) {
        if (mine.length) files.push({ path: "notes.jsonl", kind: "notes", b: bytes(mine.map(function (n) { return JSON.stringify(wire(n)) + "\n"; }).join("")) });
        return Promise.all(files.map(function (f) { return digest(f.b); })).then(function (sums) {
          var m = { format: 1, id: hex(random(10)), outpost: "A runner", version: "", made: Math.floor(Date.now() / 1000), since: 0, through: 0, count: lines.length, files: files.map(function (f, i) { return { path: f.path, kind: f.kind, size: f.b.length, sha256: sums[i] }; }) };
          var parts = [];
          [{ path: "manifest.json", b: bytes(JSON.stringify({ data: JSON.stringify(m), key: "", sig: "" })) }].concat(files).forEach(function (f) { parts.push(tarHead(f.path, f.b.length), f.b, new Uint8Array((512 - f.b.length % 512) % 512)); });
          parts.push(new Uint8Array(1024));
          return { blob: new Blob(parts, { type: "application/x-openoutpost-parcel" }), count: lines.length, notes: mine.length, pictures: names.length + drawn.length };
        });
      }).then(function (p) {
        if (!mine.length) return p;
        return work(["notes"], "readwrite", function (s) { mine.forEach(function (n) { var q = s.get(n.ref); q.onsuccess = function () { if (q.result) { q.result.passed = Date.now(); s.put(q.result); } }; }); }).then(function () { return p; });
      });
    });
  }
  // offer shows how to hand a parcel, or a web page, over: straight to another app or device
  // where the browser can do that, or as a download.
  function offer(p, name, box) {
    var made, d = new Date(), date = d.getFullYear() + "-" + ("0" + (d.getMonth() + 1)).slice(-2) + "-" + ("0" + d.getDate()).slice(-2), web = p.blob.type === "text/html", full = name + "-" + date + (web ? ".html" : ".parcel"), b, a, u = URL.createObjectURL(p.blob);
    function can(n, t) { try { made = new File([p.blob], n, { type: t }); return navigator.canShare({ files: [made] }); } catch (e) { return false; } }
    box.textContent = "";
    // Android only lets browsers share files that it knows, such as text.
    if (navigator.share && navigator.canShare && (web ? can(full, "text/html") : can(full, "application/x-openoutpost-parcel") || can(full + ".txt", "text/plain"))) {
      b = document.createElement("button"); b.type = "button"; b.className = "main"; b.textContent = "Send it to someone";
      b.onclick = function () { navigator.share({ files: [made] }).catch(function (e) { if (e && e.name !== "AbortError") a.click(); }); };
      box.appendChild(b); box.appendChild(document.createTextNode(" "));
    }
    a = document.createElement("a"); a.className = "button"; a.textContent = "Save the file"; a.href = u; a.download = full; box.appendChild(a);
    if (!b) a.click();
    return !b;
  }

  // cargo lists what may go over a link: recent news, the most important first,
  // each with its short name and packed for the way.
  // Notes without pictures can go too.
  function cargo() {
    return Promise.all([news(), notes()]).then(function (x) {
      return Promise.all(x[1].filter(function (n) { return shareable(n) && !n.pictures.length; }).map(function (n) {
        return squeeze(bytes(JSON.stringify(wire(n)))).then(function (b) { return { id: noteVersion(n), data: join([2], b), note: n.ref, title: n.title || n.body }; }, function () { return null; });
      })).then(function (l) { return x[0].concat(l.filter(function (y) { return y && y.data.length <= 2500; })); });
    });
  }
  function news() {
    var since = Date.now() / 1000 - 14 * 86400, order = { bulletin: 0, post: 1, reply: 2 };
    return all("items").then(function (l) {
      l = l.map(function (x) { x.item = JSON.parse(x.data); return x; }).filter(function (x) {
        var r = x.item.record;
        return x.item.type === "withdraw" ? x.blob : x.item.type === "contribution" && r.kind in order && r.time > since && !r.signed && !(r.expires && r.expires * 1000 < Date.now());
      });
      l.sort(function (a, b) { var x = a.item.record, y = b.item.record; return (x ? order[x.kind] : 1) - (y ? order[y.kind] : 1) || (x ? x.time : a.stamp) - (y ? y.time : b.stamp); });
      return Promise.all(l.map(function (x) {
        return (x.blob ? Promise.resolve(x.blob) : pack(x)).then(function (b) { return { id: versionOf(x.item, x.key), title: x.item.record ? x.item.record.title || x.item.record.body : "", data: join(from64(x.blob ? x.sender : x.key), b) }; }, function () { return null; });
      }));
    }).then(function (l) { return l.filter(function (x) { return x && x.data.length <= 2500; }); });
  }

  // messages is all of the cargo for those who only listen: every piece once,
  // and often enough who is talking.
  function messages(list, o) {
    var id = random(32), self = unhex(peerOf(to64(id))), key = secret(o.words || "", "link messages"), out = [], step = o.size - 17;
    function add(b) { out.push(join(b, hmac(key, b).subarray(0, 4))); }
    list.forEach(function (c) {
      var of = Math.max(1, Math.ceil(c.data.length / step));
      for (var i = 0; i < of; i++) {
        if (out.length % 8 === 0) add(join([4], self, [2 | 4], id));
        add(join([3], self, unhex(c.id), [i, of], c.data.subarray(i * step, (i + 1) * step)));
      }
    });
    return out;
  }

  // --- The exchange -------------------------------------------------------------
  // o has: words, size, time(bytes) in ms, cargo, took(line), note(n), changed(),
  // and listen to never say anything.
  // The caller asks step(now) for messages to send, and hands over what it
  // hears.
  function Exchange(o) {
    var id = random(32), self = unhex(peerOf(to64(id))), key = secret(o.words || "", "link messages"), me = this;
    var peers = {}, parts = {}, replies = [], queue = [], round = null, free = 0, quiet = 0, helloAt = 0, helloed = -1e9, said = 0, have = {}, size = o.size;
    this.got = 0; this.given = 0; this.peers = peers; this.last = 0;
    (o.cargo || []).forEach(function (c) { have[c.id] = c; });
    function slot() { return o.time(90) * 1.5 + 10; }
    function patience() { return Math.max(3000, 3 * o.time(size)); }
    function seal(b) { return join(b, hmac(key, b).subarray(0, 4)); }
    function message(kind) { return seal(join.apply(null, [[kind], self].concat(Array.prototype.slice.call(arguments, 1)))); }
    function send(b, now) { free = now + o.time(b.length) + 50; return b; }
    function lacking(p) { return Object.keys(have).filter(function (i) { return !p.has[i] && !p.refused[i]; }); }
    // left says how many things are still to come or to go, as far as is known.
    this.left = function () { var n = 0; Object.keys(peers).forEach(function (p) { if (peers[p].key && !peers[p].deaf) n += lacking(peers[p]).length; }); return n; };
    // partial counts what has come in part, for the next time round.
    this.partial = function () { return Object.keys(parts).filter(function (k) { return parts[k].n && !have[k.slice(8)]; }).length; };
    this.busy = function () { return !!(Object.keys(parts).length || queue.length || round || replies.length); };
    this.step = function (now) {
      if (o.listen || now < free) return null;
      for (var i = 0; i < replies.length; i++) if (now >= replies[i].at) return send(answer(replies.splice(i, 1)[0]), now);
      if (now < quiet) return null;
      var known = Object.keys(peers).filter(function (p) { return peers[p].key && !peers[p].deaf; });
      if (now >= helloAt) {
        var ask = !known.length || Object.keys(peers).length > known.length;
        helloAt = now + (known.length ? 120000 : Math.min(30000, patience() + said * 3000)) + Math.random() * slot() * 2; said++;
        helloed = now;
        return send(message(4, [2 | (ask ? 1 : 0)], id), now);
      }
      if (queue.length) {
        var q = queue.shift();
        return send(q, now);
      }
      if (round) {
        if (now < round.until) return null;
        round.to.tries++; round.to.rest = now + Math.min(60000, 5000 * round.to.tries); round = null;
      }
      for (i = 0; i < known.length; i++) {
        var p = peers[known[i]], l = now < p.rest ? [] : lacking(p).slice(0, Math.min(8, Math.floor((size - 14) / 6)));
        if (!l.length) continue;
        round = { to: p, ids: l, until: now + o.time(size) + patience() + slot() };
        return send(message.apply(null, [1, [1], unhex(known[i])].concat(l.map(unhex))), now);
      }
      return null;
    };
    function answer(r) {
      var out = [2, unhex(r.to)], room = size - 13;
      r.ids.forEach(function (i) {
        var p = parts[r.to + i], b;
        if (have[i]) b = [255];
        else if (!p || !p.n) b = [0];
        else {
          b = new Uint8Array(1 + Math.ceil(p.l.length / 8)); b[0] = b.length - 1;
          p.l.forEach(function (x, k) { if (x) b[1 + (k >> 3)] |= 1 << (k & 7); });
        }
        if ((room -= 6 + b.length) >= 0) out.push(unhex(i), b);
      });
      return message.apply(null, out);
    }
    // whole is for something of which every piece has come.
    function whole(p, from, d) {
      var blob = join.apply(null, parts[from + d].l), sender = p.key, data;
      delete parts[from + d];
      if (have[d]) return;
      try {
        if (p.runner && blob[0] === 2) {
          try { var n = sound(JSON.parse(text.decode(inflate(blob.subarray(1), new Uint8Array(0), 262144)))); } catch (e) {}
          if (n && noteVersion(n) === d) { have[d] = { id: d, data: blob }; me.got++; if (o.note) o.note(n); return; }
        }
        data = p.runner ? blob : join(from64(sender), blob);
        if (p.runner) { sender = to64(blob.subarray(0, 32)); blob = blob.slice(32); }
        var line = expand(blob, sender);
        if (versionOf(JSON.parse(line.data), line.key) !== d) throw new Error("damaged");
        line.blob = blob; line.sender = sender;
        have[d] = { id: d, data: data }; p.has[d] = 1; me.got++;
        o.took(line);
      } catch (e) {} // it comes again
    }
    function hold(now, n) { quiet = Math.max(quiet, now + n * o.time(size) + Math.random() * 3 * slot()); if (round) round.until = Math.max(round.until, quiet + patience()); }
    this.hear = function (b, now) {
      if (b.length < 9 || hex(hmac(key, b.subarray(0, b.length - 4)).subarray(0, 4)) !== hex(b.subarray(b.length - 4))) return false;
      var kind = b[0], from = hex(b.subarray(1, 5)), p = peers[from], i, d;
      b = b.subarray(5, b.length - 4);
      if (from === hex(self)) return false;
      if (kind === 4 && (b[0] & 6) === 2) return false; // another runner who talks to outposts
      if (!p) { p = peers[from] = { has: {}, refused: {}, tries: 0, rest: 0 }; if (kind !== 4) helloAt = Math.min(helloAt, now + slot()); }
      p.heard = me.last = now; if (p.tries) { p.tries = 0; p.rest = 0; }
      if (kind === 4 && b.length >= 33) {
        d = to64(b.subarray(1, 33));
        if (peerOf(d) === from) {
          p.key = d; p.deaf = !!(b[0] & 4); p.runner = !!(b[0] & 2); p.name = text.decode(b.subarray(33)) || (p.runner ? "" : code(d));
          Object.keys(parts).forEach(function (k) { if (k.indexOf(from) === 0 && parts[k].n && parts[k].n === parts[k].l.length) whole(p, from, k.slice(8)); });
        }
        helloAt = b[0] & 1 && now - helloed > 5 * slot() + patience() ? now + Math.random() * slot() : now + 120000;
        quiet = Math.max(quiet, now + slot()); // it probably has something to offer
      } else if (kind === 5 && b.length >= 6) { // someone tries out the link
        quiet = Math.max(quiet, now + o.time(size));
      } else if (kind === 1) {
        var n = b[0], turn = n + 1, ids = [];
        for (i = 0; i < n; i++) if (hex(b.subarray(1 + i * 4, 5 + i * 4)) === hex(self)) turn = i;
        for (i = 1 + n * 4; i + 6 <= b.length; i += 6) { d = hex(b.subarray(i, i + 6)); p.has[d] = 1; ids.push(d); }
        if (p.key && !p.deaf && (turn < n || ids.some(function (x) { return !have[x]; }))) {
          replies = replies.filter(function (r) { return r.to !== from; });
          replies.push({ to: from, ids: ids, at: now + turn * slot() + slot() / 8 });
        }
        hold(now, 1);
      } else if (kind === 2) {
        var mine = hex(b.subarray(0, 4)) === hex(self), r = mine && round && round.to === p ? round : null, missing = 0;
        for (i = 4; i + 7 <= b.length;) {
          d = hex(b.subarray(i, i + 6)); var c = b[i + 6]; i += 7;
          if (c === 255) { if (have[d] && !p.has[d]) { p.has[d] = 1; if (r) me.given++; } p.has[d] = 1; continue; }
          var bits = b.subarray(i, i + c); i += c;
          if (!r || r.ids.indexOf(d) < 0) continue;
          var data = have[d].data, step = size - 17, of = Math.max(1, Math.ceil(data.length / step));
          p.sent = p.sent || {}; p.sent[d] = (p.sent[d] || 0) + 1;
          if (p.sent[d] > 8) { p.refused[d] = 1; continue; }
          for (var k = 0; k < of; k++) if (!(bits[k >> 3] >> (k & 7) & 1)) { queue.push(message(3, unhex(d), [k, of], data.subarray(k * step, (k + 1) * step))); missing++; }
        }
        if (r) round = null; else hold(now, 1);
      } else if (kind === 3 && b.length > 8) {
        d = hex(b.subarray(0, 6)); hold(now, 1);
        if (!have[d]) {
          var x = parts[from + d];
          if (!x || x.l.length !== b[7]) { x = parts[from + d] = { l: [], n: 0 }; for (i = 0; i < b[7]; i++) x.l.push(null); }
          if (b[6] < b[7] && !x.l[b[6]]) { x.l[b[6]] = b.slice(8); x.n++; }
          if (x.n === b[7]) {
            if (p.key) whole(p, from, d); // or else once it says who it is
          }
        }
      }
      if (o.changed) o.changed();
      return true;
    };
  }

  window.Carry = {
    bytes: bytes, hex: hex, to64: to64, from64: from64, sha256: sha256, hmac: hmac, code: code, peerOf: peerOf, expand: expand, pack: pack, check: check, checkAll: checkAll,
    openParcel: openParcel, keep: keep, keepParcel: keepParcel, name: name, all: all, picture: picture, pictureNames: pictureNames, things: things, makeParcel: makeParcel, forget: forget, clear: clear, cargo: cargo, messages: messages, notes: notes, putNote: putNote, takeNotes: takeNotes, dropNotes: dropNotes, noteId: noteId, mark: mark, shareable: shareable, offer: offer, settle: settle, Exchange: Exchange, versionOf: versionOf
  };
})();
