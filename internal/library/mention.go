package library

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Finder says where the page is about someone who is mentioned, as in "ann" or
// "ann@cedar-hollow". Whoever it does not know stays plain text.
type Finder func(handle string) string

var (
	finderKey = parser.NewContextKey()
	mentioned = regexp.MustCompile(`(?i)^@([a-z0-9][a-z0-9._-]*)(@[a-z0-9][a-z0-9-]*)?`)
)

type mentions struct{}

// mention stands in the text until all links are known, since a link that has
// another inside is none.
type mention struct {
	ast.BaseInline
	to string
}

var kindMention = ast.NewNodeKind("Mention")

func (*mention) Kind() ast.NodeKind           { return kindMention }
func (m *mention) Dump(src []byte, level int) { ast.DumpHelper(m, src, level, nil, nil) }

func (mentions) Trigger() []byte { return []byte{'@'} }

func (mentions) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	find, _ := pc.Get(finderKey).(Finder)
	if find == nil {
		return nil
	}
	// In an address such as ann@example.org it is something else.
	if c := block.PrecendingCharacter(); c > 127 || c >= '0' && c <= '9' || c|32 >= 'a' && c|32 <= 'z' || strings.ContainsRune("_@/.+-", c) {
		return nil
	}
	line, at := block.PeekLine()
	m := mentioned.FindSubmatch(line)
	if m == nil {
		return nil
	}
	// The end of a sentence is no part of a name.
	who := "@" + string(m[1])
	if len(m[2]) == 0 {
		who = strings.TrimRight(who, "._-")
	} else {
		who = strings.TrimRight(who+string(m[2]), "-")
	}
	to := find(strings.ToLower(who[1:]))
	if to == "" {
		return nil
	}
	l := &mention{to: to}
	l.AppendChild(l, ast.NewTextSegment(at.WithStop(at.Start+len(who))))
	block.Advance(len(who))
	return l
}
