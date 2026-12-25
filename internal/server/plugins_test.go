package server

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var secretCode = regexp.MustCompile(`class="code"[^>]*>([a-z0-9]{5}(?:-[a-z0-9]{5})+)<`)

func secret(t *testing.T, page string) string {
	t.Helper()
	m := secretCode.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no code was given", page)
	}
	return m[1]
}

func TestSupplies(t *testing.T) {
	x := start(t)
	x.login()
	x.form("/operator/plugin", "id", "supplies", "enable", "1")
	x.do("POST", "/operator/logout", "", "")
	type thing struct {
		ID, Name, Holder string
		Count            float64
		Ready            int
		Pledges          []struct{ Who string }
	}
	read := func() (d struct{ Items, Holders, Kits, Requests []thing }) {
		page := x.get("/x/supplies/list")
		if strings.Contains(page, `"code"`) {
			t.Error("codes are shown to everyone")
		}
		if err := json.Unmarshal([]byte(page), &d); err != nil {
			t.Fatal(err, page)
		}
		return
	}
	_, page := x.form("/x/supplies/holders", "name", "Clinic <b>", "kind", "Clinic")
	code := secret(t, page)
	clinic := read().Holders[0].ID

	// Stock needs the code of its holder.
	_, page = x.form("/x/supplies/", "name", "Bandages", "count", "9", "holder", clinic)
	has(t, page, "Enter the code for Clinic &lt;b&gt;")
	x.form("/x/supplies/", "name", "Bandages", "count", "9", "holder", clinic, "code", code)
	x.form("/x/supplies/", "name", "Water", "count", "100", "unit", "litres", "low", "20", "open", "1")
	x.form("/x/supplies/", "name", "Rice", "count", "10,5", "unit", "kg", "open", "1")
	d := read()
	if len(d.Items) != 3 || d.Items[1].Count != 10.5 {
		t.Fatalf("%+v", d.Items)
	}
	bandages, water := d.Items[0].ID, d.Items[2].ID
	x.form("/x/supplies/", "id", bandages, "change", "-1")
	x.form("/x/supplies/item?id="+bandages, "action", "move", "count", "3", "to", "", "code", "wrong")
	if read().Items[0].Count != 9 {
		t.Error("stock changed without its code")
	}
	_, page = x.form("/x/supplies/item?id="+bandages, "action", "move", "count", "3", "to", "", "code", code)
	shared := secret(t, page)
	for _, i := range read().Items {
		if i.Name == "Bandages" && i.Holder == "" {
			x.form("/x/supplies/item?id="+i.ID, "name", "Bandages", "count", "3", "open", "1", "code", shared)
		}
	}
	// Anyone may count open stock, but not rename or remove it.
	x.form("/x/supplies/item?id="+water, "name", "Beer", "count", "1")
	x.form("/x/supplies/item?id="+water, "action", "remove")
	x.form("/x/supplies/item?id="+water, "action", "count", "count", "100")
	if d = read(); len(d.Items) != 4 || d.Items[0].Count+d.Items[1].Count != 9 {
		t.Errorf("handing over lost something: %+v", d.Items)
	}

	// Packing kits uses stock, and what is missing can be asked for.
	_, page = x.form("/x/supplies/kits", "name", "Three days", "contents", "12 litres water\n- 2 kg of rice\nBandages", "ready", "0")
	kitCode := secret(t, page)
	d = read()
	if len(d.Kits) != 1 {
		t.Fatal(d)
	}
	kit := "/x/supplies/kit?id=" + d.Kits[0].ID
	has(t, x.get(kit), "Stock is enough for 5 more")
	x.form(kit, "action", "pack", "n", "2")
	if read().Kits[0].Ready != 0 {
		t.Error("a kit was packed without its code")
	}
	x.form(kit, "action", "pack", "n", "2", "code", kitCode)
	d = read()
	if d.Kits[0].Ready != 2 || d.Items[3].Count != 76 || d.Items[3].ID != water {
		t.Errorf("%+v", d)
	}
	_, page = x.form(kit, "action", "pack", "n", "2", "code", kitCode)
	has(t, page, "only enough for 1")
	x.form(kit, "action", "give", "n", "1", "to", "Ann", "code", kitCode)
	_, page = x.form(kit, "action", "ask", "n", "10", "code", kitCode)
	has(t, page, "Water", "44 litres", "Rice")

	// A request, a pledge, and closing it with the code.
	_, page = x.form("/x/supplies/requests", "item", "Insulin <i>", "count", "4", "when", "now", "who", "Bo", "contact", "555-0199")
	code = secret(t, page)
	d = read()
	r := "/x/supplies/request?id=" + d.Requests[len(d.Requests)-1].ID
	_, page = x.form(r, "action", "promise", "who", "Ann", "count", "3")
	has(t, page, "1 still needed", "Ann")
	has(t, x.get("/x/supplies/"), "Insulin &lt;i&gt;", "Needed today")
	has(t, x.get("/search?q=insulin"), "/x/supplies/request?id=")
	has(t, x.get("/export?what=x:supplies/&format=txt"), "Insulin")
	_, page = x.form(r, "action", "close", "code", "wrong")
	has(t, page, "does not belong")
	x.form(r, "action", "close", "code", code)
	if strings.Contains(x.get("/x/supplies/requests"), "Insulin") {
		t.Error("a closed request is still listed")
	}
	has(t, x.get("/x/supplies/log"), "handed out to Ann", "promised 3 of Insulin")
}

