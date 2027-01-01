package server

import (
	"encoding/json"
	"strings"
	"testing"

	"openoutpost/internal/store"
)

func (x *site) page(title string) string {
	x.t.Helper()
	for _, p := range x.s.communityPages() {
		if p.Title == title {
			return p.Root()
		}
	}
	x.t.Fatal("no page called ", title)
	return ""
}

func TestCollections(t *testing.T) {
	x := start(t)
	anna, bo, cy, guest := x.join("Anna"), x.join("Bo"), x.join("Cy"), x.visitor()
	lib := guest.get("/library")
	_, lib, _ = strings.Cut(lib, "<main") // the menu has headings too
	has(t, lib, "Write a page", "Start a collection")
	if strings.Index(lib, "Write a page") > strings.Index(lib, `class="ways"`) {
		t.Error("Write a page is below the lists")
	}
	anna.form("/community", "collection", "1", "title", "Anna's Recipes", "adding", "everyone") // no text needed
	col := x.page("Anna's Recipes")
	has(t, guest.get("/community/"+col), "Nothing in it yet", "/community/new?in="+col)
	hasNot(t, guest.get("/community/"+col), "Choose what is in it", "/delete/")
	has(t, guest.get("/community/new?in="+col), `value="`+col+`" selected`)

	guest.form("/community", "title", "Soup", "body", "Potatoes", "parent", col)
	bo.form("/community", "title", "Bread", "body", "Flour", "parent", col)
	bo.form("/community", "title", "Bicycles", "body", "Chains", "parent", "none")
	soup, bread := x.page("Soup"), x.page("Bread")
	page := guest.get("/community/" + col)
	has(t, page, "2 pages", "Soup", "Bread")
	hasNot(t, page, "Bicycles")
	has(t, guest.get("/community/"+soup), "In the collection", "Anna&#39;s Recipes")
	lib = guest.get("/library")
	has(t, lib, "Collections", "2 pages, started by Anna", "Bicycles")
	hasNot(t, lib, "Soup")
	has(t, guest.get("/search?q=potatoes"), "Soup")
	book := guest.get("/export?what=page:" + col + "&format=txt")
	has(t, book, "Potatoes", "Flour")
	hasNot(t, book, "Chains")
	var got struct {
		Category string
		Pages    []string
	}
	json.Unmarshal([]byte(guest.get("/api/v1/posts/"+col)), &got)
	if got.Category != "collection" || len(got.Pages) != 2 {
		t.Errorf("%+v", got)
	}

	// Changing a page without naming a collection leaves it where it is.
	bo.post(map[string]string{"kind": "page", "replaces": bread, "title": "Bread", "body": "Flour and salt"})
	has(t, guest.get("/community/"+col), "2 pages")

	// Anna takes one out. Others cannot, not even whoever wrote a page in it.
	for _, v := range []*site{bo, guest} {
		if st, _ := v.form("/community/"+col+"/pages", "page", soup, "do", "out"); st != 403 {
			t.Error("someone else took a page out:", st)
		}
	}
	_, page = anna.form("/community/"+col+"/pages", "page", soup, "do", "out")
	has(t, page, "1 page<", "Soup, taken out")
	hasNot(t, guest.get("/community/"+col), "Soup")
	has(t, guest.get("/library"), "Soup")
	hasNot(t, guest.get("/community/"+soup), "In the collection")
	has(t, guest.get("/history/"+col), "Took out “Soup”.")
	anna.form("/community", "collection", "1", "replaces", col, "title", "Anna's Recipes", "body", "Say how many it feeds", "adding", "helpers")
	hasNot(t, guest.get("/community/"+col), "Soup") // an edit does not undo it
	anna.form("/community/"+col+"/pages", "page", soup, "do", "in")
	has(t, guest.get("/community/"+col), "Soup")

	// It is closed now, except for helpers. Pages already in it can still change.
	hasNot(t, bo.get("/community/new"), "Anna&#39;s Recipes")
	if st, _ := bo.post(map[string]string{"kind": "page", "title": "Pie", "body": "Apples", "parent": col}); st != 400 {
		t.Error("added to a closed collection:", st)
	}
	if st, _ := bo.post(map[string]string{"kind": "page", "replaces": bread, "title": "Bread", "body": "Rye", "parent": col}); st != 201 {
		t.Error("could not change a page in a closed collection:", st)
	}
	anna.form("/own", "thing", col, "do", "share", "helpers", "cy")
	if st, _ := cy.post(map[string]string{"kind": "page", "title": "Pie", "body": "Apples", "parent": col}); st != 201 {
		t.Error("a helper could not add:", st)
	}
	if st, _ := bo.post(map[string]string{"kind": "collection", "replaces": col, "title": "Bo's Recipes"}); st != 400 {
		t.Error("someone else renamed it:", st)
	}
	if st, _ := bo.post(map[string]string{"kind": "page", "title": "Odd", "body": "x", "parent": bread}); st != 400 {
		t.Error("a page was put in a page:", st)
	}

	// Deleting the collection keeps the pages.
	has(t, anna.get("/delete/"+col), "Delete this collection?", "Everything in it stays")
	anna.form("/own", "thing", col, "do", "remove", "sure", "1")
	lib = guest.get("/library")
	has(t, lib, "Soup", "Bread", "Pie")
	hasNot(t, lib, "Anna&#39;s Recipes")
}

func TestCollectionsTravel(t *testing.T) {
	a, b := start(t).named("Alder"), start(t).named("Birch")
	b.trust(a)
	a.trust(b)
	anna := a.join("Anna")
	anna.form("/community", "collection", "1", "title", "Recipes")
	col := a.page("Recipes")
	anna.form("/community", "title", "Soup", "body", "Potatoes", "parent", col)
	b.drop(a.parcel(""))
	b.visitor().form("/community", "title", "Bread", "body", "Flour", "parent", col) // added from afar
	a.drop(b.parcel(""))
	for _, x := range []*site{a, b} {
		has(t, x.get("/community/"+col), "2 pages", "Soup", "Bread")
	}
	anna.form("/community/"+col+"/pages", "page", a.page("Bread"), "do", "out")
	b.drop(a.parcel(""))
	page := b.get("/community/" + col)
	has(t, page, "1 page<")
	hasNot(t, page, "Bread")
	// Birch cannot take pages out of a collection from Alder.
	if st, _ := b.visitor().form("/community/"+col+"/pages", "page", b.page("Soup"), "do", "out"); st != 403 {
		t.Error(st)
	}
	r := store.Record{Kind: store.Page, ID: col, Time: 1, Without: []string{"<b>"}}
	if a.s.unfit(r, &[]string{}) == nil {
		t.Error("took in a collection with a bad ID in it")
	}
}
