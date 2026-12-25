// Games. The puzzles are made in the browser. This part serves the page, a
// single file to take away, and a sheet to print for people without a screen.

var Puzzles = new Function(outpost.asset("puzzles.js") + "\nreturn Puzzles;")();
var e = outpost.escape, sheets = {};
function asset(n) { return outpost.url("/assets/" + n); }
function today() { return new Date().toISOString().slice(0, 10); }

outpost.page("/", { title: "Games", nav: true, offline: true }, function (req) {
  if (req.download) return sheet(today());
  return '<link rel="stylesheet" href="' + asset("games.css") + '"><h1>Games</h1><div id="games"><p>These need scripts to play. The <a href="' + e(outpost.url("/print")) + '">puzzle sheet</a> works without them, on screen or on paper.</p></div>' +
    '<p><a href="' + e(outpost.url("/file")) + '" download>Save all games as one file</a>, which opens in any browser. <a href="' + e(outpost.url("/print")) + '">Puzzle sheet to print</a></p>' +
    '<script src="' + asset("puzzles.js") + '" defer></script><script src="' + asset("games.js") + '" defer></script>';
});

outpost.page("/file", {}, function () {
  return { download: "games.html", text: '<!DOCTYPE html>\n<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Games</title>\n<style>:root{color-scheme:light dark}body{font:1.05rem/1.5 system-ui,sans-serif;max-width:44rem;margin:0 auto;padding:1rem}button,select{font:inherit;padding:.5rem .8rem;border:1px solid #888;border-radius:.3rem;background:transparent;color:inherit;margin-right:.3rem}\n' +
    outpost.asset("games.css") + "</style></head><body><h1>Games</h1><div id=\"games\"><p>These need scripts to play.</p></div>\n<script>" + outpost.asset("puzzles.js") + "\nwindow.Puzzles = Puzzles;</script>\n<script>" + outpost.asset("games.js") + "</script></body></html>\n" };
});

function sheet(day) {
  if (sheets.day === day) return sheets.html;
  var c = Puzzles.crossword(day), html = "<h1>Puzzles for " + day + "</h1><h2>Crossword</h2>", x, y;
  html += '<table class="g-board g-cross">';
  for (y = 0; y < c.h; y++) { html += "<tr>"; for (x = 0; x < c.w; x++) { var k = c.cells[x + "," + y]; html += k ? "<td>" + (k.n ? "<small>" + k.n + "</small>" : "") + "&nbsp;</td>" : '<td class="wall"></td>'; } html += "</tr>"; }
  html += "</table>";
  [false, true].forEach(function (d) { html += "<h3>" + (d ? "Down" : "Across") + "</h3><p>" + c.words.filter(function (w) { return w.down === d; }).map(function (w) { return "<strong>" + w.n + "</strong> " + e(w.clue) + " (" + w.word.length + ")"; }).join("<br>") + "</p>"; });
  var answers = [];
  ["easy", "hard"].forEach(function (l) {
    var s = Puzzles.sudoku(day, l), rows = "", a = [];
    for (y = 0; y < 9; y++) { rows += "<tr>"; for (x = 0; x < 9; x++) rows += "<td>" + (s.puzzle[y * 9 + x] || "&nbsp;") + "</td>"; rows += "</tr>"; a.push(s.answer.slice(y * 9, y * 9 + 9).join("")); }
    html += "<h2>Sudoku, " + l + '</h2><table class="g-board g-sudoku">' + rows + "</table>"; answers.push("Sudoku, " + l + ": " + a.join(" "));
  });
  html += "<h2>Answers</h2><p>" + c.words.map(function (w) { return w.n + (w.down ? " down " : " across ") + w.word.toLowerCase(); }).join(", ") + "</p><p>" + answers.join("<br>") + "</p>";
  sheets = { day: day, html: html };
  return html;
}
outpost.page("/print", { title: "Puzzle sheet" }, function () { return '<link rel="stylesheet" href="' + asset("games.css") + '">' + sheet(today()); });
