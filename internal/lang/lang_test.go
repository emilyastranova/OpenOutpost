package lang

import (
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func es() *Language {
	return &Language{Code: "es", Name: "Español", Texts: map[string]string{
		"Save": "Guardar", "Other": "Otro", "Read {1}the guide{2} first.": "Primero lee {1}la guía{2}.", "reply|replies": "respuesta|respuestas",
		"{1} is not here": "Aquí no está {1}", "use at least 8 characters": "usa al menos 8 caracteres", "Not posted:": "No se publicó:", "Your name": "Tu nombre",
		"{1} by {2}": "{2} hizo {1}",
	}}
}

func TestMarkup(t *testing.T) {
	l := es()
	for in, want := range map[string]string{
		`<p>Read <a href="/x">the guide</a> first.</p>`:   `<p>Primero lee <a href="/x">la guía</a>.</p>`,
		`<button title="Save"> Save </button>`:            `<button title="Guardar"> Guardar </button>`,
		`" class="on">Save</a> `:                          `" class="on">Guardar</a> `,
		`<a href="`:                                       `<a href="`,
		`</p><strong>Save</strong><p class="x" title="Sa`: `</p><strong>Guardar</strong><p class="x" title="Sa`,
		`<script>var Save = "Save";</script>Save`:         `<script>var Save = "Save";</script>Guardar`,
		`Something new`:                                   `Something new`,
	} {
		if got := Markup(in, l.find); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	src := `<p title="{{.Title}}">{{if .X}}Save{{else}}{{.Title}} by <b>{{.Who}}</b>{{end}} {{count .N "reply" "replies"}}</p>{{template "x" args "Your name" "Save"}}{{if eq .Kind "Save"}}{{end}}`
	want := `<p title="{{.Title}}">{{if .X}}Guardar{{else}}{{.Title}} by <b>{{.Who}}</b>{{end}} {{count .N "respuesta" "respuestas"}}</p>{{template "x" args "Tu nombre" "Guardar"}}`
	if got := Template(src, l.find); !strings.HasPrefix(got, want) {
		t.Errorf("template:\n%s", got)
	}
}

func TestText(t *testing.T) {
	l := es()
	for in, want := range map[string]string{
		"Save": "Guardar", "Bob is not here": "Aquí no está Bob", "Use at least 8 characters.": "Usa al menos 8 caracteres.", "Hello": "Hello", "": "",
	} {
		if got := l.Text(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	var none *Language
	if none.Text("Save") != "Save" || none.HTML("<b>Save</b>") != "<b>Save</b>" || none.Count("2", "reply", "replies") != "2 replies" || l.Count("1", "reply", "replies") != "1 respuesta" {
		t.Error("English, or counting")
	}
}

func TestScripts(t *testing.T) {
	src := `"use strict"; var CATS = ["Other"]; var o = {Save: "Save"}; function f(x) { if (x === "Save") return "Save"; var c = "Other"; return c + ' <b title="Save">Not posted: ' + x + "</b>" + o["Save"]; }`
	got, err := Script("a.js", src, es().find)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{`{Save: "Guardar"}`, `x === "Save") return "Guardar"`, `o["Save"]`, "No se publicó: "} {
		if !strings.Contains(got, x) {
			t.Errorf("no %s in %s", x, got)
		}
	}
	page := `outpost.page("/", { title: "Save" }, function () { return "Save"; });`
	if got, err := Plugin("p.js", page); err != nil || got != `outpost.page("/", { title: "Save" }, function () { return outpost.t("Save"); });` {
		t.Error("the title of a page kept its text from being translated:", got, err)
	}
	code := `b.className = "x" + (a ? " Save" : ""); hex(sha256(bytes("Save " + x))); doc.createEvent("Save"); doc.querySelector("a b, Save");`
	if got, err := Script("b.js", code, es().find); err != nil || got != code {
		t.Error("changed words for the program:", got, err)
	}

	// In a plugin, what it may store stays as it is.
	got, err = Plugin("a.js", src)
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	o := vm.NewObject()
	o.Set("t", es().HTML)
	vm.Set("outpost", o)
	v, err := vm.RunString(got + `; CATS[0] + "|" + f("<i>Save</i>")`)
	if err != nil || v.String() != `Other|Other <b title="Guardar">No se publicó: <i>Save</i></b>Save` {
		t.Error(v, err)
	}
}

func TestPick(t *testing.T) {
	have := []*Language{{Code: "es"}, {Code: "pt-BR"}}
	for accept, want := range map[string]string{
		"es-MX,es;q=0.9,en;q=0.8": "es", "en-US,es;q=0.5": "", "fr,pt;q=0.8,en;q=0.5": "pt-BR", "": "", "de": "", "en;q=0.1,es;q=0.9": "es", ";;,=q": "",
	} {
		got := ""
		if l := Pick(have, accept); l != nil {
			got = l.Code
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", accept, got, want)
		}
	}
}

func TestRead(t *testing.T) {
	for _, bad := range []string{`{"texts":{}}`, `{"name":"X","texts":{"{1} a":"a"}}`, `{"name":"X","texts":{"Save":"<b>x"}}`, `{"name":"X","texts":{"a|b":"c"}}`, `{"name":"X","texts":{},"Save":"Guardar"}`, `{`} {
		if _, err := Read("es.json", []byte(bad)); err == nil {
			t.Error("took", bad)
		}
	}
	if _, err := Read("../x.json", []byte(`{"name":"X"}`)); err == nil {
		t.Log("only the base name counts")
	}
}
