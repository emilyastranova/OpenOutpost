package diff

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

func show(l []Part) string {
	var b strings.Builder
	for _, p := range l {
		switch p.Op {
		case '+':
			b.WriteString("[+" + p.Text + "]")
		case '-':
			b.WriteString("[-" + p.Text + "]")
		default:
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func TestWords(t *testing.T) {
	for _, x := range [][3]string{
		{"", "", ""},
		{"same", "same", "same"},
		{"", "new", "[+new]"},
		{"old", "", "[-old]"},
		{"Closed until Sunday.", "Closed until Monday.", "Closed until [-Sunday][+Monday]."},
		{"a\nb\nc", "a\nx\nc", "a\n[-b][+x]\nc"},
		{"Bring boots", "Bring warm boots", "Bring [+warm ]boots"},
		{"grün 🌲 tree", "grün 🌳 tree", "grün [-🌲][+🌳] tree"},
	} {
		if got := show(Words(x[0], x[1])); got != x[2] {
			t.Errorf("%q to %q: %q, want %q", x[0], x[1], got, x[2])
		}
	}
	long := strings.Repeat("word ", 400)
	if got := show(Words(long+"old", long+"new")); len(got) > 200 || !strings.Contains(got, "…") || !strings.HasSuffix(got, "[-old][+new]") {
		t.Error(got)
	}
}

// Whatever the texts are, the parts must add up to both of them.
func TestAddsUp(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	text := func(n int) string {
		var b strings.Builder
		for range r.Intn(n + 1) {
			b.WriteString([]string{"a", "b", "c", " ", "\n", ".", "dog"}[r.Intn(7)])
		}
		return b.String()
	}
	for range 4000 {
		a, b := text(14), text(14) // short enough not to be cut
		var old, now string
		for _, p := range Words(a, b) {
			if p.Op != '+' {
				old += p.Text
			}
			if p.Op != '-' {
				now += p.Text
			}
		}
		if old != a || now != b {
			t.Fatalf("%q to %q gave %q and %q", a, b, old, now)
		}
	}
	start := time.Now()
	a, b := text(60000), text(60000)
	Words(a, b)
	Words(strings.ReplaceAll(a, "\n", " "), strings.ReplaceAll(b, "\n", " "))
	if d := time.Since(start); d > 2*time.Second {
		t.Error("large texts took", d)
	}
}
