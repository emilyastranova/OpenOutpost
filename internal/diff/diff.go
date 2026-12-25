// Package diff finds what changed between two texts, word by word.
package diff

import (
	"strings"
	"unicode"
)

// Part is a stretch of text that stayed, came or went.
type Part struct {
	Op   byte // ' ', '+' or '-'
	Text string
}

const (
	most  = 600 // changes looked for before giving up on finding the shortest way
	about = 12  // words shown on either side of a change
)

// Words compares two texts. What stayed the same far from any change is cut
// to an ellipsis.
func Words(old, new string) []Part {
	var out []Part
	add := func(op byte, l []string) {
		if len(l) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Op == op {
			out[n-1].Text += strings.Join(l, "")
			return
		}
		out = append(out, Part{op, strings.Join(l, "")})
	}
	// Whole lines first. Words are only compared where lines differ, so long
	// texts stay quick.
	var gone, came []string
	flush := func() {
		walk(split(strings.Join(gone, "")), split(strings.Join(came, "")), add)
		gone, came = nil, nil
	}
	walk(strings.SplitAfter(old, "\n"), strings.SplitAfter(new, "\n"), func(op byte, l []string) {
		switch op {
		case '-':
			gone = append(gone, l...)
		case '+':
			came = append(came, l...)
		default:
			flush()
			add(' ', l)
		}
	})
	flush()
	return cut(out)
}

// split keeps words, spaces and punctuation as they are, one by one.
func split(s string) []string {
	var out []string
	kind := func(r rune) int {
		switch {
		case r == '\n':
			return 0
		case unicode.IsSpace(r):
			return 1
		case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '\'' || r == '’':
			return 2
		}
		return 3
	}
	start, last := 0, -1
	for i, r := range s {
		k := kind(r)
		if i > start && (k != last || k == 0 || k == 3) {
			out = append(out, s[start:i])
			start = i
		}
		last = k
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// walk reports how to get from a to b, with the method of Myers.
func walk(a, b []string, add func(byte, []string)) {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	add(' ', a[:n])
	a, b = a[n:], b[n:]
	n = 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	tail := a[len(a)-n:]
	a, b = a[:len(a)-n], b[:len(b)-n]
	defer func() { add(' ', tail) }()
	if len(a) == 0 || len(b) == 0 {
		add('-', a)
		add('+', b)
		return
	}
	limit := min(len(a)+len(b), most)
	v := make([]int, 2*limit+3) // furthest x on each diagonal
	var trace [][]int
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v[limit+1-d:limit+2+d]...))
		for k := -d; k <= d; k += 2 {
			x := 0
			if k == -d || k != d && v[limit+k] < v[limit+2+k] {
				x = v[limit+2+k]
			} else {
				x = v[limit+k] + 1
			}
			y := x - k
			for x < len(a) && y < len(b) && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[limit+1+k] = x
			if x >= len(a) && y >= len(b) {
				back(a, b, trace, add)
				return
			}
		}
	}
	add('-', a) // too different to be worth picking apart
	add('+', b)
}

type step struct {
	op   byte
	word []string
}

func back(a, b []string, trace [][]int, add func(byte, []string)) {
	x, y := len(a), len(b)
	var rev []step
	for d := len(trace) - 1; d > 0; d-- {
		at := func(k int) int { return trace[d][k+d] } // as it was before step d
		k := x - y
		from := k - 1
		if k == -d || k != d && at(k-1) < at(k+1) {
			from = k + 1
		}
		px := at(from)
		py := px - from
		for x > px && y > py && x > 0 && y > 0 && a[x-1] == b[y-1] {
			rev = append(rev, step{' ', a[x-1 : x]})
			x, y = x-1, y-1
		}
		if from == k+1 {
			rev = append(rev, step{'+', b[y-1 : y]})
			y--
		} else {
			rev = append(rev, step{'-', a[x-1 : x]})
			x--
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, step{' ', a[x-1 : x]})
		x, y = x-1, y-1
	}
	for i := len(rev) - 1; i >= 0; i-- {
		add(rev[i].op, rev[i].word)
	}
}

func cut(l []Part) []Part {
	for i := range l {
		if l[i].Op != ' ' {
			continue
		}
		w := split(l[i].Text)
		head, tail := 0, 0
		if i > 0 {
			head = 2 * about
		}
		if i < len(l)-1 {
			tail = 2 * about
		}
		if len(w) > head+tail+8 {
			l[i].Text = strings.Join(w[:head], "") + " … " + strings.Join(w[len(w)-tail:], "")
		}
	}
	return l
}
