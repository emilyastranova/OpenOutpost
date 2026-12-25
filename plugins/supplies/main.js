// Example plugin: a shared stock list. It shows pages, forms, storage, JSON
// for other devices, and adding results to the site's search.

function items() { return outpost.storage.get("items", []); }

function row(i) {
  var e = outpost.escape;
  return "<tr><td>" + e(i.name) + "</td><td>" + e(String(i.count) + " " + i.unit) + "</td><td>" +
    '<form method="post"><input type="hidden" name="name" value="' + e(i.name) + '">' +
    '<button name="change" value="-1" aria-label="One less ' + e(i.name) + '">−</button> ' +
    '<button name="change" value="1" aria-label="One more ' + e(i.name) + '">+</button></form></td></tr>';
}

outpost.page("/", { title: "Supplies", nav: true }, function (req) {
  var list = items(), error = "";

  if (req.method === "POST") {
    var name = (req.form.name || "").trim().slice(0, 60);
    var found = list.filter(function (i) { return i.name.toLowerCase() === name.toLowerCase(); })[0];
    if (req.form.change && found) {
      found.count = Math.max(0, found.count + (req.form.change === "1" ? 1 : -1));
    } else if (!name) {
      error = "Give the item a name.";
    } else {
      var count = Math.max(0, Math.min(1000000, parseInt(req.form.count, 10) || 0));
      var unit = (req.form.unit || "").trim().slice(0, 20);
      if (found) { found.count = count; found.unit = unit || found.unit; }
      else if (list.length < 500) list.push({ name: name, count: count, unit: unit });
      else error = "The list is full.";
    }
    if (!error) {
      list.sort(function (a, b) { return a.name.localeCompare(b.name); });
      outpost.storage.set("items", list);
      return { redirect: "/" };
    }
  }

  return "<h1>Supplies</h1>" +
    (list.length ? "<table><thead><tr><th>Item</th><th>Count</th><th>Change</th></tr></thead><tbody>" + list.map(row).join("") + "</tbody></table>"
                 : "<p>Nothing listed yet.</p>") +
    "<h2>Add an item or set its count</h2>" +
    (error ? '<p class="error" role="alert">' + error + "</p>" : "") +
    '<form method="post" class="form"><label>Item<input name="name" maxlength="60" required></label>' +
    '<label>Count<input name="count" type="number" min="0" value="1"></label>' +
    '<label>Unit <span class="hint">optional, such as litres</span><input name="unit" maxlength="20"></label>' +
    "<button>Save item</button></form>";
});

// The same data for scripts and home-grown device apps: /x/supplies/list
outpost.page("/list", {}, function () { return { json: { items: items() } }; });

outpost.search.provide(function (query) {
  var q = query.toLowerCase();
  return items().filter(function (i) { return i.name.toLowerCase().indexOf(q) >= 0; })
    .map(function (i) { return { title: i.name, path: "/", snippet: i.count + " " + i.unit + " in stock" }; });
});
