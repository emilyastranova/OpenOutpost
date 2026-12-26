package library

import (
	"bytes"
	"strings"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"openoutpost/internal/clean"
)

var (
	md = goldmark.New(goldmark.WithExtensions(extension.GFM))
	// posted is for what people type into a box here.
	posted = goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(html.WithHardWraps()),
		goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(mentions{}, 500)), parser.WithASTTransformers(util.Prioritized(fitIn{}, 900))))
	manual = goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()))
	// Forms are cleaned away, so the boxes of a checklist become characters.
	boxes = strings.NewReplacer(`<input checked="" disabled="" type="checkbox"> `, "☑ ", `<input disabled="" type="checkbox"> `, "☐ ")
)

// Markdown converts Markdown to HTML. Raw HTML in the input is dropped.
func Markdown(s string) string { return convert(md, s) }

// Posted converts what a visitor wrote. A new line stays a new line, headings
// come below the title of the page, and pictures from elsewhere become links,
// since they would not load here.
func Posted(s string) string { return convert(posted, s) }

// PostedBy also links the people who are mentioned.
func PostedBy(s string, find Finder) string {
	c := parser.NewContext()
	c.Set(finderKey, find)
	return convert(posted, s, parser.WithContext(c))
}

// Manual converts the documentation, with headings that links can point to.
func Manual(s string) string { return convert(manual, s) }

func convert(m goldmark.Markdown, s string, o ...parser.ParseOption) string {
	var b bytes.Buffer
	if err := m.Convert([]byte(s), &b, o...); err != nil {
		return ""
	}
	return boxes.Replace(b.String())
}

type fitIn struct{}

func (fitIn) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	var away []*ast.Image
	var people []*mention
	ast.Walk(doc, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			switch n := n.(type) {
			case *ast.Heading:
				n.Level = min(n.Level+1, 6)
			case *mention:
				people = append(people, n)
			case *ast.Image:
				if d := string(n.Destination); !strings.HasPrefix(d, "/images/") && !strings.HasPrefix(d, "/files/") {
					away = append(away, n)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	for _, n := range people {
		p, name := n.Parent(), n.FirstChild()
		if within(n, ast.KindLink) {
			p.ReplaceChild(p, n, name)
			continue
		}
		l := ast.NewLink()
		l.Destination = []byte(n.to)
		l.AppendChild(l, name)
		p.ReplaceChild(p, n, l)
	}
	for _, n := range away {
		var with ast.Node = ast.NewTextBlock() // no link inside a link
		if !within(n, ast.KindLink) {
			l := ast.NewLink()
			l.Destination, l.Title, with = n.Destination, n.Title, l
		}
		for c := n.FirstChild(); c != nil; c = n.FirstChild() {
			with.AppendChild(with, c)
		}
		if with.FirstChild() == nil {
			with.AppendChild(with, ast.NewString([]byte("Picture")))
		}
		p := n.Parent()
		if with.Kind() == ast.KindLink {
			p.ReplaceChild(p, n, with)
			continue
		}
		for c := with.FirstChild(); c != nil; c = with.FirstChild() {
			p.InsertBefore(p, n, c)
		}
		p.RemoveChild(p, n)
	}
}

func within(n ast.Node, k ast.NodeKind) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == k {
			return true
		}
	}
	return false
}

// MarkdownHelp is a folded list of what can be typed and what it becomes.
var MarkdownHelp = sync.OnceValue(func() string {
	var b strings.Builder
	b.WriteString(`<details class="md-help"><summary>Formatting help</summary><table><tr><th>Type this</th><th>To get this</th></tr>`)
	for _, s := range []string{"**bold** and *italic*", "# Heading", "- first\n- second", "1. first\n2. second", "- [ ] to do\n- [x] done",
		"[link text](/board)", "> what someone said", "~~crossed out~~", "`exactly as typed`", "| Day | Open |\n| --- | --- |\n| Mon | 9 to 5 |"} {
		b.WriteString("<tr><td><pre>" + clean.Escape(s) + "</pre></td><td>" + clean.HTML(Posted(s), nil).HTML + "</td></tr>")
	}
	b.WriteString(`</table><p class="hint">This is Markdown. Leave an empty line between paragraphs. To mention someone, type @ and their username.</p></details>`)
	return b.String()
})
