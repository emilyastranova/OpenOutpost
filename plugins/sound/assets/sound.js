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
  go.type = "button"; say.setAttribute("role", "status"); meter.min = 0; meter.max = 1; meter.hidden = true; meter.setAttribute("aria-label", "How loud it is");
  var read = el("a", "Read what you carry", "button"); read.href = "/carry/read"; more.appendChild(read);
  var set = el("details"), form = el("div", "", "form"), l1 = el("label", "Speed"), speed = el("select"), l2 = el("label", "Shared words"), words = el("input");
  [["", "The same as the outpost"], ["quick", "Quick"], ["normal", "Normal"], ["careful", "Careful, for a noisy place or a longer way"]].forEach(function (o) { var x = el("option", o[1]); x.value = o[0]; speed.appendChild(x); });
  words.maxLength = 200; words.autocomplete = "off"; words.setAttribute("autocapitalize", "none");
  l1.appendChild(speed); l2.appendChild(el("span", " only if the operator gave you some", "hint")); l2.appendChild(words); form.appendChild(l1); form.appendChild(l2);
  set.appendChild(el("summary", "Settings")); set.appendChild(form);
  [go, say, meter, tally, hint, more, set].forEach(function (x) { box.appendChild(x); });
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
    this.open = function () {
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
    run = null; go.textContent = "Start listening"; meter.hidden = true; tell(t || "Stopped.");
  }
  function count() {
    var x = run.talk;
    tally.textContent = "Received " + things(x.got) + ", handed over " + things(x.given) + ".";
  }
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
        took: function (line) { Carry.checkAll([line]).then(Carry.keep).then(shelve).catch(function () { tell("There is no room left on this device."); }); },
        changed: function () {
          Object.keys(me.talk.peers).forEach(function (p) { p = me.talk.peers[p]; if (p.key && !names[p.key]) { names[p.key] = p.name; Carry.name(p.key, p.name, "sound").catch(function () {}); } });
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
  Carry.cargo().then(function (l) { if (!run) tally.textContent = l.length ? "You carry " + things(l.length) + " to hand over by sound." : "You carry nothing yet that can go by sound."; }).catch(function () {});
  go.onclick = function () { if (run) stop(); else start(); };
  window.addEventListener("pagehide", function () { stop(); });
})();
