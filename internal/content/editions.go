package content

import (
	"context"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Kiwix ends file names in the edition, such as wiki_en_all_maxi_2026-10.zim.
var dated = regexp.MustCompile(`^(.+)_(\d{4}-\d{2}[a-z]?)$`)

// Edition splits the name of an archive. The date is empty if it has none.
func Edition(file string) (stem, date string) {
	file = strings.TrimSuffix(path.Base(file), ".zim")
	if m := dated.FindStringSubmatch(file); m != nil {
		return m[1], m[2]
	}
	return file, ""
}

// Edition is the date in the name of the file on offer.
func (e Entry) Edition() string {
	_, d := Edition(e.URL)
	return d
}

var ErrGone = errors.New("Kiwix no longer offers this archive")

// Newest finds what Kiwix offers now for a file that came from there. name is
// what the archive calls itself, if known.
func (c *Client) Newest(ctx context.Context, file, name string) (Entry, error) {
	stem, _ := Edition(file)
	short := stem
	if i := strings.LastIndex(stem, "_"); i > 0 {
		short = stem[:i] // without the flavour
	}
	tried := map[string]bool{"": true}
	for _, n := range []string{name, stem, short} {
		if tried[n] {
			continue
		}
		tried[n] = true
		l, err := c.query(ctx, url.Values{"name": {n}, "count": {"20"}})
		if err != nil {
			return Entry{}, err
		}
		for _, e := range l {
			if s, _ := Edition(e.URL); s == stem {
				return e, nil
			}
		}
	}
	return Entry{}, ErrGone
}
