package qr

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// A block with its correction divides evenly by the generator, so its value
// at each root is zero.
func TestCorrection(t *testing.T) {
	data := []byte("http://outpost.local:8080/setup")
	for _, n := range []int{10, 16, 26, 30} {
		all := append(append([]byte{}, data...), correction(data, n)...)
		for i, root := 0, byte(1); i < n; i, root = i+1, times(root, 2) {
			sum := byte(0)
			for _, b := range all {
				sum = times(sum, root) ^ b
			}
			if sum != 0 {
				t.Fatal(n, i, sum)
			}
		}
	}
}

func text(n int) string { return strings.Repeat("Outpost 0123456789 ñé ", n/22+1)[:n] }

func TestEncode(t *testing.T) {
	size := func(s string) int {
		c, err := Encode(s)
		if err != nil {
			t.Fatal(err)
		}
		return c.Size()
	}
	// The most that each version holds at level M, from the standard.
	for v, most := range map[int]int{1: 14, 2: 26, 5: 84, 7: 122, 9: 180, 10: 213, 14: 362, 20: 666} {
		if a, b := size(strings.Repeat("a", most)), v*4+17; a != b {
			t.Errorf("%d bytes: %d squares, not %d", most, a, b)
		}
		if most < 666 && size(strings.Repeat("a", most+1)) != v*4+21 {
			t.Errorf("%d bytes fit in version %d", most+1, v)
		}
	}
	if _, err := Encode(strings.Repeat("a", 667)); err == nil {
		t.Error("too long")
	}
	c, _ := Encode(`WIFI:S:a"b;;`)
	if s := c.SVG(`Wi-Fi "x" <y>`); !strings.Contains(s, `aria-label="Wi-Fi &quot;x&quot; &lt;y>"`) {
		t.Error(s[:200])
	}
}

// These were read back with a scanner (ZXing) when they were made.
func TestSame(t *testing.T) {
	h := sha256.New()
	for n := 1; n <= 666; n += 7 {
		c, err := Encode(text(n))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range c.Dark {
			fmt.Fprintln(h, row)
		}
	}
	if got := fmt.Sprintf("%x", h.Sum(nil))[:16]; got != golden {
		t.Error("the codes changed. Scan some before accepting this:", got)
	}
}

const golden = "da2684434318ce12"
