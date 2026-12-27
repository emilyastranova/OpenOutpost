/* Puts what someone carries among the saved pages of the app, so that it opens,
   is searched and is listed like everything else that is saved. Each thing gets
   the address it has at an outpost. */
(function () {
  "use strict";
  // Dates as the device likes them, or in the language of the page.
  var LOC = document.documentElement.lang === "en" ? undefined : document.documentElement.lang;
  var doc = document;
  function el(tag, text, cls) { var x = doc.createElement(tag); if (text) x.textContent = text; if (cls) x.className = cls; return x; }
  function link(text, to, cls) { var a = el("a", text, cls); a.setAttribute("href", to); return a; }
  function day(t) { return new Date(t * 1000).toLocaleDateString(LOC, { day: "numeric", month: "short", year: "numeric" }); }
  function big(s) { return s.charAt(0).toUpperCase() + s.slice(1); }

  // --- Text ---------------------------------------------------------------------
  // Enough of Markdown to read by. It only ever makes text and plain elements.
  function inline(p, s) {
    var m, re = /\*\*([^*]+)\*\*|\*([^*\s][^*]*)\*|`([^`]+)`|!?\[([^\]]*)\]\((\S+?)\)|(https?:\/\/[^\s<>)]+)/;
    while ((m = re.exec(s))) {
      if (m.index) p.appendChild(doc.createTextNode(s.slice(0, m.index)));
      if (m[1]) inline(p.appendChild(el("strong")), m[1]);
      else if (m[2]) inline(p.appendChild(el("em")), m[2]);
      else if (m[3]) p.appendChild(el("code", m[3]));
      else {
        var to = m[5] || m[6], near = /^\/(community|board|maps\/place)\/[0-9a-f]{20}$/.test(to), a = near ? link(m[4] || to, to) : /^https?:\/\//.test(to) ? el("a", m[4] || to) : el("span", m[4] || to);
        if (!near && a.href !== undefined) { a.href = to; a.rel = "noopener nofollow"; }
        p.appendChild(a);
      }
      s = s.slice(m.index + m[0].length);
    }
    if (s) p.appendChild(doc.createTextNode(s));
  }
  function prose(text) {
    var out = el("div", "", "prose"), code = null, l = null, p = null;
    text.replace(/\r/g, "").split("\n").forEach(function (s) {
      var m;
      if (/^```/.test(s)) { if (code) code = null; else { code = out.appendChild(el("pre")); l = p = null; } return; }
      if (code) { code.appendChild(doc.createTextNode(s + "\n")); return; }
      if (!s.trim()) { p = null; if (l && !/^\s/.test(s)) l = null; return; }
      if ((m = /^#{1,6}\s+(.*)/.exec(s))) { l = p = null; inline(out.appendChild(el("h4")), m[1]); return; }
      if ((m = /^\s*(?:[-*]|(\d+)\.)\s+(.*)/.exec(s))) {
        var tag = m[1] ? "OL" : "UL";
        if (!l || l.nodeName !== tag) l = out.appendChild(el(tag));
        p = l.appendChild(el("li")); inline(p, m[2].replace(/^\[ \]/, "\u2610").replace(/^\[[xX]\]/, "\u2611"));
        return;
      }
      if (/^(-{3,}|\*{3,})$/.test(s.trim())) { l = p = null; out.appendChild(el("hr")); return; }
      if (p) p.appendChild(el("br")); else { l = null; p = out.appendChild(el("p")); }
      inline(p, s.replace(/^>\s?/, ""));
    });
    return out;
  }

  // --- Pages --------------------------------------------------------------------
  var WHERE = { post: ["/board/", "Board", "/board"], page: ["/community/", "Library", "/library"], place: ["/maps/place/", "Map", "/maps"] };
  var GROUP = { post: "Board", page: "Community pages", place: "Places on the map", bulletin: "Bulletins", reply: "Replies to posts that are not here", entry: "Listings" };
  function urlOf(t) { return (WHERE[t.kind] || ["/carry/item/"])[0] + (t.kind === "entry" ? t.tag + "-" + t.root.replace(/[^\w-]/g, "_") : t.root); }
  function titleOf(t) { return t.title || t.body.replace(/[*#`]/g, "").slice(0, 80) || "Without a title"; }

  function run(o) {
    var known = {};
    o.trusted.forEach(function (k) { known[k] = 1; });
    return Promise.all([Carry.things(), Carry.all("files"), Carry.pictureNames(), o.cache.match("/offline").then(function (r) { return r ? Promise.all([r.text(), r]) : null; })]).then(function (x) {
      var list = x[0].list, names = x[0].names, files = x[1], pics = {}, base = x[3], idx = o.load("saved", {}), want = {}, version = 3, people = Object.keys(x[0].people).map(function (k) { return x[0].people[k]; });
      if (!base) return 0;
      x[2].forEach(function (n) { pics[n] = 1; });
      // Outposts that this person does not want to see stay out.
      var hide = "." + (doc.body.getAttribute("data-hide") || "") + ".", codes = {};
      function shown(t) { if (t.note) return true; var k = t.from.key; codes[k] = codes[k] || Carry.code(k); return hide.indexOf("." + codes[k] + ".") < 0; }
      list = list.filter(shown); list.forEach(function (t) { t.replies = t.replies.filter(shown); });
      function sure(t) { return !t.note && t.from.ok === true && known[Carry.code(t.from.key)]; }
      function from(t) { return t.note ? "not posted yet" : sure(t) ? "from " + names[t.from.key] : "says it is from " + names[t.from.key]; }
      function headers(r) {
        var h = { "Content-Type": "text/html; charset=utf-8" };
        ["Content-Security-Policy", "X-Outpost", "X-Content-Type-Options", "Referrer-Policy"].forEach(function (k) { if (r.headers.get(k)) h[k] = r.headers.get(k); });
        return h;
      }
      function out(d) { return "<!doctype html>\n" + d.documentElement.outerHTML; }
      function gallery(t, to) {
        t.images.forEach(function (im) {
          if (!pics["pictures/" + im.id + ".jpg"]) { to.appendChild(el("p", "A picture belongs here, but you do not carry it" + (im.caption ? ": " + im.caption : "") + ".", "meta")); return; }
          var f = el("figure"), i = el("img"); i.setAttribute("src", "/images/" + im.id + ".jpg"); i.alt = im.caption || "";
          f.appendChild(i); if (im.caption) f.appendChild(el("figcaption", im.caption)); to.appendChild(f);
        });
      }
      function whole(t) { var p = prose(t.body); gallery(t, p); return p; }
      function face(p) {
        if (!p || !p.face || !pics["faces/" + p.face + ".jpg"]) return null;
        var i = el("img", "", "face"); i.setAttribute("src", "/faces/" + p.face + ".jpg"); i.setAttribute("alt", ""); i.setAttribute("width", "44"); i.setAttribute("height", "44"); return i;
      }
      // rename puts what is newer about people on pages that an outpost made.
      function rename(d) {
        var at = Number(d.body.getAttribute("data-rendered")) || 0, n = 0, here = d.body.getAttribute("data-outpost"); // starts its code
        people.forEach(function (p) {
          if (p.stamp <= at || !shown({ from: p })) return;
          var code = Carry.code(p.key), l = d.querySelectorAll('.byline .by a[href="/people/' + p.username + (here && code.replace(/-/g, "").toLowerCase().indexOf(here) === 0 ? "" : "@" + code) + '"]');
          for (var i = 0; i < l.length; i++) {
            var by = l[i].closest(".by"), box = l[i].closest(".byline"), old = box.querySelector(".face"), now = face(p), strong = l[i].closest("strong") || l[i];
            if (l[i].textContent !== p.name) { l[i].textContent = p.name; n++; }
            while (strong.nextSibling) by.removeChild(strong.nextSibling);
            if (p.pronouns) by.appendChild(d.createTextNode(" (" + p.pronouns + ")"));
            if (old && now && old.getAttribute("src") === now.getAttribute("src")) continue;
            if (old && (!p.face || now)) { box.removeChild(old); n++; }
            if (now) { box.insertBefore(d.adoptNode(now), box.firstChild); n++; }
          }
        });
        return n;
      }
      function byline(t) {
        var b = el("div", "", "byline"), f = face(t.person); if (f) b.appendChild(f);
        var d = b.appendChild(el("div")), p = d.appendChild(el("p", "", "by")), m = d.appendChild(el("p", "", "meta")), s = m.appendChild(el("span", "", "when"));
        p.appendChild(el("strong", t.who || (t.note ? "Someone" : names[t.from.key])));
        if (t.person && t.person.pronouns) p.appendChild(doc.createTextNode(" (" + t.person.pronouns + ")"));
        s.textContent = (t.kind === "reply" ? "" : big(t.category || t.tag || t.kind) + ", ") + day(t.first || t.time) + (t.first && t.first < t.time ? ", changed " + day(t.time) : "");
        m.appendChild(doc.createTextNode(" ")); m.appendChild(el("span", from(t), "from"));
        return b;
      }
      function origin(t) {
        if (t.note) {
          var q = el("aside", "", "prov community"), w = el("p");
          q.appendChild(el("p", t.note.mine ? "You wrote this on this device. No outpost has it yet." : (t.who || "Someone") + " wrote this away from an outpost, and you carry it. Nobody has checked it."));
          w.appendChild(link("See what waits to be sent", "/write")); q.appendChild(w); return q;
        }
        var a = el("aside", "", "prov community"), way = t.from.how === "parcel" ? "in a parcel" : "over a link";
        a.appendChild(el("p", "You carry this. It is from " + names[t.from.key] + ", and came to this device " + way + " on " + day(t.from.got / 1000) + "."));
        if (t.from.ok === null) a.appendChild(el("p", "This browser cannot check its signature. An outpost does when you hand it over."));
        else if (!known[Carry.code(t.from.key)]) a.appendChild(el("p", "Its signature is right, but nobody here has confirmed that outpost.", "warn"));
        a.appendChild(el("p", "Code of the outpost: " + Carry.code(t.from.key), "fp"));
        return a;
      }
      function reply(t) {
        var q = el("div", "", "sheet reply"); q.id = t.id; q.setAttribute("data-carried", "");
        q.appendChild(byline(t)); q.appendChild(whole(t)); return q;
      }
      function pagesOf(t) { return list.filter(function (y) { return y.kind === "page" && y.parent === t.root && y.category !== "collection"; }).sort(function (a, b) { return titleOf(a).localeCompare(titleOf(b)); }); }
      // sheet makes a whole page in the look of this outpost.
      function sheet(title, back, name, fill) {
        var d = new DOMParser().parseFromString(base[0], "text/html"), m = d.querySelector("main"), a = el("article", "", "wrap read"), s = el("div", "", "sheet"), on = d.querySelectorAll("nav a.on");
        d.title = title + " \u2013 " + (d.body.getAttribute("data-name") || "");
        d.body.setAttribute("data-rendered", String(Math.floor(Date.now() / 1000)));
        for (var i = 0; i < on.length; i++) on[i].className = "";
        m.textContent = "";
        var c = el("p", "", "crumb"); c.appendChild(link(name, back)); a.appendChild(c); a.appendChild(s); m.appendChild(d.adoptNode(a));
        s.appendChild(el("h1", title)); fill(s, a);
        return out(d);
      }
      function make(t) {
        var w = WHERE[t.kind] || ["", "Offline", "/offline"];
        if (t.kind === "bulletin") w = ["", "Bulletins", "/bulletins"];
        return sheet(titleOf(t), w[2], w[1], function (s, a) {
          s.appendChild(byline(t)); s.appendChild(whole(t));
          if (t.geo) {
            var p = el("p", "", "coords"), at = t.geo.lat.toFixed(5) + "," + t.geo.lon.toFixed(5);
            p.textContent = at.replace(",", ", "); s.appendChild(p);
            p = el("p"); p.appendChild(link("Show on the map", t.line ? "/maps#show=" + t.root : "/maps#at=" + at, "button")); s.appendChild(p);
          }
          if (t.category === "collection") {
            var c = el("section"), u = el("ul", "", "list"), l = pagesOf(t); c.id = "pages";
            c.appendChild(el("h2", l.length + (l.length === 1 ? " page" : " pages"))); l.forEach(function (y) { u.appendChild(row(y)); });
            if (l.length) c.appendChild(u); else c.appendChild(el("p", "Nothing in it yet."));
            var add = el("p"); add.appendChild(link("Add a page", "/community/new#in=" + t.root, "button")); s.insertBefore(add, s.querySelector(".prose").nextSibling); a.appendChild(c);
          } else if (t.kind === "page" && t.parent) list.forEach(function (y) { if (y.root === t.parent) { var up = a.querySelector(".crumb"); up.appendChild(doc.createTextNode(", ")); up.appendChild(link(titleOf(y), urlOf(y))); } });
          s.appendChild(origin(t));
          if (t.kind === "post") {
            var r = el("section"); r.id = "replies"; r.appendChild(el("h2", "Replies")); a.appendChild(r);
            t.replies.forEach(function (y) { r.appendChild(reply(y)); });
            if (!t.replies.length) r.appendChild(el("p", "You carry no replies to it."));
            var f = el("form", "", "form"), b = el("label", "Your reply"), x = el("textarea"), w2 = el("label", "Your name"), n = el("input"), say = el("span");
            f.setAttribute("data-outbox", "reply"); f.setAttribute("data-parent", t.root); f.id = "reply"; f.setAttribute("method", "post"); f.setAttribute("action", "/board/" + t.root);
            x.setAttribute("name", "body"); x.setAttribute("rows", "4"); x.setAttribute("data-md", ""); b.appendChild(x);
            w2.appendChild(doc.createTextNode(" ")); w2.appendChild(el("span", "optional", "hint")); n.setAttribute("name", "author"); n.setAttribute("maxlength", "60"); n.setAttribute("data-remember", "author"); w2.appendChild(n);
            say.setAttribute("data-outbox-status", ""); say.setAttribute("role", "status");
            f.appendChild(b); f.appendChild(w2); f.appendChild(el("button", "Reply")); f.appendChild(doc.createTextNode(" ")); f.appendChild(say); r.appendChild(f);
          }
        });
      }
      function fileSheet(f) {
        return sheet(f.title, "/library", "Library", function (s) {
          var kind = f.type.split("/")[0], v;
          if (kind === "image") { v = el("div", "", "prose"); v.appendChild(el("img")).setAttribute("src", f.url); s.appendChild(v); }
          else if (kind === "video" || kind === "audio") { v = el(kind); v.setAttribute("controls", ""); v.setAttribute("src", f.url); s.appendChild(v); }
          v = el("p"); v.appendChild(link("Open the file", f.url, "button")); s.appendChild(v);
          s.appendChild(el("p", f.name + (f.origin ? ", from " + f.origin : "") + (f.license ? ", " + f.license : ""), "meta"));
          v = el("aside", "", "prov community"); v.appendChild(el("p", "You carry this. It came in a parcel from " + f.from + " on " + day(f.got / 1000) + ".")); s.appendChild(v);
        });
      }

      // Pages that an outpost made are kept. Newer replies are added to them.
      function mend(t, r) {
        return r.text().then(function (h) {
          var d = new DOMParser().parseFromString(h, "text/html"), old = d.querySelectorAll("[data-carried]"), did = old.length, at = Number(d.body.getAttribute("data-rendered")) || 0, box = d.getElementById("replies"), body = d.querySelector(".sheet .prose") || d.querySelector(".prose"), i;
          for (i = 0; i < old.length; i++) old[i].parentNode.removeChild(old[i]);
          did += rename(d);
          if (box) t.replies.forEach(function (y) { if (!d.getElementById(y.id) && y.time > at) { box.appendChild(reply(y)); did++; } });
          if (body && !t.note && t.time > at) {
            var n = el("section"); n.setAttribute("data-carried", ""); n.appendChild(el("h2", "Changed since")); n.appendChild(byline(t)); n.appendChild(prose(t.body)); n.appendChild(origin(t));
            body.parentNode.insertBefore(n, body.nextSibling); did++;
          }
          var there = d.getElementById("pages");
          if (there && t.category === "collection") {
            var extra = pagesOf(t).filter(function (y) { return !d.querySelector('#pages a[href="' + urlOf(y) + '"]'); });
            if (extra.length) { var x = section("Pages you carry", extra.map(function (y) { return row(y); })); there.appendChild(x); did++; }
          }
          if (did) return o.cache.put(urlOf(t), new Response(out(d), { headers: headers(r) }));
        });
      }

      // Lists that are saved get what they lack.
      function row(t, to) {
        var li = el("li", "", "item"), a = link("", to || urlOf(t)), m = el("p", "", "meta");
        a.appendChild(el("strong", titleOf(t))); li.appendChild(a);
        m.textContent = (t.who ? t.who + ", " : "") + day(t.first || t.time) + (t.category === "collection" ? ", " + pagesOf(t).length + (pagesOf(t).length === 1 ? " page" : " pages") : "") + (t.replies.length ? ", " + t.replies.length + (t.replies.length === 1 ? " reply" : " replies") : "") + " "; m.appendChild(el("span", from(t), "from")); li.appendChild(m);
        return li;
      }
      function section(title, nodes, cls) {
        var s = el("section"), u = el("ul", "", cls || "list"); s.setAttribute("data-carried", ""); s.appendChild(el("h2", title));
        nodes.slice(0, 50).forEach(function (n) { u.appendChild(n); }); s.appendChild(u);
        if (nodes.length > 50) { var p = el("p"); p.appendChild(link("See all " + nodes.length, "/carry/read")); s.appendChild(p); }
        return s;
      }
      function notice(t) {
        var a = el("article", "", "bulletin" + (t.category === "urgent" && sure(t) ? " urgent" : "")), h = el("h3"); a.id = t.id;
        if (t.category === "urgent" && sure(t)) { h.appendChild(el("span", "Urgent", "tag bad")); h.appendChild(doc.createTextNode(" ")); }
        h.appendChild(doc.createTextNode(t.title)); a.appendChild(h); a.appendChild(prose(t.body));
        a.appendChild(el("p", (sure(t) ? "From " + names[t.from.key] : "Says it is from " + names[t.from.key] + ", not confirmed") + ", " + day(t.time) + (t.expires ? ". Ends " + day(t.expires) : ""), "meta"));
        return a;
      }
      function before(d, sel, n) { var x = d.querySelector(sel); if (x) x.parentNode.insertBefore(n, x); else (d.querySelector("main .wrap:last-child") || d.querySelector("main")).appendChild(n); }
      function lists() {
        function of(kind, d) { return list.filter(function (t) { return t.kind === kind && !d.getElementById(t.id) && !d.getElementById("p-" + t.id) && !d.querySelector('a[href="' + urlOf(t) + '"]'); }); }
        function notices(d, only) {
          var l = of("bulletin", d).filter(function (t) { return !only || sure(t); }); if (!l.length) return null;
          var s = el("section", "", only ? "bulletins" : ""); s.setAttribute("data-carried", ""); s.appendChild(el("h2", "Bulletins you carry")); l.forEach(function (t) { s.appendChild(notice(t)); }); return s;
        }
        var plans = {
          "/": function (d) { var s = notices(d, true), w = d.querySelector("main > .wrap"); if (s && w) w.insertBefore(s, w.firstChild); },
          "/bulletins": function (d) { var s = notices(d); if (s) before(d, "main .downloads", s); },
          "/board": function (d) {
            var l = of("post", d).map(function (t) {
              var li = el("li", "", "sheet card"), h = el("h2"), text = prose(t.body).textContent.replace(/\s+/g, " "); li.id = t.id;
              li.appendChild(byline(t)); h.appendChild(link(titleOf(t), urlOf(t))); li.appendChild(h);
              li.appendChild(el("p", text.slice(0, 240) + (text.length > 240 ? "\u2026" : ""), "excerpt"));
              if (t.replies.length) li.appendChild(el("p", t.replies.length + (t.replies.length === 1 ? " reply" : " replies"), "meta"));
              return li;
            });
            if (!l.length) return;
            var s = section("Posts you carry", l, "list cards"), f = d.querySelector("main .filter"); if (f) f.parentNode.insertBefore(s, f.nextSibling); else before(d, "main .downloads", s);
          },
          "/library": function (d) {
            var l = of("page", d).filter(function (t) { return !t.parent || !list.some(function (y) { return y.root === t.parent; }); }).map(function (t) { return row(t); }), w = d.querySelector("main .wrap");
            if (l.length) w.appendChild(section("Community pages you carry", l));
            if (files.length) w.appendChild(section("Files you carry", files.map(function (f) { var li = el("li", "", "item"), a = link("", "/carry/item/" + f.id); a.appendChild(el("strong", f.title)); li.appendChild(a); li.appendChild(el("p", "from " + f.from, "meta")); return li; })));
          },
          "/maps": function (d) {
            var l = of("place", d).filter(function (t) { return t.geo; }).map(function (t) { var li = row(t), m = li.querySelector(".meta"); m.insertBefore(doc.createTextNode(" "), m.firstChild); m.insertBefore(el("span", ({ walk: "On foot", bike: "By bike", horse: "By horse", drive: "By vehicle", boat: "By boat" })[t.category] || big(t.category || "place"), "cat"), m.firstChild); li.id = "p-" + t.id; li.setAttribute("data-carried", ""); li.setAttribute("data-lat", t.geo.lat); li.setAttribute("data-lon", t.geo.lon); if (t.line) li.setAttribute("data-line", t.line); li.setAttribute("data-kind", (t.category || "other").replace(/\W/g, "")); li.setAttribute("data-letter", t.line ? "~" : titleOf(t).charAt(0).toUpperCase()); return li; }), u = d.querySelector("[data-places]");
            if (!l.length) return;
            if (!u) { u = el("ul", "", "list places"); u.setAttribute("data-places", ""); u.setAttribute("data-carried", ""); before(d, "#places p", u); }
            l.forEach(function (li) { u.appendChild(li); });
          }
        };
        list.forEach(function (t) {
          if (t.kind === "entry") plans["/x/" + t.tag + "/"] = plans["/x/" + t.tag + "/"] || function (d) {
            (d.querySelector("main .wrap") || d.querySelector("main")).appendChild(section("Listings you carry", list.filter(function (y) { return y.kind === "entry" && y.tag === t.tag; }).map(function (y) { return row(y); })));
          };
        });
        // Those left from before have to go, even if nothing takes their place.
        return o.cache.keys().then(function (ks) {
          ks.forEach(function (k) { var u = new URL(k.url); if (/^\/x\/[\w-]+\/$/.test(u.pathname) && !u.search) plans[u.pathname] = plans[u.pathname] || function () {}; });
          return Object.keys(plans).reduce(function (p, u) {
            return p.then(function () { return o.cache.match(u, { ignoreVary: true }); }).then(function (r) {
              if (!r) return;
              return r.text().then(function (h) {
                if (!list.length && !files.length && h.indexOf("data-carried") < 0) return;
                var d = new DOMParser().parseFromString(h, "text/html"), old = d.querySelectorAll("[data-carried]");
                for (var i = 0; i < old.length; i++) old[i].parentNode.removeChild(old[i]);
                var none = d.querySelectorAll("main .wrap > p,main section > p"), n;
                for (n = 0; n < none.length; n++) none[n].hidden = false;
                rename(d); plans[u](d);
                // "No posts here yet" would be wrong next to some.
                if (d.querySelector("[data-carried]")) for (n = 0; n < none.length; n++) if (/^(No posts|There are none|Nobody has)\b/.test(none[n].textContent)) none[n].hidden = true;
                return o.cache.put(u, new Response(out(d), { headers: headers(r) }));
              });
            });
          }, Promise.resolve());
        });
      }

      function looks(t) { return t.person ? t.person.stamp + (face(t.person) ? "f" : "") : ""; }
      var plain = headers(base[1]); plain["X-Carried"] = "1";
      var jobs = list.map(function (t) {
        return { url: urlOf(t), title: titleOf(t), group: t.note ? "Not posted yet" : t.category === "collection" ? "Collections" : GROUP[t.kind], time: t.time, ids: t.ids.concat.apply(t.ids, t.replies.map(function (r) { return r.ids; })), thing: t, more: [], extra: 0,
          mark: [version, o.v, t.from.stamp, t.from.ok, !t.note && !!known[Carry.code(t.from.key)], t.category === "collection" ? pagesOf(t).map(function (y) { return y.root + y.from.stamp; }).join() : t.parent && list.some(function (y) { return y.root === t.parent; }), t.images.filter(function (i) { return pics["pictures/" + i.id + ".jpg"]; }).length, looks(t)].concat(t.replies.map(function (r) { return r.id + r.from.stamp + looks(r); })).join() };
      }).concat(files.map(function (f) { return { url: "/carry/item/" + f.id, title: f.title, group: "Files", time: f.got / 1000, ids: [f.id], file: f, more: [f.url], extra: f.size, mark: [version, o.v, f.got].join() }; }));
      jobs.forEach(function (j) { want[j.url] = j; });
      var gone = Object.keys(idx).filter(function (u) { return idx[u].parcel && !want[u]; });
      return gone.reduce(function (p, u) { return p.then(function () { return o.drop(o.cache, u); }); }, Promise.resolve()).then(function () {
        idx = o.load("saved", {});
        function next() {
          var j = jobs.shift(), was = j && idx[j.url];
          if (!j) return Promise.resolve();
          if (was && was.parcel && was.mark === j.mark) return next();
          return o.cache.match(j.url, { ignoreVary: true }).then(function (r) {
            if (r && !r.headers.get("X-Carried")) return j.thing ? mend(j.thing, r) : null;
            var h = j.file ? fileSheet(j.file) : make(j.thing);
            return o.cache.put(j.url, new Response(h, { headers: plain })).then(function () {
              idx[j.url] = { title: j.title, bytes: h.length + j.extra, more: j.more, by: "", parcel: 1, group: j.group, time: j.time, mark: j.mark, ids: j.ids };
            });
          }).then(next);
        }
        return Promise.all([next(), next(), next(), next()]);
      }).then(function () {
        var all = o.load("saved", {}); // a sync may have changed it meanwhile
        Object.keys(want).forEach(function (u) { if (idx[u] && idx[u].parcel && (!all[u] || all[u].parcel)) all[u] = idx[u]; });
        o.keep("saved", all);
        return lists();
      }).then(function () { return Object.keys(want).length; });
    });
  }

  window.Shelf = { prose: prose, run: run, urlOf: urlOf };
})();
