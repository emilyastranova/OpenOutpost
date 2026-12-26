/* Turns what someone carries into one web page that opens on any device, for
   people who do not have the app. It has no scripts and loads nothing. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var DAY = 86400000;
  var LOOK = "body{margin:0 auto;padding:1.2rem 1.1rem 3rem;max-width:42rem;font:1.06rem/1.55 Georgia,'Noto Serif',serif;color:#14231e;background:#fbfcfa;overflow-wrap:anywhere}h1,h2,h3,h4,.meta,.kind,nav,footer{font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;line-height:1.25}h1{font-size:1.75rem;margin:.4rem 0}h2{font-size:1.4rem;margin:2.4rem 0 .6rem;padding-bottom:.3rem;border-bottom:3px solid #17342b}h3{font-size:1.12rem;margin:0 0 .2rem}h4{font-size:1rem;margin:1rem 0 .3rem}article{padding:1rem 0;border-bottom:1px solid #c6d0c8}.bulletin{padding:.8rem 1rem;margin:.8rem 0;border:1px solid #c6d0c8;border-left:.5rem solid #f3bd2e}.urgent{border-left-color:#a3262b}.reply{margin:.8rem 0 0 .6rem;padding-left:.9rem;border-left:3px solid #c6d0c8}.meta,footer{color:#4b5b54;font-size:.9rem;margin:.1rem 0 .5rem}.kind{font-size:.8rem;font-weight:700;margin:0 0 .15rem}p{margin:.5rem 0}ul,ol{padding-left:1.4rem}img{display:block;max-width:100%;height:auto;margin:.6rem 0 .2rem}.face{display:inline-block;width:1.7rem;height:1.7rem;margin:0 .5rem 0 0;border-radius:50%;object-fit:cover;vertical-align:middle}figure{margin:0}figcaption{font-size:.9rem;color:#4b5b54}pre{white-space:pre-wrap}a{color:#1a4f8b}nav ul{list-style:none;padding:0}nav li{margin:.5rem 0}.note{padding:.7rem 1rem;background:#e9eee9}@media print{body{max-width:none;padding:0;background:#fff;font-size:11pt}nav{display:none}article,figure{break-inside:avoid}h2,h3{break-after:avoid}}";

  function day(t) { return new Date(t).toLocaleDateString(LOC, { weekday: "short", day: "numeric", month: "short", year: "numeric" }); }
  function big(s) { return s.charAt(0).toUpperCase() + s.slice(1); }
  function many(n, a, b) { return n + " " + (n === 1 ? a : b); }

  // --- Events and listings ----------------------------------------------------
  // Dates of events have no time zone. They are read as days of the calendar here.
  function date(s) { var m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(String(s || "")); return m ? new Date(+m[1], m[2] - 1, +m[3]) : null; }
  function weekday(n) { return new Date(2023, 0, 1 + n).toLocaleDateString(LOC, { weekday: "long" }); }
  function event(v) {
    var d = date(v.date), end = date(v.endDate), last = date(v.last), now = new Date(), today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
    if (v.type !== "event" || !d || (v.repeat ? last && last < today : (end && end > d ? end : d) < today)) return null;
    var n = Math.floor((d.getDate() - 1) / 7), wd = weekday(d.getDay()), on = (v.days && v.days.length ? v.days : [d.getDay()]).map(weekday).join(", ");
    var often = { day: "Every day", week: "Every week: " + on, "2week": "Every 2 weeks: " + on, month: "Every month on day " + d.getDate(), nth: "Every month on the " + ["first", "second", "third", "fourth", "fifth"][n] + " " + wd, last: "Every month on the last " + wd, year: "Every year on " + d.toLocaleDateString(LOC, { day: "numeric", month: "long" }) }[v.repeat];
    var when = often ? often + (d > today || v.repeat === "2week" ? ", starting " + day(d) : "") + (last ? ", until " + day(last) : "") : day(d) + (end && end > d ? " to " + day(end) : "");
    var not = Object.keys(v.skip || {}).sort().map(date).filter(function (x) { return x && x >= today; }).slice(0, 12);
    return { group: "Events", at: often ? Math.max(d, today) : +d, title: (v.off ? "Cancelled: " : "") + v.title, lead: when + (v.start ? ", " + v.start + (v.end ? " to " + v.end : "") : ""), body: v.details,
      facts: [not.length && "Not on " + not.map(day).join(", "), v.why, v.place && "Where: " + v.place, v.host && "Host: " + v.host, v.cost && "Cost: " + v.cost, v.bring && "Bring: " + v.bring, v.contact && "Contact: " + v.contact] };
  }
  var LIST = {
    calendar: event,
    market: function (v) { return v.state === "done" ? null : { group: "Market", kind: { sell: "For sale", trade: "To trade", free: "Free to take", lend: "To borrow", want: "Wanted" }[v.kind], title: v.title, body: v.details, facts: [v.price && "Price: " + v.price, v.swap && "Would swap for: " + v.swap, v.amount && "Amount: " + v.amount, v.place && "Where: " + v.place, v.contact && "Contact: " + v.contact], who: v.name }; },
    jobs: function (v) { return v.filled ? null : { group: "Jobs", kind: v.kind === "work" ? "Offers work" : "Help wanted", title: v.title, body: v.details, facts: [v.pay && "Pay or trade: " + v.pay, v.place && "Where: " + v.place, v.contact && "Contact: " + v.contact], who: v.name }; },
    directory: function (v) { return { group: "Businesses and services", title: v.name, body: v.does, facts: [v.phone && "Contact: " + v.phone, v.place && "Where: " + v.place, v.hours && "Hours: " + v.hours], sort: true }; },
    supplies: function (v) {
      if (v.type === "request") return { group: "Supplies needed", kind: { now: "Needed today", soon: "Needed this week" }[v.when], title: v.item, facts: [v.left && "Still needed: " + v.left + " " + (v.unit || ""), v.place && "Where: " + v.place, v.contact && "Contact: " + v.contact], who: v.who };
      return { group: "Supplies in stock", title: v.name, facts: [v.count + " " + (v.unit || ""), v.holder && "Held by " + v.holder, { ask: "Ask first", free: "Free to anyone", trade: "For trade", emergency: "Emergencies only" }[v.terms]], sort: true };
    }
  };
  function listing(t) {
    var v = JSON.parse(t.from.data).value, x;
    if (v.ends && v.ends < Date.now() || v.type === "answers") return null;
    x = LIST[t.tag] ? LIST[t.tag](v) : { group: big(t.tag), title: t.title, body: t.body, facts: [] };
    if (x && x.title && v.ends) x.facts.push("Until " + day(v.ends));
    return x && x.title ? x : null;
  }

  // --- Pictures ---------------------------------------------------------------
  // They are made small enough that the page can be passed on by phone.
  function shrink(b, most) {
    var blob = new Blob([b], { type: "image/jpeg" });
    return new Promise(function (ok) {
      var i = new Image(), u = URL.createObjectURL(blob);
      function end(x) { URL.revokeObjectURL(u); ok(x && x.size < blob.size ? x : blob); }
      i.onerror = function () { end(null); };
      i.onload = function () {
        var k = Math.min(1, (most || 1000) / Math.max(i.naturalWidth, i.naturalHeight)), c = document.createElement("canvas");
        c.width = Math.max(1, Math.round(i.naturalWidth * k)); c.height = Math.max(1, Math.round(i.naturalHeight * k));
        try { c.getContext("2d").drawImage(i, 0, 0, c.width, c.height); c.toBlob(end, "image/jpeg", 0.75); } catch (e) { end(null); }
      };
      i.src = u;
    }).then(function (x) { return new Promise(function (ok, bad) { var r = new FileReader(); r.onload = function () { ok(r.result); }; r.onerror = bad; r.readAsDataURL(x); }); });
  }

  // make builds the page. o.days is how far back posts and pages go, or 0 for
  // everything. o.pictures says whether to take pictures along. o.trusted has
  // the codes of the outposts that the operator trusts, o.hide those that this
  // person does not want to see.
  function make(o) {
    return Promise.all([Carry.things(), o.pictures ? Carry.pictureNames() : []]).then(function (x) {
      var names = x[0].names, had = {}, since = o.days ? Date.now() / 1000 - o.days * 86400 : 0, codes = {}, faces = {}, count = 0, drawn = 0, jobs = [], froms = {}, ids = {}, links = [];
      x[1].forEach(function (n) { had[n] = 1; });
      function code(k) { return codes[k] = codes[k] || Carry.code(k); }
      function shown(t) { return !t.note && t.from.ok !== false && o.hide.indexOf(code(t.from.key)) < 0; }
      function fresh(t) { return t.time >= since || t.replies.some(function (r) { return r.time >= since; }); }
      var list = x[0].list.filter(shown);
      list.forEach(function (t) { t.replies = t.replies.filter(shown); });
      var d = document.implementation.createHTMLDocument("News"), body = d.body, nav = d.createElement("nav"), menu = d.createElement("ul");
      function el(to, tag, text, cls) { var y = d.createElement(tag); if (text) y.textContent = text; if (cls) y.className = cls; if (to) to.appendChild(y); return y; }
      function from(t) { froms[t.from.key] = 1; return (o.trusted.indexOf(code(t.from.key)) >= 0 ? "from " : "says it is from ") + names[t.from.key]; }
      function text(to, s) { if (s) to.appendChild(d.adoptNode(Shelf.prose(String(s)))); }
      function facts(to, l) { l.filter(Boolean).forEach(function (f) { el(to, "p", f); }); }
      function pictures(t, to) {
        t.images.forEach(function (im) {
          var n = "pictures/" + im.id + ".jpg", f;
          if (!had[n]) { el(to, "p", "A picture is left out" + (im.caption ? ": " + im.caption : "") + ".", "meta"); return; }
          f = el(to, "figure"); if (im.caption) el(f, "figcaption", im.caption);
          jobs.push(function () { return Carry.picture(n).then(shrink).then(function (u) { var i = d.createElement("img"); i.alt = im.caption || ""; i.setAttribute("src", u); f.insertBefore(i, f.firstChild); drawn++; }); });
        });
      }
      function section(title, l, draw) {
        if (!l.length) return;
        var s = el(null, "section"), id = "s" + menu.children.length, a = el(el(menu, "li"), "a", title + ", " + l.length);
        a.setAttribute("href", "#" + id); s.id = id; el(s, "h2", title); l.forEach(function (t) { draw(t, s); }); links.push(s);
      }
      function by(t, to) {
        var p = t.person, n = p && "faces/" + p.face + ".jpg", line;
        line = el(to, "p", [t.who && t.who !== names[t.from.key] ? t.who + (p && p.pronouns ? " (" + p.pronouns + ")" : "") : "", day((t.first || t.time) * 1000), from(t), t.first && t.first < t.time ? "changed " + day(t.time * 1000) : ""].filter(Boolean).join(", "), "meta");
        if (p && p.face && had[n]) jobs.push(function () { return (faces[n] = faces[n] || Carry.picture(n).then(function (b) { return shrink(b, 72); })).then(function (u) { var i = d.createElement("img"); i.className = "face"; i.alt = ""; i.setAttribute("src", u); line.insertBefore(i, line.firstChild); }); });
      }
      function thing(t, to, cls) {
        var a = el(to, "article", "", cls); a.id = "i" + t.root; ids[t.root] = 1; count++;
        if (t.title || !t.replies.length && t.kind !== "post") el(a, "h3", t.title || "Without a title");
        by(t, a); text(a, t.body); pictures(t, a);
        if (t.geo) el(a, "p", "At " + t.geo.lat.toFixed(5) + ", " + t.geo.lon.toFixed(5), "meta");
        t.replies.forEach(function (r) { var q = el(a, "div", "", "reply"); q.id = "i" + r.root; ids[r.root] = 1; count++; by(r, q); text(q, r.body); pictures(r, q); });
        return a;
      }
      function of(kind) { return list.filter(function (t) { return t.kind === kind; }); }
      section("Bulletins", of("bulletin"), function (t, s) { thing(t, s, t.category === "urgent" ? "bulletin urgent" : "bulletin"); });
      section("Posts", of("post").filter(fresh), function (t, s) { thing(t, s); });
      section("Replies to earlier posts", of("reply").filter(fresh), function (t, s) { t.title = "A reply"; thing(t, s); });

      var groups = {};
      of("entry").forEach(function (t) { var v; try { v = listing(t); } catch (e) { return; } if (v) { v.t = t; (groups[v.group] = groups[v.group] || []).push(v); } });
      Object.keys(groups).sort(function (a, b) { return (b === "Events") - (a === "Events") || a.localeCompare(b); }).forEach(function (g) {
        var l = groups[g];
        l.sort(function (a, b) { return g === "Events" ? a.at - b.at : a.sort ? String(a.title).localeCompare(String(b.title)) : b.t.time - a.t.time; });
        section(g, l, function (v, s) {
          var a = el(s, "article"); count++;
          if (v.kind) el(a, "p", v.kind, "kind");
          el(a, "h3", String(v.title)); if (v.lead) el(el(a, "p"), "strong", v.lead);
          text(a, v.body); facts(a, v.facts); el(a, "p", [v.who, from(v.t)].filter(Boolean).join(", "), "meta");
        });
      });

      // Pages of a collection follow it. One new page is enough to bring the
      // name of the collection along.
      var pages = of("page"), fits = pages.filter(fresh), inside = {}, heads = {}, loose = [];
      pages.forEach(function (t) { if (t.category === "collection") heads[t.root] = t; });
      fits.forEach(function (t) { if (t.category === "collection") inside[t.root] = inside[t.root] || []; else if (heads[t.parent]) (inside[t.parent] = inside[t.parent] || []).push(t); else loose.push(t); });
      function title(a, b) { return a.title.localeCompare(b.title); }
      Object.keys(inside).map(function (k) { return heads[k]; }).sort(title).forEach(function (c) {
        section(c.title, [c].concat(inside[c.root].sort(title)), function (t, s) { if (t !== c) { thing(t, s); return; } s.id = "i" + c.root; ids[c.root] = 1; count++; menu.lastChild.firstChild.setAttribute("href", "#" + s.id); menu.lastChild.firstChild.textContent = c.title + ", " + many(inside[c.root].length, "page", "pages"); by(c, s); text(s, c.body); pictures(c, s); });
      });
      section("Pages", loose.sort(title), function (t, s) { thing(t, s); });
      section("Places", of("place"), function (t, s) { var a = thing(t, s); if (t.category) a.insertBefore(el(null, "p", big(t.category), "kind"), a.firstChild); });
      if (!count) throw new Error("there is no news from that time");

      var who = Object.keys(froms).map(function (k) { return names[k]; }), main = who.length > 3 ? many(who.length, "outpost", "outposts") : who.length > 1 ? who.slice(0, -1).join(", ") + " and " + who[who.length - 1] : who[0], head = d.head, m;
      d.title = "News from " + main + ", " + day(Date.now());
      m = d.createElement("meta"); m.setAttribute("charset", "utf-8"); head.insertBefore(m, head.firstChild);
      m = el(head, "meta"); m.setAttribute("http-equiv", "Content-Security-Policy"); m.setAttribute("content", "default-src 'none'; img-src data:; style-src 'unsafe-inline'");
      m = el(head, "meta"); m.setAttribute("name", "viewport"); m.setAttribute("content", "width=device-width,initial-scale=1");
      d.documentElement.lang = document.documentElement.lang || "en";
      el(body, "h1", "News from " + main);
      el(body, "p", "Put together on " + day(Date.now()) + (o.days ? ", with posts and pages of the last " + o.days + " days" : "") + ". This page needs no connection.", "meta");
      nav.setAttribute("aria-label", "Contents"); nav.appendChild(menu); body.appendChild(nav);
      links.forEach(function (s) { body.appendChild(s); });
      var end = el(body, "footer"); el(end, "h2", "About this page");
      el(end, "p", "Someone brought you this from an outpost, a place where people nearby share news and useful pages without the Internet. To answer, tell the person who brought it, or visit the outpost yourself.");
      el(end, "p", "Nothing proves that this copy is unchanged. If much depends on something in it, ask the outpost.", "note");
      // Links between things work inside the page. Others to an outpost lead nowhere.
      Array.prototype.forEach.call(body.querySelectorAll("section a"), function (a) {
        var to = /^\/(?:community|board|maps\/place)\/([0-9a-f]{20})$/.exec(a.getAttribute("href"));
        if (!to) return;
        if (ids[to[1]]) { a.setAttribute("href", "#i" + to[1]); return; }
        while (a.firstChild) a.parentNode.insertBefore(a.firstChild, a);
        a.parentNode.removeChild(a);
      });
      // One picture after the other, as phones have little memory.
      return jobs.reduce(function (p, j) { return p.then(j); }, Promise.resolve()).then(function () {
        return { blob: new Blob(["<!doctype html>\n", d.documentElement.outerHTML.replace("</head>", function () { return "<style>" + LOOK + "</style></head>"; })], { type: "text/html" }), count: count, pictures: drawn };
      });
    });
  }
  window.Leaf = { make: make };
})();
