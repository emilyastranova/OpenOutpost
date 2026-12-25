// The games. Progress is kept in this browser and nothing is sent anywhere.
(function () {
  "use strict";
  var root = document.getElementById("games"), P = window.Puzzles;
  if (!root || !P) return;
  function el(tag, text, props) { var e = document.createElement(tag); if (text !== undefined && text !== null) e.textContent = text; for (var k in props || {}) if (k.indexOf("-") > 0) e.setAttribute(k, props[k]); else e[k] = props[k]; for (var i = 3; i < arguments.length; i++) if (arguments[i]) e.appendChild(arguments[i]); return e; }
  function load(k, d) { try { return JSON.parse(localStorage.getItem("games." + k)) || d; } catch (e) { return d; } }
  function keep(k, v) { try { localStorage.setItem("games." + k, JSON.stringify(v)); } catch (e) {} }
  function two(n) { return (n < 10 ? "0" : "") + n; }
  function today() { var d = new Date(); return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()); }
  function btn(text, fn, props) { var b = el("button", text, props); b.type = "button"; b.onclick = fn; return b; }
  function table(rows, cols, cls, cell) { var t = el("table", null, { className: "g-board " + cls }), body = el("tbody"); for (var y = 0; y < rows; y++) { var tr = el("tr"); for (var x = 0; x < cols; x++) { var td = el("td"); cell(td, x, y); tr.appendChild(td); } body.appendChild(tr); } t.appendChild(body); return t; }
  var keys = null;

  var GAMES = {
    word: ["Word of the day", function (box) {
      var day = today(), answer = P.word(day), s = load("word", {}), stats = load("wordstats", { played: 0, won: 0, run: 0, last: "" });
      if (s.day !== day) s = { day: day, tries: [] };
      var now = "", note = el("p", "", { role: "status" }), grid = el("div"), pad = el("div", null, { className: "g-keys" });
      function over() { return s.tries.length === 6 || s.tries[s.tries.length - 1] === answer; }
      function draw() {
        grid.textContent = ""; pad.textContent = "";
        var known = {};
        for (var r = 0; r < 6; r++) {
          var w = s.tries[r] || (r === s.tries.length ? now : ""), marks = s.tries[r] ? P.score(w, answer) : null, row = el("div", null, { className: "g-row" });
          for (var i = 0; i < 5; i++) {
            var c = el("span", w[i] || "", { className: "g-cell" + (marks ? " g-" + marks[i] : "") });
            if (marks) { c.setAttribute("aria-label", w[i] + ", " + ["not in the word", "in the word, elsewhere", "right"][marks[i]]); known[w[i]] = Math.max(known[w[i]] || 0, marks[i]); }
            row.appendChild(c);
          }
          grid.appendChild(row);
        }
        ["qwertyuiop", "asdfghjkl", ">zxcvbnm<"].forEach(function (l) {
          var d = el("div");
          l.split("").forEach(function (k) { d.appendChild(btn(k === ">" ? "Enter" : k === "<" ? "⌫" : k, function () { press(k === ">" ? "Enter" : k === "<" ? "Backspace" : k); }, { className: known[k] !== undefined ? "g-" + known[k] : "", "aria-label": k === "<" ? "Delete" : k === ">" ? "Enter" : k })); });
          pad.appendChild(d);
        });
        if (over()) note.textContent = (s.tries[s.tries.length - 1] === answer ? "Solved in " + s.tries.length + "." : "The word was " + answer.toUpperCase() + ".") + " Solved " + stats.won + " of " + stats.played + ", " + stats.run + " in a row. A new word comes tomorrow.";
      }
      function press(k) {
        if (over()) return;
        if (/^[a-z]$/i.test(k) && now.length < 5) now += k.toLowerCase(); else if (k === "Backspace") now = now.slice(0, -1);
        else if (k === "Enter") {
          if (now.length < 5) { note.textContent = "Five letters, please."; return; }
          s.tries.push(now); now = ""; note.textContent = ""; keep("word", s);
          if (over()) { var won = s.tries[s.tries.length - 1] === answer; stats.played++; if (won) { stats.won++; stats.run++; } else stats.run = 0; keep("wordstats", stats); }
        } else return;
        draw();
      }
      keys = press;
      box.appendChild(el("p", "Guess the five-letter word in six tries. Green is the right place. A dashed border means the letter is elsewhere in the word."));
      box.appendChild(grid); box.appendChild(note); box.appendChild(pad); draw();
    }],

    crossword: ["Crossword", function (box) {
      var seed = load("crossnow", {}).day === today() ? load("crossnow", {}).seed : today(), c = P.crossword(seed), s = load("cross", {}), fields = {}, across = true, note = el("p", "", { role: "status" });
      if (s.seed !== seed) s = { seed: seed, letters: {} };
      function wordAt(x, y, down) { return c.words.filter(function (w) { return w.down === down && (down ? x === w.x && y >= w.y && y < w.y + w.word.length : y === w.y && x >= w.x && x < w.x + w.word.length); })[0]; }
      function mark(x, y) {
        var w = wordAt(x, y, !across) || wordAt(x, y, across); if (!w) return; across = !w.down;
        for (var k in fields) fields[k].parentNode.classList.remove("on");
        for (var i = 0; i < w.word.length; i++) fields[(w.x + (w.down ? 0 : i)) + "," + (w.y + (w.down ? i : 0))].parentNode.classList.add("on");
        note.textContent = w.n + (w.down ? " down: " : " across: ") + w.clue + " (" + w.word.length + ")";
      }
      function step(x, y, n) { var f = fields[(x + (across ? n : 0)) + "," + (y + (across ? 0 : n))]; if (f) f.focus(); }
      function done() { for (var k in fields) if (fields[k].value.toUpperCase() !== c.cells[k].letter) return false; return true; }
      var t = table(c.h, c.w, "g-cross", function (td, x, y) {
        var k = x + "," + y, cell = c.cells[k];
        if (!cell) { td.className = "wall"; return; }
        if (cell.n) td.appendChild(el("small", cell.n));
        var i = el("input", null, { value: s.letters[k] || "", autocomplete: "off", spellcheck: false, "aria-label": "Row " + (y + 1) + ", column " + (x + 1), autocapitalize: "characters" });
        i.onfocus = function () { mark(x, y); i.select(); };
        i.onclick = function () { if (i.dataset.was) { across = !across; mark(x, y); } i.dataset.was = "1"; };
        i.onblur = function () { delete i.dataset.was; };
        i.oninput = function () { var v = i.value.replace(/[^a-z]/gi, "").slice(-1).toUpperCase(); i.value = v; td.classList.remove("wrong"); s.letters[k] = v; keep("cross", s); if (v) step(x, y, 1); if (done()) note.textContent = "All done. Well solved!"; };
        i.onkeydown = function (e) {
          if (e.key === "Backspace" && !i.value) { step(x, y, -1); e.preventDefault(); return; }
          var d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key]; if (!d) return;
          across = !d[1]; var f = fields[(x + d[0]) + "," + (y + d[1])]; if (f) f.focus(); e.preventDefault();
        };
        fields[k] = i; td.appendChild(i);
      });
      function list(down) {
        var ol = el("ul"); c.words.filter(function (w) { return w.down === down; }).forEach(function (w) { ol.appendChild(el("li", null, {}, btn(w.n + ". " + w.clue + " (" + w.word.length + ")", function () { across = !down; fields[w.x + "," + w.y].focus(); }))); });
        return el("div", null, {}, el("h3", down ? "Down" : "Across"), ol);
      }
      box.appendChild(note); box.appendChild(t);
      box.appendChild(el("p", null, {}, btn("Check", function () { var n = 0; for (var k in fields) { var bad = fields[k].value && fields[k].value.toUpperCase() !== c.cells[k].letter; fields[k].parentNode.classList.toggle("wrong", !!bad); if (bad) n++; } note.textContent = n ? n + " wrong so far." : done() ? "All done. Well solved!" : "Nothing wrong so far."; }),
        btn("Another one", function () { keep("crossnow", { day: today(), seed: String(Math.random()) }); open("crossword"); })));
      box.appendChild(el("div", null, { className: "g-clues" }, list(false), list(true)));
    }],

    sudoku: ["Sudoku", function (box) {
      var s = load("sudoku", {});
      if (!s.seed || (s.daily && s.seed !== today())) s = { seed: today(), daily: true, level: s.level || "medium", v: {} };
      var g = P.sudoku(s.seed, s.level), fields = [], note = el("p", "", { role: "status" });
      var level = el("select", null, { "aria-label": "Difficulty" });
      ["easy", "medium", "hard"].forEach(function (l) { level.appendChild(el("option", l[0].toUpperCase() + l.slice(1), { value: l, selected: l === s.level })); });
      level.onchange = function () { keep("sudoku", { seed: today(), daily: true, level: level.value, v: {} }); open("sudoku"); };
      box.appendChild(el("label", "Difficulty ", {}, level));
      box.appendChild(table(9, 9, "g-sudoku", function (td, x, y) {
        var n = y * 9 + x;
        if (g.puzzle[n]) { td.textContent = g.puzzle[n]; td.className = "given"; return; }
        var i = el("input", null, { value: s.v[n] || "", inputMode: "numeric", autocomplete: "off", "aria-label": "Row " + (y + 1) + ", column " + (x + 1) });
        i.oninput = function () { i.value = i.value.replace(/[^1-9]/g, "").slice(-1); s.v[n] = i.value; td.classList.remove("wrong"); keep("sudoku", s); if (fields.every(function (f) { return +f.i.value === g.answer[f.n]; })) note.textContent = "Solved. Well done!"; };
        i.onkeydown = function (e) {
          var d = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -9, ArrowDown: 9 }[e.key], to = n; if (!d) return;
          do to += d; while (to >= 0 && to < 81 && g.puzzle[to]); fields.forEach(function (f) { if (f.n === to) f.i.focus(); }); e.preventDefault();
        };
        i.onfocus = function () { i.select(); };
        fields.push({ i: i, n: n }); td.appendChild(i);
      }));
      box.appendChild(note);
      box.appendChild(el("p", null, {}, btn("Check", function () { var bad = 0; fields.forEach(function (f) { var w = f.i.value && +f.i.value !== g.answer[f.n]; f.i.parentNode.classList.toggle("wrong", !!w); if (w) bad++; }); note.textContent = bad ? bad + " wrong so far." : "Nothing wrong so far."; }),
        btn("Another one", function () { keep("sudoku", { seed: String(Math.random()), level: s.level, v: {} }); open("sudoku"); })));
    }],

    mines: ["Mines", function (box) {
      var W = 9, H = 11, N = 14, mines = null, open1 = {}, flags = {}, over = false, flagging = false, cells = {}, note = el("p", "", { role: "status" });
      function near(x, y, fn) { for (var a = -1; a < 2; a++) for (var b = -1; b < 2; b++) if ((a || b) && cells[(x + a) + "," + (y + b)]) fn(x + a, y + b); }
      function count(x, y) { var n = 0; near(x, y, function (a, b) { if (mines[a + "," + b]) n++; }); return n; }
      function lay(x, y) { mines = {}; var n = 0; while (n < N) { var a = Math.floor(Math.random() * W), b = Math.floor(Math.random() * H), k = a + "," + b; if (mines[k] || (Math.abs(a - x) < 2 && Math.abs(b - y) < 2)) continue; mines[k] = 1; n++; } }
      function reveal(x, y) { var todo = [[x, y]]; while (todo.length) { var p = todo.pop(), k = p[0] + "," + p[1]; if (open1[k] || flags[k]) continue; open1[k] = 1; if (!count(p[0], p[1])) near(p[0], p[1], function (a, b) { todo.push([a, b]); }); } }
      function draw() {
        for (var k in cells) { var p = k.split(","), c = cells[k], n = open1[k] ? count(+p[0], +p[1]) : 0, t = open1[k] ? (n || "") : over && mines && mines[k] ? "✹" : flags[k] ? "⚑" : ""; c.textContent = t; c.parentNode.className = open1[k] ? "" : "shut"; c.setAttribute("aria-label", "Row " + (+p[1] + 1) + ", column " + (+p[0] + 1) + ", " + (open1[k] ? n + " near" : flags[k] ? "flagged" : "closed")); }
        if (!over) note.textContent = N - Object.keys(flags).length + " left to find.";
      }
      function act(x, y, flag) {
        var k = x + "," + y; if (over || open1[k]) return;
        if (flag) { if (flags[k]) delete flags[k]; else flags[k] = 1; draw(); return; }
        if (flags[k]) return; if (!mines) lay(x, y);
        if (mines[k]) { over = true; draw(); note.textContent = "That was a mine. Try again."; return; }
        reveal(x, y); if (Object.keys(open1).length === W * H - N) { over = true; draw(); note.textContent = "All clear. You found every one."; return; } draw();
      }
      box.appendChild(el("p", "Open every square without a mine. A number says how many of the squares around it hold one."));
      var mode = btn("Place flags", function () { flagging = !flagging; mode.setAttribute("aria-pressed", flagging); mode.textContent = flagging ? "Open squares" : "Place flags"; });
      box.appendChild(note);
      box.appendChild(table(H, W, "g-mines", function (td, x, y) { var b = btn("", function () { act(x, y, flagging); }); b.oncontextmenu = function (e) { e.preventDefault(); act(x, y, true); }; cells[x + "," + y] = b; td.appendChild(b); }));
      box.appendChild(el("p", null, {}, mode, btn("New game", function () { open("mines"); }))); draw();
    }],

    tictactoe: ["Tic-tac-toe", function (box) { versus(box, "tictactoe", 3, 3, 3, false); }],
    four: ["Four in a row", function (box) { versus(box, "four", 7, 6, 4, true); }]
  };

  // Both board games: a grid, a length to reach, and pieces that may fall.
  function versus(box, name, W, H, LEN, falls) {
    var b = [], turn = 1, over = false, last = -1, solo = load(name + "solo", { on: true }).on, cells = [], note = el("p", "", { role: "status" }), SIGN = falls ? ["", "●", "○"] : ["", "✕", "○"], i;
    for (i = 0; i < W * H; i++) b.push(0);
    var lines = [];
    for (var y = 0; y < H; y++) for (var x = 0; x < W; x++) [[1, 0], [0, 1], [1, 1], [1, -1]].forEach(function (d) { var ex = x + d[0] * (LEN - 1), ey = y + d[1] * (LEN - 1); if (ex < W && ey >= 0 && ey < H) { var l = []; for (var k = 0; k < LEN; k++) l.push((y + d[1] * k) * W + x + d[0] * k); lines.push(l); } });
    function winner() { for (var i = 0; i < lines.length; i++) { var l = lines[i], p = b[l[0]]; if (p && l.every(function (c) { return b[c] === p; })) return p; } return 0; }
    function moves() { var m = [], i; if (falls) { [3, 2, 4, 1, 5, 0, 6].forEach(function (x) { for (var y = H - 1; y >= 0; y--) if (!b[y * W + x]) { m.push(y * W + x); break; } }); } else for (i = 0; i < b.length; i++) if (!b[i]) m.push(i); return m; }
    function value() { var v = 0; lines.forEach(function (l) { var me = 0, you = 0; l.forEach(function (c) { if (b[c] === 2) me++; else if (b[c]) you++; }); if (!you) v += me * me * me; else if (!me) v -= you * you * you; }); return v; }
    function look(p, depth, lo, hi) {
      var w = winner(); if (w) return (w === 2 ? 1 : -1) * (10000 + depth);
      var m = moves(); if (!m.length) return 0; if (!depth) return value();
      for (var i = 0; i < m.length; i++) { b[m[i]] = p; var v = look(3 - p, depth - 1, lo, hi); b[m[i]] = 0; if (p === 2) lo = Math.max(lo, v); else hi = Math.min(hi, v); if (lo >= hi) break; }
      return p === 2 ? lo : hi;
    }
    function think() { var best = -1e9, pick = []; moves().forEach(function (m) { b[m] = 2; var v = look(1, falls ? 4 : 9, -1e9, 1e9); b[m] = 0; if (v > best) { best = v; pick = [m]; } else if (v === best) pick.push(m); }); play(pick[falls ? 0 : Math.floor(Math.random() * pick.length)]); }
    function draw() {
      b.forEach(function (p, i) { cells[i].textContent = SIGN[p]; cells[i].parentNode.classList.toggle("last", i === last); cells[i].setAttribute("aria-label", "Row " + (Math.floor(i / W) + 1) + ", column " + (i % W + 1) + ", " + (p ? SIGN[p] : "empty")); });
      var w = winner(); over = !!w || !moves().length;
      note.textContent = w ? (solo ? (w === 1 ? "You won!" : "The computer won.") : SIGN[w] + " won!") : over ? "A draw." : solo ? "Your turn, you are " + SIGN[1] + "." : "Turn: " + SIGN[turn];
    }
    function play(i) { b[i] = turn; last = i; turn = 3 - turn; draw(); }
    function tap(i) { if (over || (solo && turn === 2)) return; if (falls) { i = moves().filter(function (m) { return m % W === i % W; })[0]; if (i === undefined) return; } else if (b[i]) return; play(i); if (solo && !over) { note.textContent = "Thinking…"; setTimeout(think, 200); } }
    box.appendChild(el("p", "Get " + (LEN === 3 ? "three" : "four") + " in a row, in any direction."));
    box.appendChild(note);
    box.appendChild(table(H, W, falls ? "g-four" : "g-big", function (td, x, y) { var c = btn("", function () { tap(y * W + x); }); cells[y * W + x] = c; td.appendChild(c); }));
    box.appendChild(el("p", null, {}, btn("New game", function () { open(name); }), btn(solo ? "Play with a friend instead" : "Play the computer instead", function () { keep(name + "solo", { on: !solo }); open(name); }))); draw();
  }

  var tabs = el("div", null, { className: "game-tabs" }), stage = el("section");
  root.textContent = ""; root.appendChild(tabs); root.appendChild(stage);
  document.addEventListener("keydown", function (e) { if (keys && !e.ctrlKey && !e.metaKey && !e.altKey && !/^(INPUT|TEXTAREA|SELECT|BUTTON)$/.test(e.target.tagName)) keys(e.key); });
  function open(id) {
    keys = null; stage.textContent = ""; tabs.textContent = "";
    Object.keys(GAMES).forEach(function (k) { tabs.appendChild(btn(GAMES[k][0], function () { open(k); }, { "aria-pressed": String(k === id) })); });
    stage.appendChild(el("h2", GAMES[id][0])); GAMES[id][1](stage); keep("last", id);
    try { history.replaceState(null, "", "#" + id); } catch (e) {}
  }
  window.addEventListener("hashchange", function () { if (GAMES[location.hash.slice(1)]) open(location.hash.slice(1)); });
  var want = location.hash.slice(1); open(GAMES[want] ? want : GAMES[load("last", "word")] ? load("last", "word") : "word");
})();