func TestOldSupplies(t *testing.T) {
	x := start(t)
	if err := x.s.demoData("supplies", "items", []map[string]any{{"name": "Nails", "count": 7, "unit": "boxes"}}); err != nil {
		t.Fatal(err)
	}
	x.login()
	x.form("/operator/plugin", "id", "supplies", "enable", "1")
	has(t, x.get("/x/supplies/"), "Nails", "7 boxes", "Shared")
	_, page := x.form("/x/supplies/", "name", "Nails", "change", "1")
	has(t, page, "8 boxes")
}

func TestMarket(t *testing.T) {
	x := start(t)
	x.login()
	x.form("/operator/plugin", "id", "market", "enable", "1")
	x.do("POST", "/operator/logout", "", "")
	_, page := x.form("/x/market/add", "kind", "sell", "title", "Old chainsaw <b>", "swap", "honey", "contact", "555-0199", "days", "7")
	code := secret(t, page)
	_, page = x.form("/x/market/add", "kind", "want", "title", "Chainsaws", "contact", "555-0198")
	has(t, page, "This might fit", "Old chainsaw &lt;b&gt;")
	has(t, x.get("/x/market/?kind=want"), "555-0198")
	has(t, x.get("/search?q=chainsaw"), "/x/market/listing?id=")
	var d struct{ Listings []struct{ ID, Code string } }
	json.Unmarshal([]byte(x.get("/x/market/list")), &d)
	if len(d.Listings) != 2 || d.Listings[0].Code != "" {
		t.Fatalf("%+v", d)
	}
	at := "/x/market/listing?id=" + d.Listings[0].ID
	_, page = x.form(at, "title", "Mine now", "contact", "x", "code", "nope")
	has(t, page, "does not belong")
	x.form(at, "title", "Chainsaw", "contact", "555-0199", "code", code, "days", "keep", "state", "done", "kind", "sell")
	if strings.Contains(x.get("/x/market/"), "555-0199") {
		t.Error("something already sold is still listed")
	}
}

func TestGames(t *testing.T) {
	x := start(t)
	x.login()
	x.form("/operator/plugin", "id", "games", "enable", "1")
	has(t, x.get("/x/games/"), "/x/games/assets/games.js")
	has(t, x.get("/x/games/assets/puzzles.js"), "function sudoku")
	has(t, x.get("/x/games/print"), "Crossword", "Across", "Sudoku, hard", "Answers")
	has(t, x.get("/export?what=x:games/&format=txt"), "Crossword")
	r, page := x.do("GET", "/x/games/file", "", "")
	if !strings.Contains(r.Header.Get("Content-Disposition"), "games.html") || strings.Contains(page, "src=") {
		t.Error("the single file is not complete", r.Header)
	}
}
