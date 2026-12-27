package web

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
)

// TestNames finds names that are declared twice in one function. The second
// one silently takes the place of the first, which once stopped every page that
// shows progress from updating.
func TestNames(t *testing.T) {
	files, _ := filepath.Glob("static/*.js")
	more, _ := filepath.Glob("../plugins/*/*.js")
	if len(files) == 0 || len(more) == 0 {
		t.Fatal("no scripts")
	}
	for _, f := range append(files, more...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range twice(t, f, string(b)) {
			t.Error(s)
		}
	}
	if l := twice(t, "a.js", "var a = 1; (function () { var a = 2; for (var i = 0; ;) { var i = 1; } })(); function a() {}"); len(l) != 2 {
		t.Error("the check itself fails:", l)
	}
}

func twice(t *testing.T, name, src string) (out []string) {
	prog, err := parser.ParseFile(nil, name, src, 0)
	if err != nil {
		t.Fatal(name, err)
	}
	note := func(in map[string]bool, e any) {
		id, ok := e.(*ast.Identifier)
		if !ok || id == nil {
			return
		}
		n := id.Name.String()
		if in[n] {
			out = append(out, filepath.Base(name)+" line "+strconv.Itoa(1+strings.Count(src[:int(id.Idx)-1], "\n"))+": "+n+" is declared again in the same function")
		}
		in[n] = true
	}
	seen := map[uintptr]bool{}
	var walk func(v reflect.Value, in map[string]bool)
	walk = func(v reflect.Value, in map[string]bool) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem(), in)
			}
			return
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i), in)
			}
			return
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			switch n := v.Interface().(type) {
			case *file.File:
				return
			case *ast.FunctionDeclaration:
				note(in, n.Function.Name)
			case *ast.FunctionLiteral:
				in = map[string]bool{}
				for _, p := range n.ParameterList.List {
					note(in, p.Target)
				}
			case *ast.VariableStatement:
				for _, b := range n.List {
					note(in, b.Target)
				}
			case *ast.ForLoopInitializerVarDeclList:
				for _, b := range n.List {
					note(in, b.Target)
				}
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() && f.Name != "DeclarationList" && f.Name != "File" {
				walk(v.Field(i), in)
			}
		}
	}
	walk(reflect.ValueOf(prog), map[string]bool{})
	return
}

// Without this a finger on the map scrolls the page instead.
func TestMapTouch(t *testing.T) {
	for _, f := range []string{"style", "eink"} {
		b, err := os.ReadFile("static/" + f + ".css")
		if err != nil {
			t.Fatal(err)
		}
		_, rule, _ := strings.Cut(string(b), ".map canvas{")
		if rule, _, _ = strings.Cut(rule, "}"); !strings.Contains(rule, "touch-action:none") {
			t.Error(f, "does not leave touches to the map:", rule)
		}
	}
}
