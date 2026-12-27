// Package qr draws QR codes, for printed sheets that lead to an outpost.
//
// It makes what those need and no more: text as bytes, up to version 20 (666
// bytes), at error correction level M, which survives a crease or a stain
// over about a seventh of the code. The rules are in ISO/IEC 18004.
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// For level M, by version from 1.
var (
	perBlock = []int{10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26}
	blocks   = []int{1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16}
)

// Code is a finished code. Dark[y][x] is a dark square.
type Code struct{ Dark [][]bool }

func (c Code) Size() int { return len(c.Dark) }

// room is how many bytes a version holds, error correction included.
func room(v int) int {
	n := (16*v+128)*v + 64
	if v >= 2 {
		a := v/7 + 2
		n -= (25*a-10)*a - 55
		if v >= 7 {
			n -= 36
		}
	}
	return n / 8
}

func header(v int) int { // bytes for the mode and the length, with the end
	if v < 10 {
		return 2
	}
	return 3
}

// Encode makes the smallest code that holds the text.
func Encode(text string) (Code, error) {
	v := 1
	for ; v <= len(blocks); v++ {
		if len(text)+header(v) <= room(v)-perBlock[v-1]*blocks[v-1] {
			break
		}
	}
	if v > len(blocks) {
		return Code{}, errors.New("the text is too long for a QR code")
	}
	data := words(text, v)
	var best [][]bool
	least := 0
	for m := 0; m < 8; m++ {
		d := draw(data, v, m)
		if p := penalty(d); best == nil || p < least {
			best, least = d, p
		}
	}
	return Code{best}, nil
}

// words lays out the text and its error correction in the order they are
// drawn in.
func words(text string, v int) []byte {
	total, ecc, n := room(v), perBlock[v-1], blocks[v-1]
	var bits []bool
	put := func(x, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, x>>i&1 == 1)
		}
	}
	put(4, 4) // bytes
	if v < 10 {
		put(len(text), 8)
	} else {
		put(len(text), 16)
	}
	for i := 0; i < len(text); i++ {
		put(int(text[i]), 8)
	}
	put(0, 4)
	data := make([]byte, len(bits)/8, total)
	for i := range data {
		for j := 0; j < 8; j++ {
			data[i] <<= 1
			if bits[i*8+j] {
				data[i]++
			}
		}
	}
	for pad := byte(0xec); len(data) < total-ecc*n; pad ^= 0xec ^ 0x11 {
		data = append(data, pad)
	}
	// Blocks differ in length by one at most, and the short ones come first.
	short, longer := len(data)/n, len(data)%n
	var parts, checks [][]byte
	for i := 0; i < n; i++ {
		l := short
		if i >= n-longer {
			l++
		}
		parts, checks = append(parts, data[:l]), append(checks, correction(data[:l], ecc))
		data = data[l:]
	}
	var out []byte
	for i := 0; i <= short; i++ {
		for _, p := range parts {
			if i < len(p) {
				out = append(out, p[i])
			}
		}
	}
	for i := 0; i < ecc; i++ {
		for _, c := range checks {
			out = append(out, c[i])
		}
	}
	return out
}

// times multiplies in the field of 256 elements that QR codes use.
func times(a, b byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ z>>7*0x11d
		z ^= int(b>>i&1) * int(a)
	}
	return byte(z)
}

// correction is the Reed-Solomon remainder of n bytes.
func correction(data []byte, n int) []byte {
	g := make([]byte, n) // the generator, without its leading 1
	g[n-1] = 1
	root := byte(1)
	for i := 0; i < n; i++ {
		for j := range g {
			g[j] = times(g[j], root)
			if j+1 < n {
				g[j] ^= g[j+1]
			}
		}
		root = times(root, 2)
	}
	r := make([]byte, n)
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[n-1] = 0
		for i := range r {
			r[i] ^= times(g[i], f)
		}
	}
	return r
}

// marks lists where the small squares go that keep a large code straight.
func marks(v int) []int {
	if v == 1 {
		return nil
	}
	n := v/7 + 2
	step := (v*8 + n*3 + 5) / (n*4 - 4) * 2
	out := make([]int, n)
	out[0] = 6
	for i, at := n-1, v*4+10; i > 0; i, at = i-1, at-step {
		out[i] = at
	}
	return out
}

func abs(a int) int { return max(a, -a) }

