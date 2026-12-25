// Package search builds and reads full-text indexes for archives.
package search

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// common words are left out. They appear almost everywhere, so they cost a
// lot of space and say nothing about what a page covers.
var common = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an and are as at be been but by for from had has have he her his how i if in into is it its of on or she so than that the their them then there these they this to was were what when where which who will with you your do does can") {
		common[w] = true
	}
}

// Words splits text into the normalised words used for matching: lower case,
// without accents, and without simple English plurals.
func Words(text string, emit func(string)) {
	for i := 0; i < len(text); {
		c := text[i]
		if c < utf8.RuneSelf && !alnum(c) {
			i++
			continue
		}
		start, ascii := i, true
		for i < len(text) {
			if c := text[i]; c < utf8.RuneSelf {
				if !alnum(c) {
					break
				}
				i++
				continue
			}
			r, n := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
				break
			}
			ascii = false
			i += n
		}
		if i == start { // punctuation outside ASCII
			_, n := utf8.DecodeRuneInString(text[i:])
			i += n
			continue
		}
		w := strings.ToLower(text[start:i])
		if !ascii {
			w = strings.Map(func(r rune) rune {
				if unicode.Is(unicode.Mn, r) {
					return -1
				}
				return r
			}, norm.NFD.String(w))
			if unspaced(w) {
				pairs(norm.NFC.String(w), emit)
				continue
			}
		}
		if len(w) > 40 || common[w] {
			continue
		}
		emit(stem(w))
	}
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z'
}

// unspaced reports scripts that do not put spaces between words.
func unspaced(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// pairs indexes overlapping pairs of characters, which finds any phrase
// without needing a dictionary.
func pairs(w string, emit func(string)) {
	r := []rune(w)
	if len(r) == 1 {
		emit(w)
	}
	for i := 0; i+1 < len(r); i++ {
		emit(string(r[i : i+2]))
	}
}

func stem(w string) string {
	n := len(w)
	switch {
	case n < 4 || w[n-1] != 's':
		return w
	case strings.HasSuffix(w, "ies") && n > 4:
		return w[:n-3] + "y"
	case strings.HasSuffix(w, "ches"), strings.HasSuffix(w, "shes"), strings.HasSuffix(w, "xes"), strings.HasSuffix(w, "sses"):
		return w[:n-2]
	case strings.HasSuffix(w, "ss"), strings.HasSuffix(w, "us"), strings.HasSuffix(w, "is"):
		return w
	}
	return w[:n-1]
}

// Query returns the distinct words to look for.
func Query(q string) []string {
	var out []string
	seen := map[string]bool{}
	Words(q, func(w string) {
		if !seen[w] && len(out) < 12 {
			seen[w] = true
			out = append(out, w)
		}
	})
	return out
}
