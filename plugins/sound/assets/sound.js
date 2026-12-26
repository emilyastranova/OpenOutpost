/* The runner's side of a sound link: this device's microphone and speaker, and
   the exchange from carry.js. */
(function () {
  "use strict";
  var box = document.getElementById("sound"), run = null, last = "";
  if (!box) return;
  function el(tag, text, cls) { var x = document.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  box.textContent = "";
  if (!window.isSecureContext || !navigator.mediaDevices || !window.indexedDB) {
    var p = el("p", window.isSecureContext ? "This browser cannot use the microphone. " : "Browsers only allow the microphone on a secure address. "), a = el("a", "How to open the secure address"); a.href = "/offline#secure";
    p.className = "notice"; if (!window.isSecureContext) p.appendChild(a); box.appendChild(p); return;
  }
  var go = el("button", "Start listening", "s-go"), say = el("p"), meter = el("meter", "", "s-level"), tally = el("p"), more = el("p");
  var hint = el("p", "Turn the volume up, and hold this device within a step or two of the outpost's microphone and speaker. Your browser asks for the microphone. Nothing is recorded or kept.", "hint");
  var ways = el("fieldset"), mode = "talk", save = el("button", "Save as a sound file", "quiet"), MODES = [["talk", "Talk with an outpost", "Both sides send and check that everything arrived."], ["listen", "Only listen", "For a loudspeaker or another phone that only plays. Nothing is sent."], ["play", "Only play", "Plays what you carry over and over, for any number of phones and outposts that listen."]];
  ways.appendChild(el("legend", "What do you want to do?"));
  MODES.forEach(function (m) {
    var l = el("label", "", "radio wide"), i = el("input"), s = el("span", m[1]); i.type = "radio"; i.name = "way"; i.value = m[0]; i.checked = m[0] === mode;
    s.appendChild(el("span", m[2], "hint")); l.appendChild(i); l.appendChild(doc(" ")); l.appendChild(s); ways.appendChild(l);
    i.onchange = function () { stop(""); mode = m[0]; face(); };
  });
  function doc(t) { return document.createTextNode(t); }
  save.type = "button";
  function face() {
    go.textContent = mode === "play" ? "Start playing" : "Start listening"; save.hidden = mode !== "play"; auto.textContent = mode === "play" ? "Normal" : "The same as the outpost";
    hint.textContent = mode === "talk" ? "Turn the volume up, and hold this device within a step or two of the outpost's microphone and speaker. Your browser asks for the microphone. Nothing is recorded or kept."
      : mode === "listen" ? "Hold this device near the speaker, and wait until it has played everything once or twice. Your browser asks for the microphone. Nothing is recorded or kept."
      : "Turn the volume up. Others choose Only listen on this page, on their own device. The sound file can be played by anything, such as an old phone or a music player with a loudspeaker, set to repeat.";
    ready();
  }
  go.type = "button"; say.setAttribute("role", "status"); meter.min = 0; meter.max = 1; meter.hidden = true; meter.setAttribute("aria-label", "How loud it is");
  var read = el("a", "Read what you carry", "button"); read.href = "/carry/read"; more.appendChild(read);
  var set = el("details"), form = el("div", "", "form"), l1 = el("label", "Speed"), speed = el("select"), l2 = el("label", "Shared words"), words = el("input");
  [["", "The same as the outpost"], ["quick", "Quick"], ["normal", "Normal"], ["careful", "Careful, for a noisy place or a longer way"]].forEach(function (o) { var x = el("option", o[1]); x.value = o[0]; speed.appendChild(x); });
  words.maxLength = 200; words.autocomplete = "off"; words.setAttribute("autocapitalize", "none");
  var auto = speed.options[0];
  l1.appendChild(speed); l2.appendChild(el("span", " only if the operator gave you some", "hint")); l2.appendChild(words); form.appendChild(l1); form.appendChild(l2);
  set.appendChild(el("summary", "Settings")); set.appendChild(form);
  ways.className = "form"; [ways, go, save, say, meter, tally, hint, more, set].forEach(function (x) { box.appendChild(x); });
  function tell(t) { if (t !== last) { last = t; say.textContent = t; } }
  function things(n) { return n === 1 ? "1 thing" : n + " things"; }

  // Port is the microphone and the speaker, at the modem's rate whatever the
  // device's own is.
  function Port(heard) {
    var AC = window.AudioContext || window.webkitAudioContext, c, stream, node, me = this;
    try { c = new AC({ sampleRate: Modem.RATE }); } catch (x) { c = new AC(); }
    var from = c.resume(); // has to happen while the tap counts
    this.until = 0;
    function change(x, a, b) {
      if (a === b) return x;
      var out = new Float32Array(Math.floor(x.length * b / a)), i, t, k;
      for (i = 0; i < out.length; i++) { t = i * a / b; k = Math.floor(t); out[i] = x[k] + ((k + 1 < x.length ? x[k + 1] : x[k]) - x[k]) * (t - k); }
      return out;
    }
    this.open = function (quiet) {
      if (quiet) return from; // only to play
      return navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false, channelCount: 1 } }).then(function (s) {
        stream = s;
        return from;
      }).then(function () {
        var src;
        try { src = c.createMediaStreamSource(stream); } catch (x) { // Firefox wants the microphone's own rate
          c.close(); c = new AC(); c.resume(); src = c.createMediaStreamSource(stream);
        }
        node = c.createScriptProcessor(4096, 1, 1);
        node.onaudioprocess = function (ev) {
          if (performance.now() < me.until) return; // it would only hear itself
          heard(change(ev.inputBuffer.getChannelData(0), c.sampleRate, Modem.RATE));
        };
        src.connect(node); node.connect(c.destination);
      });
    };
    this.play = function (x) {
      x = change(x, Modem.RATE, c.sampleRate);
      var b = c.createBuffer(1, x.length, c.sampleRate), s = c.createBufferSource();
      b.getChannelData(0).set(x); s.buffer = b; s.connect(c.destination); s.start();
      me.until = performance.now() + x.length / c.sampleRate * 1000 + 120;
    };
    this.close = function () { if (stream) stream.getTracks().forEach(function (t) { t.stop(); }); if (node) node.onaudioprocess = null; c.close(); };
  }

  // What came is saved in the app like other pages, once it has gone quiet.
  var soon = 0;
  function shelve() { clearTimeout(soon); soon = setTimeout(function () { if (window.outpost && window.outpost.shelve) window.outpost.shelve(true).catch(function () {}); }, 1500); }

  function stop(t) {
    if (!run) return;
    clearInterval(run.timer); run.port.close();
    if (run.lock) run.lock.release().catch(function () {});
    run = null; go.textContent = mode === "play" ? "Start playing" : "Start listening"; meter.hidden = true; tell(t === undefined ? "Stopped." : t);
  }
  function count() {
    var x = run.talk;
    var half = mode === "listen" ? x.partial() : 0;
    tally.textContent = "Received " + things(x.got) + (mode === "talk" ? ", handed over " + things(x.given) : half ? ". " + things(half) + " came in part, so wait for the next time round" : "") + ".";
  }
  // --- Only playing -------------------------------------------------------------
  var MOST = 600; // seconds of sound, so that listeners need not wait for ever
  function program(list, pace) {
    var out = [], sum = 0, n = 0, m;
    for (var i = 0; i < list.length; i++) {
      m = Carry.messages(list.slice(0, i + 1), { words: words.value, size: 180 });
      var t = m.reduce(function (a, b) { return a + Modem.seconds(b.length, pace) + 0.25; }, 0);
      if (t > MOST && n) break;
      out = m; sum = t; n = i + 1;
    }
    return { messages: out, seconds: sum, count: n };
  }
  function long(s) { return s < 90 ? Math.round(s) + " seconds" : Math.round(s / 60) + " minutes"; }
  function play() {
    var me = run = { timer: 0 }, pace = speed.value || "normal";
    me.port = new Port(function () {});
    go.textContent = "Stop"; tell("Getting ready.");
    Promise.all([Carry.cargo(), me.port.open(true)]).then(function (r) {
      if (run !== me) return;
      var p = program(r[0], pace), at = 0, round = 1;
      if (!p.count) { stop("You carry nothing yet that can go by sound."); return; }
      tally.textContent = "Playing " + things(p.count) + (p.count < r[0].length ? " of " + r[0].length + ", the most important first" : "") + ". Once through takes about " + long(p.seconds) + ".";
      if (navigator.wakeLock) navigator.wakeLock.request("screen").then(function (l) { if (run === me) me.lock = l; else l.release(); }).catch(function () {});
      me.timer = setInterval(function () {
        if (performance.now() < me.port.until) return;
        if (at === p.messages.length) { at = 0; round++; }
        tell("Playing, time " + round + " through. " + Math.round(100 * at / p.messages.length) + "%");
        me.port.play(Modem.encode(p.messages[at++], pace));
      }, 60);
    }).catch(function (x) { if (run === me) stop("It could not be played. " + (x && x.message || "")); });
  }
  save.onclick = function () {
    var pace = speed.value || "normal";
    stop(""); save.disabled = true; tell("Making the sound file.");
    Carry.cargo().then(function (l) {
      var p = program(l, pace), parts = [], n = 0, i = 0;
      if (!p.count) throw new Error("you carry nothing yet that can go by sound");
      var gap = new Int16Array(Math.round(Modem.RATE * 0.25));
      function next() { // in steps, so that the page does not freeze
        for (var k = 0; k < 4 && i < p.messages.length; k++, i++) {
          var x = Modem.encode(p.messages[i], pace), y = new Int16Array(x.length);
          for (var j = 0; j < x.length; j++) y[j] = Math.max(-1, Math.min(1, x[j])) * 32767;
          parts.push(y, gap); n += y.length + gap.length;
        }
        tell("Making the sound file. " + Math.round(100 * i / p.messages.length) + "%");
        if (i < p.messages.length) return new Promise(function (ok) { setTimeout(ok, 0); }).then(next);
      }
      return Promise.resolve(next()).then(function () {
        var h = new DataView(new ArrayBuffer(44)), put = function (at, s) { for (var k = 0; k < s.length; k++) h.setUint8(at + k, s.charCodeAt(k)); }, a = el("a"), u;
        put(0, "RIFF"); h.setUint32(4, 36 + n * 2, true); put(8, "WAVEfmt "); h.setUint32(16, 16, true); h.setUint16(20, 1, true); h.setUint16(22, 1, true); h.setUint32(24, Modem.RATE, true); h.setUint32(28, Modem.RATE * 2, true); h.setUint16(32, 2, true); h.setUint16(34, 16, true); put(36, "data"); h.setUint32(40, n * 2, true);
        u = URL.createObjectURL(new Blob([h].concat(parts), { type: "audio/wav" })); a.href = u; a.download = "outpost-news.wav"; document.body.appendChild(a); a.click(); document.body.removeChild(a);
        setTimeout(function () { URL.revokeObjectURL(u); }, 60000);
        tell("Saved " + things(p.count) + " as a sound file of " + long(n / Modem.RATE) + ", " + Math.round(n * 2 / 1e6) + " MB. It is in your downloads. Play it on repeat, as loud as someone talking.");
      });
    }).catch(function (e) { tell("The file could not be made: " + (e && e.message || "unknown problem") + "."); }).then(function () { save.disabled = false; });
  };
  function start() {
    var ear = new Modem.Receiver(), me = run = { timer: 0 }, names = {};
    function pace() { return speed.value || ear.speed || "normal"; }
    me.port = new Port(function (x) {
      if (run !== me || !me.talk) return;
      ear.hear(x).forEach(function (m) { me.talk.hear(m, performance.now()); });
      meter.value = Math.min(1, Math.max(0, 1 + Math.log(ear.level + 1e-5) / 11));
    });
    go.textContent = "Stop"; tell("Waiting for the microphone.");
    Promise.all([me.port.open(), Carry.cargo()]).then(function (r) {
      if (run !== me) { me.port.close(); return; }
      me.talk = new Carry.Exchange({
        words: words.value, size: 180, cargo: r[1],
        time: function (n) { return 1000 * Modem.seconds(Math.max(1, n), pace()) + 150; },
        listen: mode === "listen",
        note: function (n) { Carry.takeNotes([n], "sound").then(shelve).catch(function () { tell("There is no room left on this device."); }); },
        took: function (line) { Carry.checkAll([line]).then(Carry.keep).then(shelve).catch(function () { tell("There is no room left on this device."); }); },
        changed: function () {
          Object.keys(me.talk.peers).forEach(function (p) { p = me.talk.peers[p]; if (p.key && !names[p.key] && !(p.runner && !p.name)) { names[p.key] = p.name; Carry.name(p.key, p.name, "sound").catch(function () {}); } });
          count();
        }
      });
      if (navigator.wakeLock) navigator.wakeLock.request("screen").then(function (l) { if (run === me) me.lock = l; else l.release(); }).catch(function () {});
      meter.hidden = false; count();
      var since = performance.now();
      me.timer = setInterval(function () {
        var now = performance.now(), t = me.talk, who = Object.keys(names).map(function (k) { return names[k]; }).join(" and ");
        if (now < me.port.until) { tell(who ? "Talking to " + who + "." : "Calling."); return; }
        if (ear.busy()) { tell("Receiving."); return; }
        if (mode === "listen") {
          if (!t.last) tell(now - since > 45000 ? "Nothing heard yet. Move closer to the speaker, and check that it is playing." : "Listening.");
          else if (t.got && !t.partial() && now - t.last > 60000) tell("It has gone quiet, and nothing is missing. You can stop now.");
          else tell("Listening" + (who ? " to " + who : "") + ".");
          count(); return;
        }
        var deaf = Object.keys(t.peers).some(function (k) { return t.peers[k].deaf; });
        if (deaf && !Object.keys(t.peers).some(function (k) { return t.peers[k].key && !t.peers[k].deaf; })) { tell((who || "It") + " only sends, so just listen. Wait until everything has come round."); return; }
        var m = t.step(now);
        if (m) { me.port.play(Modem.encode(m, pace())); return; }
        if (!t.last) { if (now - since > 45000) tell("No outpost answers. Move closer, turn the volume up, and ask whether its sound link is on."); else tell("Listening for an outpost."); }
        else if (!t.busy() && !t.left() && now - t.last > 40000) tell("Done. You have everything from " + (who || "here") + " that can go by sound. You can stop now.");
        else tell("Connected to " + (who || "an outpost") + ".");
      }, 60);
    }).catch(function (x) {
      if (run === me) stop(x && x.name === "NotAllowedError" ? "The microphone was not allowed. Allow it for this site in your browser's settings, then try again." : "The microphone could not be used. " + (x && x.message || ""));
    });
  }
  function ready() {
    if (mode === "listen") { tally.textContent = ""; return; }
    Carry.cargo().then(function (l) { if (!run && mode !== "listen") tally.textContent = l.length ? "You carry " + things(l.length) + (mode === "play" ? " to play." : " to hand over by sound.") : "You carry nothing yet that can go by sound."; }).catch(function () {});
  }
  face();
  go.onclick = function () { if (run) stop(); else if (mode === "play") play(); else start(); };
  window.addEventListener("pagehide", function () { stop(); });
})();