func draw(data []byte, v, mask int) [][]bool {
	size := v*4 + 17
	dark, fixed := make([][]bool, size), make([][]bool, size)
	for i := range dark {
		dark[i], fixed[i] = make([]bool, size), make([]bool, size)
	}
	set := func(x, y int, on bool) {
		if x >= 0 && y >= 0 && x < size && y < size {
			dark[y][x], fixed[y][x] = on, true
		}
	}
	for i := 0; i < size; i++ {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {size - 4, 3}, {3, size - 4}} { // the corners
		for y := -4; y <= 4; y++ {
			for x := -4; x <= 4; x++ {
				d := max(abs(x), abs(y))
				set(c[0]+x, c[1]+y, d != 2 && d != 4)
			}
		}
	}
	m := marks(v)
	for i, cx := range m {
		for j, cy := range m {
			if i == 0 && j == 0 || i == 0 && j == len(m)-1 || i == len(m)-1 && j == 0 {
				continue
			}
			for y := -2; y <= 2; y++ {
				for x := -2; x <= 2; x++ {
					set(cx+x, cy+y, max(abs(x), abs(y)) != 1)
				}
			}
		}
	}
	// Which mask was used. Level M is 0.
	rem := mask
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ rem>>9*0x537
	}
	f := (mask<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return f>>i&1 == 1 }
	for i := 0; i < 6; i++ {
		set(8, i, bit(i))
	}
	set(8, 7, bit(6))
	set(8, 8, bit(7))
	set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		set(size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		set(8, size-15+i, bit(i))
	}
	set(8, size-8, true)
	if v >= 7 {
		rem := v
		for i := 0; i < 12; i++ {
			rem = rem<<1 ^ rem>>11*0x1f25
		}
		for i := 0; i < 18; i++ {
			on := (v<<12|rem)>>i&1 == 1
			set(size-11+i%3, i/3, on)
			set(i/3, size-11+i%3, on)
		}
	}
	// The data goes up and down in columns of two, from the lower right.
	i := 0
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for n := 0; n < size; n++ {
			y := n
			if (right+1)&2 == 0 {
				y = size - 1 - n
			}
			for x := right; x > right-2; x-- {
				if fixed[y][x] {
					continue
				}
				on := i < len(data)*8 && data[i/8]>>(7-i%8)&1 == 1
				dark[y][x] = on != flips(mask, x, y)
				i++
			}
		}
	}
	return dark
}

func flips(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	}
	return ((x+y)%2+x*y%3)%2 == 0
}

// penalty is high for patterns that are hard to scan.
func penalty(d [][]bool) (p int) {
	size, count := len(d), 0
	at := func(across bool, i, j int) bool {
		if across {
			return d[i][j]
		}
		return d[j][i]
	}
	for _, across := range []bool{true, false} {
		for i := 0; i < size; i++ {
			run, last := 0, 0
			for j := 0; j < size; j++ {
				if j > 0 && at(across, i, j) == at(across, i, j-1) {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					p += 3
				} else if run > 5 {
					p++
				}
				last = last << 1 & 0x7ff
				if at(across, i, j) {
					last |= 1
				}
				// Looks like a corner: 1011101 with four light squares beside it.
				if j >= 10 && (last == 0x5d0 || last == 0x05d) {
					p += 40
				}
			}
		}
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if d[y][x] {
				count++
			}
			if x > 0 && y > 0 && d[y][x] == d[y-1][x] && d[y][x] == d[y][x-1] && d[y][x] == d[y-1][x-1] {
				p += 3
			}
		}
	}
	return p + abs(count*20-size*size*10)/(size*size)*10
}

// SVG draws the code in black on white, with the empty border that scanners
// need. The label is for people who cannot see it, and is plain text.
func (c Code) SVG(label string) string {
	var b strings.Builder
	n := c.Size() + 8
	fmt.Fprintf(&b, `<svg class="qr" viewBox="0 0 %d %d" role="img" aria-label="%s" shape-rendering="crispEdges"><path fill="#fff" d="M0 0h%dv%dh-%dz"/><path fill="#000" d="`, n, n, strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;").Replace(label), n, n, n)
	for y, row := range c.Dark {
		for x := 0; x < len(row); x++ {
			from := x
			for x < len(row) && row[x] {
				x++
			}
			if x > from {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", from+4, y+4, x-from, x-from)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
