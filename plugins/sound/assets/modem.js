/* A modem for sending short messages through the air, from a speaker to a
   microphone. The same file runs in the outpost and in the browser of a phone.

   A message starts with a chirp, which is easy to find in noise and echoes.
   Then come symbols of 29 ms with 128 tones each, from 1.1 to 7 kHz. A bit is
   sent as whether a tone keeps its phase from one symbol to the next or turns
   it around. So nobody has to know the phase, the loudness of each tone, or
   the exact pitch of the other device. A quarter of each symbol is a repeat of
   its end, which gives echoes time to fade. Bits are protected by a
   convolutional code, sent one or more times, and scattered over the tones
   and the time, so a tone that a small speaker cannot play does no harm.
   docs/SOUND.md describes it in full. */
var Modem = (function () {
  "use strict";
  var RATE = 48000, N = 1024, GUARD = 384, SYMBOL = N + GUARD, FIRST = 24, TONES = 128;
  var CHIRP = 2400, GAP = 480, HEAD = 3, MOST = 1023;
  var SPEEDS = [
    { id: "quick", copies: 1, long: 1 },
    { id: "normal", copies: 2, long: 1 },
    { id: "careful", copies: 5, long: 2 } // symbols twice as long, with twice as many tones
  ];

  // --- Small tools --------------------------------------------------------
  function random(seed) { // the same numbers everywhere
    var x = seed | 0 || 1;
    return function () { x ^= x << 13; x ^= x >>> 17; x ^= x << 5; return (x >>> 0) / 4294967296; };
  }
  var cos = new Float64Array(N / 2), sin = new Float64Array(N / 2);
  for (var i = 0; i < N / 2; i++) { cos[i] = Math.cos(2 * Math.PI * i / N); sin[i] = Math.sin(2 * Math.PI * i / N); }
  // fft works in place, on arrays whose length is a power of two.
  function fft(re, im) {
    var n = re.length, i, j, k, m, t;
    for (i = 1, j = 0; i < n; i++) {
      for (k = n >> 1; j & k; k >>= 1) j ^= k;
      j ^= k;
      if (i < j) { t = re[i]; re[i] = re[j]; re[j] = t; t = im[i]; im[i] = im[j]; im[j] = t; }
    }
    for (m = 1; m < n; m *= 2) {
      for (k = 0; k < m; k++) {
        var a = Math.PI * k / m, c = n === N ? cos[k * (N / 2 / m)] : Math.cos(a), s = n === N ? -sin[k * (N / 2 / m)] : -Math.sin(a);
        for (i = k; i < n; i += 2 * m) {
          var x = re[i + m] * c - im[i + m] * s, y = re[i + m] * s + im[i + m] * c;
          re[i + m] = re[i] - x; im[i + m] = im[i] - y; re[i] += x; im[i] += y;
        }
      }
    }
  }
  // find looks for a pattern in sound. It returns where the match is best, and
  // how good it is from 0 to 1.
  var finder = null;
  function find(x, pattern) {
    var size = 1, m = pattern.length, last = x.length - m, i;
    if (last < 0) return [0, 0];
    while (size < x.length + 1) size *= 2;
    if (!finder || finder.size !== size || finder.of !== pattern) {
      var pr = new Float64Array(size), pi = new Float64Array(size), e = 0;
      for (i = 0; i < m; i++) { pr[i] = pattern[i]; e += pattern[i] * pattern[i]; }
      fft(pr, pi);
      finder = { size: size, of: pattern, re: pr, im: pi, energy: e };
    }
    var re = new Float64Array(size), im = new Float64Array(size);
    for (i = 0; i < x.length; i++) re[i] = x[i];
    fft(re, im);
    for (i = 0; i < size; i++) { // the inverse transform, by swapping the parts
      var a = re[i] * finder.re[i] + im[i] * finder.im[i], b = im[i] * finder.re[i] - re[i] * finder.im[i];
      re[i] = b; im[i] = a;
    }
    fft(re, im);
    var energy = 0, best = 0, at = 0;
    for (i = 0; i < m; i++) energy += x[i] * x[i];
    for (i = 0; i <= last; i++) {
      var c = im[i] / size, q = c * c / ((energy + 1e-9 * m) * finder.energy);
      if (q > best) { best = q; at = i; }
      energy = Math.max(0, energy + x[i + m] * x[i + m] - x[i] * x[i]) || 0;
    }
    return [at, Math.sqrt(best)];
  }
  var tools = { fft: fft, find: find };

  var chirp = new Float32Array(CHIRP);
  for (i = 0; i < CHIRP; i++) {
    var t = i / RATE, T = CHIRP / RATE, edge = Math.min(1, i / 200, (CHIRP - 1 - i) / 200);
    chirp[i] = edge * Math.sin(2 * Math.PI * (1200 * t + (6800 - 1200) * t * t / (2 * T)));
  }
  // The phases of the first symbol are scattered, so the tones do not add up
  // to one loud crack.
  var phase = new Float64Array(TONES * 2), rnd = random(20261);
  for (i = 0; i < TONES * 2; i++) phase[i] = 2 * Math.PI * rnd();

  // --- Error correction ----------------------------------------------------
  // The usual convolutional code: constraint length 7, 133 and 171 octal.
  function parity(x) { x ^= x >> 4; x ^= x >> 2; x ^= x >> 1; return x & 1; }
  var OUT = new Uint8Array(128);
  for (i = 0; i < 128; i++) OUT[i] = parity(i & 0x5b) << 1 | parity(i & 0x79);
  function protect(bits) {
    var out = new Uint8Array((bits.length + 6) * 2), s = 0;
    for (var i = 0; i < bits.length + 6; i++) {
      s = (s << 1 | (i < bits.length ? bits[i] : 0)) & 127;
      out[2 * i] = OUT[s] >> 1; out[2 * i + 1] = OUT[s] & 1;
    }
    return out;
  }
  // correct finds the most likely bits. Above 0 means that a 0 was received.
  function correct(soft, n) {
    var steps = n + 6, cost = new Float64Array(64), next = new Float64Array(64), from = new Uint8Array(steps * 64), s, i;
    for (s = 1; s < 64; s++) cost[s] = -1e9;
    for (i = 0; i < steps; i++) {
      var a = soft[2 * i], b = soft[2 * i + 1], g = [a + b, a - b, b - a, -a - b], row = i * 64;
      for (s = 0; s < 64; s++) { // s is the new state: the last 6 bits
        var p = s >> 1, q = p | 32, x = cost[p] + g[OUT[p << 1 | s & 1]], y = cost[q] + g[OUT[q << 1 | s & 1]];
        if (x >= y) next[s] = x; else { next[s] = y; from[row + s] = 1; }
      }
      var w = cost; cost = next; next = w;
    }
    var out = new Uint8Array(n);
    for (s = 0, i = steps - 1; i >= 0; i--) {
      if (i < n) out[i] = s & 1;
      s = s >> 1 | (from[i * 64 + s] ? 32 : 0);
    }
    return out;
  }
  function crc(bits, width, poly) {
    var r = (1 << width) - 1, top = 1 << (width - 1), mask = (1 << width) - 1;
    for (var i = 0; i < bits.length; i++) { var f = (r & top ? 1 : 0) ^ bits[i]; r = (r << 1) & mask; if (f) r ^= poly; }
    return r;
  }
  function put(bits, at, v, n) { for (var i = 0; i < n; i++) bits[at + i] = v >> (n - 1 - i) & 1; }
  function get(bits, at, n) { var v = 0; for (var i = 0; i < n; i++) v = v << 1 | bits[at + i]; return v; }
  // spread says which bit goes into which place, for so many symbols.
  var spreads = {};
  function spread(places) {
    if (spreads[places]) return spreads[places];
    var n = places, l = new Uint16Array(n), r = random(n + 7), i, j, t;
    for (i = 0; i < n; i++) l[i] = i;
    for (i = n - 1; i > 0; i--) { j = Math.floor(r() * (i + 1)); t = l[i]; l[i] = l[j]; l[j] = t; }
    return spreads[places] = l;
  }
  function bodySymbols(bytes, s) { return Math.ceil((bytes * 8 + 16 + 6) * 2 * s.copies / (TONES * s.long)); }
  // The message starts with a symbol of its own to compare the next one with.
  function bodySamples(bytes, s) { return (1 + bodySymbols(bytes, s)) * SYMBOL * s.long; }

  // --- Sending --------------------------------------------------------------
  function encode(bytes, speed) {
    var mode = 0, i, k, s;
    for (i = 0; i < SPEEDS.length; i++) if (SPEEDS[i].id === speed) mode = i;
    if (bytes.length < 1 || bytes.length > MOST) throw new Error("a message has 1 to " + MOST + " bytes");
    var head = new Uint8Array(20), body = new Uint8Array(bytes.length * 8 + 16);
    put(head, 0, bytes.length, 10); put(head, 10, mode, 2); put(head, 12, crc(head.subarray(0, 12), 8, 0x07), 8);
    for (i = 0; i < bytes.length; i++) put(body, i * 8, bytes[i], 8);
    put(body, bytes.length * 8, crc(body.subarray(0, bytes.length * 8), 16, 0x1021), 16);
    var out = new Float32Array(CHIRP + GAP + (1 + HEAD) * SYMBOL + bodySamples(bytes.length, SPEEDS[mode]) + GAP), at = CHIRP + GAP;
    for (i = 0; i < CHIRP; i++) out[i] = 0.7 * chirp[i];
    function send(bits, symbols, long) {
      var n = N * long, tones = TONES * long, ph = new Float64Array(phase), re = new Float64Array(n), im = new Float64Array(n);
      function symbol() {
        re.fill(0); im.fill(0);
        for (k = 0; k < tones; k++) { re[FIRST * long + k] = Math.cos(ph[k]); im[FIRST * long + k] = Math.sin(ph[k]); }
        tools.fft(im, re); // swapped, for the inverse
        for (k = 0; k < SYMBOL * long; k++) {
          var v = re[(k + (N - GUARD) * long) % n] * 0.05 / Math.sqrt(long);
          out[at + k] = v > 0.9 ? 0.9 : v < -0.9 ? -0.9 : v;
        }
        at += SYMBOL * long;
      }
      symbol();
      var where = spread(symbols * tones), grid = new Uint8Array(symbols * tones);
      for (i = 0; i < grid.length; i++) grid[where[i]] = bits[i % bits.length];
      for (s = 0; s < symbols; s++) {
        for (k = 0; k < tones; k++) if (grid[s * tones + k]) ph[k] += Math.PI;
        symbol();
      }
    }
    send(protect(head), HEAD, 1);
    send(protect(body), bodySymbols(bytes.length, SPEEDS[mode]), SPEEDS[mode].long);
    return out;
  }
  function seconds(bytes, speed) {
    var x = SPEEDS[0];
    SPEEDS.forEach(function (s) { if (s.id === speed) x = s; });
    return (CHIRP + 2 * GAP + (1 + HEAD) * SYMBOL + bodySamples(bytes, x)) / RATE;
  }

  // --- Listening ------------------------------------------------------------
  // A receiver is fed sound at 48000 samples a second, in pieces of any size,
  // and returns the messages it finds.
  function Receiver() {
    this.buf = new Float32Array(RATE * 2); this.len = 0; // what may still matter
    this.busyWith = null; this.level = 0; this.heard = 0; this.damaged = 0; this.heads = 0; this.quality = 0;
  }
  var BLOCK = 8191 - CHIRP; // so that finding the chirp takes a round 8192
  Receiver.prototype.hear = function (x) {
    var out = [], i, e = 0, m;
    if (this.len + x.length > this.buf.length) {
      var bigger = new Float32Array((this.len + x.length) * 2);
      bigger.set(this.buf.subarray(0, this.len)); this.buf = bigger;
    }
    this.buf.set(x, this.len); this.len += x.length;
    for (i = 0; i < x.length; i += 8) e += x[i] * x[i];
    this.level = 0.8 * this.level + 0.2 * Math.sqrt(8 * e / Math.max(1, x.length));
    for (;;) {
      if (!this.busyWith) {
        if (this.len < BLOCK + CHIRP) break;
        var f = tools.find(this.buf.subarray(0, BLOCK + CHIRP), chirp);
        if (f[1] < 0.22) { this.drop(BLOCK); continue; }
        // The best match may be the next one, cut off at the end of the block.
        this.busyWith = { at: f[0], score: f[1], need: f[0] + CHIRP + GAP + (1 + HEAD) * SYMBOL + 64 };
      }
      var b = this.busyWith;
      if (this.len < b.need) break;
      if (!b.head) {
        b.next = b.at + CHIRP + GAP;
        var h = correct(this.soft(b, HEAD, 52, 1), 20);
        b.bytes = get(h, 0, 10); b.speed = SPEEDS[get(h, 10, 2)];
        if (crc(h.subarray(0, 12), 8, 0x07) !== get(h, 12, 8) || !b.bytes || !b.speed) {
          this.heads++; this.busyWith = null; this.drop(b.at + CHIRP / 2);
          continue;
        }
        b.head = true;
        b.need = b.next + bodySamples(b.bytes, b.speed) + 64;
        continue;
      }
      var n = b.bytes * 8 + 16, bits = correct(this.soft(b, bodySymbols(b.bytes, b.speed), (n + 6) * 2, b.speed.long), n);
      this.busyWith = null;
      if (crc(bits.subarray(0, n - 16), 16, 0x1021) === get(bits, n - 16, 16)) {
        m = new Uint8Array(b.bytes);
        for (i = 0; i < b.bytes; i++) m[i] = get(bits, i * 8, 8);
        out.push(m); this.heard++; this.speed = b.speed.id; this.drop(b.next);
      } else { this.damaged++; this.drop(b.at + CHIRP); }
      this.quality = b.score;
    }
    return out;
  };
  Receiver.prototype.drop = function (n) {
    n = Math.min(this.len, Math.floor(n));
    this.buf.copyWithin(0, n, this.len); this.len -= n;
  };
  // busy reports whether a message is arriving, so it is no time to talk.
  Receiver.prototype.busy = function () { return !!(this.busyWith && this.busyWith.head); };
  // symbol compares the tones of the next symbol with those of the one before.
  Receiver.prototype.symbol = function (b, long) {
    var n = N * long, tones = TONES * long, first = FIRST * long, re = new Float64Array(n), im = new Float64Array(n), from = Math.max(0, b.next + GUARD * long - 96), k, d = null;
    for (k = 0; k < n; k++) re[k] = this.buf[from + k];
    tools.fft(re, im);
    var now = [re.slice(first, first + tones), im.slice(first, first + tones)];
    if (b.last) {
      d = new Float64Array(2 * tones);
      for (k = 0; k < tones; k++) {
        d[2 * k] = now[0][k] * b.last[0][k] + now[1][k] * b.last[1][k];
        d[2 * k + 1] = now[1][k] * b.last[0][k] - now[0][k] * b.last[1][k];
      }
    }
    b.last = now; b.next += SYMBOL * long;
    return d;
  };
  Receiver.prototype.soft = function (b, symbols, bits, long) {
    var tones = TONES * long, all = new Float64Array(symbols * tones), noise = new Float64Array(tones), s, k, i;
    b.last = null; this.symbol(b, long); // only for its phases
    for (s = 0; s < symbols; s++) {
      var d = this.symbol(b, long), x = 0, y = 0, size = 0;
      // A moving phone turns all tones a little further, the high ones more.
      // Squaring removes the bits, and leaves twice that turn.
      for (k = 0; k < tones; k++) {
        var r = d[2 * k], j = d[2 * k + 1], w = Math.sqrt(r * r + j * j) + 1e-12;
        x += (r * r - j * j) / w; y += 2 * r * j / w; size += w;
      }
      var turn = Math.abs(Math.atan2(y, x)) < 2.2 ? Math.atan2(y, x) / 2 : 0;
      for (k = 0; k < tones; k++) {
        var a = turn * (FIRST * long + k) / (FIRST * long + tones * 0.5), v = (d[2 * k] * Math.cos(a) + d[2 * k + 1] * Math.sin(a)) * tones / (size + 1e-12);
        all[s * tones + k] = v;
        noise[k] += Math.abs(d[2 * k + 1] * Math.cos(a) - d[2 * k] * Math.sin(a)) * tones / (size + 1e-12);
      }
    }
    var out = new Float64Array(bits), where = spread(symbols * tones);
    for (i = 0; i < all.length; i++) {
      k = where[i] % tones;
      out[i % bits] += all[where[i]] / (noise[k] / symbols + 0.1);
    }
    return out;
  };

  return { RATE: RATE, SPEEDS: SPEEDS, MOST: MOST, encode: encode, seconds: seconds, Receiver: Receiver, tools: tools, chirp: chirp };
})();
