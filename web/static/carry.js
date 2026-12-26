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
    if (!window.CompressionStream) return Promise.reject(new Error("this browser cannot pack"));
    var z;
    try { z = new CompressionStream("deflate-raw"); } catch (e) { return Promise.reject(e); }
    var w = z.writable.getWriter();
    w.write(join([0], bytes(line.data))); w.close();
    return new Response(z.readable).arrayBuffer().then(function (b) { return join([1], from64(line.sig), new Uint8Array(b)); });
  }
  // check says whether a signature is right, or null if this browser cannot tell.
  function verify(key, sig, purpose, data) {
    if (!window.crypto || !crypto.subtle) return Promise.resolve(null);
    return crypto.subtle.importKey("raw", from64(key), { name: "Ed25519" }, false, ["verify"]).then(function (k) {
      return crypto.subtle.verify({ name: "Ed25519" }, k, typeof sig === "string" ? from64(sig) : sig, join(bytes("openoutpost " + purpose + " v1\n"), data));
    }).then(function (ok) { return ok; }, function () { return null; });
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
      return verify(s.key, s.sig, "parcel", bytes(s.data)).then(function (ok) { if (ok === false) throw new Error("it was changed on the way"); p.checked = ok; return read("items.jsonl"); })
        .then(function (t) { p.lines = t.split("\n").filter(Boolean).map(function (l) { return JSON.parse(l); }); return p; });
    });
  }

  // --- What is on this device -------------------------------------------------
  var opened = null;
  function db() {
    return opened || (opened = new Promise(function (ok, bad) {
      var r = indexedDB.open("carry", 1);
      r.onupgradeneeded = function () { r.result.createObjectStore("items", { keyPath: "id" }); r.result.createObjectStore("pictures"); r.result.createObjectStore("outposts", { keyPath: "key" }); };
      r.onsuccess = function () { ok(r.result); }; r.onerror = function () { opened = null; bad(r.error); };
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
          s.put({ id: id, stamp: i.stamp, type: i.type, key: l.key, sig: l.sig, data: l.data, path: l.path, ok: l.ok, got: Date.now(), blob: l.blob, sender: l.sender });
        };
      });
    }).then(function () { return fresh; });
  }
  function name(key, called, how) { return work(["outposts"], "readwrite", function (s) { s.put({ key: key, name: called, how: how, at: Date.now() }); }); }
  function all(store) { return work([store], "readonly", function (s) { return s.getAll(); }); }
  function picture(id) { return work(["pictures"], "readonly", function (s) { return s.get(id); }); }
  // checkAll drops lines whose signature is wrong.
  function checkAll(lines) {
    return Promise.all(lines.map(function (l) { return check(l).then(function (ok) { l.ok = ok; return l; }); })).then(function (l) { return l.filter(function (x) { return x.ok !== false; }); });
  }
  function keepParcel(p) {
    var pics = Object.keys(p.files).filter(function (f) { return /^(pictures|faces)\/[\w-]+\.jpg$/.test(f); });
    return checkAll(p.lines).then(function (l) { p.bad = p.lines.length - l.length; return keep(l); }).then(function (n) {
      return Promise.all(pics.map(function (f) { return new Response(p.files[f]).arrayBuffer().then(function (b) { return [f, b]; }); })).then(function (l) {
        return work(["pictures"], "readwrite", function (s) { l.forEach(function (x) { s.put(x[1], x[0]); }); });
      }).then(function () { return name(p.key, p.manifest.outpost, "parcel"); }).then(function () { return n; });
    });
  }
  function clear() { return work(["items", "pictures", "outposts"], "readwrite", function (a, b, c) { a.clear(); b.clear(); c.clear(); }); }

  // cargo lists what may go over a link: recent news, the most important first,
  // each with its short name and packed for the way.
  function cargo() {
    var since = Date.now() / 1000 - 14 * 86400, order = { bulletin: 0, post: 1, reply: 2 };
    return all("items").then(function (l) {
      l = l.map(function (x) { x.item = JSON.parse(x.data); return x; }).filter(function (x) {
        var r = x.item.record;
        return x.item.type === "withdraw" ? x.blob : x.item.type === "contribution" && r.kind in order && r.time > since && !r.signed && !(r.expires && r.expires * 1000 < Date.now());
      });
      l.sort(function (a, b) { var x = a.item.record, y = b.item.record; return (x ? order[x.kind] : 1) - (y ? order[y.kind] : 1) || (x ? x.time : a.stamp) - (y ? y.time : b.stamp); });
      return Promise.all(l.map(function (x) {
        return (x.blob ? Promise.resolve(x.blob) : pack(x)).then(function (b) { return { id: versionOf(x.item, x.key), data: join(from64(x.blob ? x.sender : x.key), b) }; }, function () { return null; });
      }));
    }).then(function (l) { return l.filter(function (x) { return x && x.data.length <= 2500; }); });
  }

  // --- The exchange -------------------------------------------------------------
  // o has: words, size, time(bytes) in ms, cargo, took(line), changed().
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
    this.left = function () { var n = 0; Object.keys(peers).forEach(function (p) { if (peers[p].key) n += lacking(peers[p]).length; }); return n; };
    this.busy = function () { return !!(Object.keys(parts).length || queue.length || round || replies.length); };
    this.step = function (now) {
      if (now < free) return null;
      for (var i = 0; i < replies.length; i++) if (now >= replies[i].at) return send(answer(replies.splice(i, 1)[0]), now);
      if (now < quiet) return null;
      var known = Object.keys(peers).filter(function (p) { return peers[p].key; });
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
    function hold(now, n) { quiet = Math.max(quiet, now + n * o.time(size) + Math.random() * 3 * slot()); if (round) round.until = Math.max(round.until, quiet + patience()); }
    this.hear = function (b, now) {
      if (b.length < 9 || hex(hmac(key, b.subarray(0, b.length - 4)).subarray(0, 4)) !== hex(b.subarray(b.length - 4))) return false;
      var kind = b[0], from = hex(b.subarray(1, 5)), p = peers[from], i, d;
      b = b.subarray(5, b.length - 4);
      if (from === hex(self)) return false;
      if (!p) { if (kind === 4 && b[0] & 2) return false; p = peers[from] = { has: {}, refused: {}, tries: 0, rest: 0 }; if (kind !== 4) helloAt = Math.min(helloAt, now + slot()); }
      p.heard = me.last = now; if (p.tries) { p.tries = 0; p.rest = 0; }
      if (kind === 4 && b.length >= 33 && !(b[0] & 2)) {
        d = to64(b.subarray(1, 33));
        if (peerOf(d) === from) { p.key = d; p.name = text.decode(b.subarray(33)) || code(d); }
        helloAt = b[0] & 1 && now - helloed > 5 * slot() + patience() ? now + Math.random() * slot() : now + 120000;
        quiet = Math.max(quiet, now + slot()); // it probably has something to offer
      } else if (kind === 5 && b.length >= 6) { // someone tries out the link
        quiet = Math.max(quiet, now + o.time(size));
      } else if (kind === 1) {
        var n = b[0], turn = n + 1, ids = [];
        for (i = 0; i < n; i++) if (hex(b.subarray(1 + i * 4, 5 + i * 4)) === hex(self)) turn = i;
        for (i = 1 + n * 4; i + 6 <= b.length; i += 6) { d = hex(b.subarray(i, i + 6)); p.has[d] = 1; ids.push(d); }
        if (p.key && (turn < n || ids.some(function (x) { return !have[x]; }))) {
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
            delete parts[from + d];
            if (p.key) try {
              var blob = join.apply(null, x.l), line = expand(blob, p.key);
              if (versionOf(JSON.parse(line.data), line.key) !== d) throw new Error("damaged");
              line.blob = blob; line.sender = p.key;
              have[d] = { id: d, data: join(from64(p.key), blob) }; p.has[d] = 1; me.got++;
              o.took(line);
            } catch (e) {} // asked for again
          }
        }
      }
      if (o.changed) o.changed();
      return true;
    };
  }

  window.Carry = {
    bytes: bytes, hex: hex, to64: to64, from64: from64, sha256: sha256, hmac: hmac, code: code, peerOf: peerOf, expand: expand, pack: pack, check: check, checkAll: checkAll,
    openParcel: openParcel, keep: keep, keepParcel: keepParcel, name: name, all: all, picture: picture, clear: clear, cargo: cargo, Exchange: Exchange, versionOf: versionOf
  };
})();
