// Sound link. The modem is in assets/modem.js, and the same file runs in the
// browser of a runner's phone. This part connects it to the outpost's speaker
// and microphone.

var Modem = new Function(outpost.asset("modem.js") + "\nreturn Modem;")();
// The two slow steps are done by the outpost, which is much faster.
Modem.tools.fft = outpost.sound.fft;
Modem.tools.find = outpost.sound.find;
var e = outpost.escape;

outpost.link.provide({
  name: "Sound, by speaker and microphone",
  about: "Runners hold their phone near this outpost, and the news goes over by sound. It needs no network at all. It also works between two outposts in the same room.",
  note: "People will hear it, as a soft rushing noise. Set the speaker to a normal talking volume, and keep it a hand's width or more away from the microphone.",
  minutes: 0,
  over: "sound",
  fields: [
    { id: "speed", label: "Speed", options: [["normal", "Normal: a phone within a step or two"], ["quick", "Quick: a phone right next to it"], ["careful", "Careful: across a room, or where it is noisy"]], value: "normal" },
    { id: "quiet", label: "Stay silent until someone calls", hint: "Good for a room that people use. Turn it off to let two outposts find each other", check: true, value: "1" }
  ],
  open: function (set) {
    var ear = new Modem.Receiver(), speed = set.speed, sent = 0;
    return {
      size: speed === "quick" ? 220 : speed === "normal" ? 180 : 120,
      time: function (n) { return Modem.seconds(Math.max(1, n), speed); },
      answer: 3, turn: 0.25, pause: 600, most: 1800, quiet: !!set.quiet,
      encode: function (b) { sent++; return Modem.encode(b, speed); },
      decode: function (samples) { return ear.hear(samples); },
      busy: function () { return ear.busy(); },
      facts: function () {
        var l = Math.round(20 * Math.log(ear.level + 1e-6) / Math.LN10);
        return [
          ["Microphone", l < -75 ? "Hears nothing. Check that it is connected and turned up" : l > -8 ? "Very loud. Turn the speaker or the microphone down" : "Works, " + l + " dB"],
          ["Messages by sound", ear.heard + " understood, " + ear.damaged + " damaged, " + sent + " sent"]
        ];
      }
    };
  }
});

outpost.page("/", { title: "Carry by sound", offline: true, carry: "By sound", about: "Your phone and the outpost talk by speaker and microphone. For recent news, without a file, Wi-Fi or a cable." }, function () {
  return '<link rel="stylesheet" href="' + e(outpost.url("/assets/sound.css")) + '"><p><a href="/carry">Carry updates</a></p><h1>Carry by sound</h1>' +
    "<p>Take news from one outpost to the next with nothing but sound. Your phone listens to the outpost and answers it, so you need neither its Wi-Fi nor a cable. This page also works at other outposts that have a sound link, once you have opened it here.</p>" +
    '<div id="sound"><p>This needs scripts. Without them, <a href="/carry">carry a parcel</a> instead.</p></div>' +
    '<script src="' + e(outpost.url("/assets/modem.js")) + '" defer></script><script src="' + e(outpost.static("carry.js")) + '" defer></script><script src="' + e(outpost.url("/assets/sound.js")) + '" defer></script>';
});
