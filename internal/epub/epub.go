// Package epub reads e-books. An EPUB is a zip file of web pages, with a list
// that says in which order to read them.
package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"

	"openoutpost/internal/clean"
)

const (
	mostList    = 8 << 20  // for the lists that describe a book
	mostChapter = 16 << 20 // for one chapter
	mostParts   = 5000
)

var errBook = errors.New("this is not a readable e-book")

// Book is an open e-book.
type Book struct {
	Title, Author, Language string
	Publisher, Published    string // the second is a date
	Series, Summary         string // the second may be HTML
	Identifiers, Subjects   []string
	Cover                   string // path of a picture in the book
	Locked                  bool   // by the shop that sold it
	Chapters                []Chapter
	Media                   []string // pictures, sound and video

	z     *zip.ReadCloser
	files map[string]*zip.File
	at    map[string]int // path to chapter
}

// Chapter is one file of the book. Its title is empty if the book's own
// contents do not list it.
type Chapter struct {
	Path, Title string
	Size        int64
}

type pkg struct {
	Titles    []string `xml:"metadata>title"`
	Creators  []string `xml:"metadata>creator"`
	Languages []string `xml:"metadata>language"`
	Issuers   []string `xml:"metadata>publisher"`
	Dates     []string `xml:"metadata>date"`
	About     []string `xml:"metadata>description"`
	IDs       []string `xml:"metadata>identifier"`
	Subjects  []string `xml:"metadata>subject"`
	Metas     []struct {
		Name    string `xml:"name,attr"`
		Content string `xml:"content,attr"`
		Is      string `xml:"property,attr"`
		Text    string `xml:",chardata"`
	} `xml:"metadata>meta"`
	Items []struct {
		ID    string `xml:"id,attr"`
		Href  string `xml:"href,attr"`
		Type  string `xml:"media-type,attr"`
		Props string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		TOC  string `xml:"toc,attr"`
		Refs []struct {
			ID string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

// Open reads what a book says about itself. Chapters are read when needed.
func Open(file string) (*Book, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, errBook
	}
	b := &Book{z: z, files: map[string]*zip.File{}, at: map[string]int{}}
	for _, f := range z.File {
		b.files[strings.TrimPrefix(path.Clean(f.Name), "/")] = f
	}
	if err := b.load(); err != nil {
		z.Close()
		return nil, err
	}
	return b, nil
}

func (b *Book) Close() error { return b.z.Close() }

func (b *Book) load() error {
	var c struct {
		Roots []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := b.list("META-INF/container.xml", &c); err != nil || len(c.Roots) == 0 {
		return errBook
	}
	var p pkg
	root := strings.TrimPrefix(path.Clean(c.Roots[0].Path), "/")
	if err := b.list(root, &p); err != nil {
		return errBook
	}
	first := func(l []string) string {
		for _, s := range l {
			if s = oneLine(s); s != "" {
				return s
			}
		}
		return ""
	}
	b.Title, b.Language = first(p.Titles), first(p.Languages)
	var by []string
	for _, a := range p.Creators {
		if a = oneLine(a); a != "" && len(by) < 4 {
			by = append(by, a)
		}
	}
	b.Author = strings.Join(by, ", ")
	b.Publisher, b.Published = first(p.Issuers), first(p.Dates)
	b.Identifiers, b.Subjects = p.IDs[:min(len(p.IDs), 20)], p.Subjects[:min(len(p.Subjects), 50)]
	if len(p.About) > 0 {
		b.Summary = p.About[0][:min(len(p.About[0]), 20_000)]
	}
	cover, number := "", ""
	for _, m := range p.Metas {
		switch {
		case m.Name == "cover":
			cover = m.Content
		case m.Name == "calibre:series":
			b.Series = oneLine(m.Content)
		case m.Name == "calibre:series_index":
			number = strings.TrimSuffix(oneLine(m.Content), ".0")
		case m.Is == "belongs-to-collection" && b.Series == "":
			b.Series = oneLine(m.Text)
		case m.Is == "group-position" && number == "":
			number = oneLine(m.Text)
		}
	}
	if b.Series != "" && number != "" && len(number) < 8 {
		b.Series += " " + number
	}
	paths, nav, ncx := map[string]string{}, "", ""
	for _, i := range p.Items {
		f := within(root, i.Href)
		if b.files[f] == nil {
			continue
		}
		paths[i.ID] = f
		props := " " + i.Props + " "
		switch {
		case strings.Contains(props, " nav "):
			nav = f
		case i.Type == "application/x-dtbncx+xml":
			ncx = f
		case isMedia(i.Type):
			b.Media = append(b.Media, f)
			if strings.Contains(props, " cover-image ") || b.Cover == "" && i.ID == cover {
				b.Cover = f
			}
		}
	}
	if f := paths[p.Spine.TOC]; f != "" {
		ncx = f
	}
	for _, r := range p.Spine.Refs {
		f := paths[r.ID]
		if _, twice := b.at[f]; f == "" || twice || len(b.Chapters) == mostParts {
			continue
		}
		b.at[f] = len(b.Chapters)
		b.Chapters = append(b.Chapters, Chapter{Path: f, Size: int64(b.files[f].UncompressedSize64)})
	}
	if len(b.Chapters) == 0 {
		return errBook
	}
	b.contents(nav, "a", "href")
	b.contents(ncx, "content", "src")
	b.Locked = b.locked()
	return nil
}

func isMedia(t string) bool {
	return strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "audio/") || strings.HasPrefix(t, "video/")
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// within resolves a link from one file in the book to another.
func within(from, link string) string {
	link, _, _ = strings.Cut(link, "#")
	if u, err := url.PathUnescape(link); err == nil {
		link = u
	}
	if link == "" {
		return from
	}
	return strings.TrimPrefix(path.Join("/", path.Dir(from), link), "/")
}

func decoder(b []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict, d.Entity = false, xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d
}

func (b *Book) list(name string, to any) error {
	data, err := b.Read(name, mostList)
	if err != nil {
		return err
	}
	return decoder(data).Decode(to)
}

// Read gives a file from the book. More than most bytes is an error.
func (b *Book) Read(name string, most int64) ([]byte, error) {
	f := b.files[name]
	if f == nil {
		return nil, errBook
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, most+1))
	if err == nil && int64(len(data)) > most {
		err = errors.New("a part of this book is too large")
	}
	return data, err
}

// Size is how large a file in the book is when unpacked.
func (b *Book) Size(name string) int64 {
	if f := b.files[name]; f != nil {
		return int64(f.UncompressedSize64)
	}
	return 0
}

// contents takes chapter titles from one of the book's two kinds of lists.
func (b *Book) contents(name, tag, attr string) {
	if name == "" {
		return
	}
	data, err := b.Read(name, mostList)
	if err != nil {
		return
	}
	d := decoder(data)
	label, target, inLabel, toc, depth := "", "", false, tag != "a", 0
	keep := func() {
		if n, ok := b.at[target]; ok && target != "" && b.Chapters[n].Title == "" {
			b.Chapters[n].Title = oneLine(label)
		}
		label, target = "", ""
	}
	for {
		t, err := d.Token()
		if err != nil {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "nav":
				depth++
				for _, a := range t.Attr {
					// The other lists are of pages and landmarks.
					toc = toc || a.Name.Local == "type" && strings.Contains(" "+a.Value+" ", " toc ")
				}
			case "navLabel":
				label, inLabel = "", true
			case tag:
				if toc {
					for _, a := range t.Attr {
						if a.Name.Local == attr {
							target = within(name, a.Value)
						}
					}
					if tag == "a" {
						label, inLabel = "", true
					} else {
						keep()
					}
				}
			}
		case xml.CharData:
			if inLabel && len(label) < 4000 {
				label += string(t)
			}
		case xml.EndElement:
			switch {
			case t.Name.Local == "nav":
				if depth--; depth <= 0 {
					toc = false
				}
			case t.Name.Local == "navLabel":
				inLabel = false
			case tag == "a" && t.Name.Local == "a" && inLabel:
				inLabel = false
				keep()
			}
		}
	}
}

var algorithm = regexp.MustCompile(`EncryptionMethod[^>]*Algorithm\s*=\s*["']([^"']+)`)

// locked reports whether the text itself is encrypted. Books may also scramble
// their fonts, which does not matter here.
func (b *Book) locked() bool {
	data, err := b.Read("META-INF/encryption.xml", mostList)
	if err != nil {
		return false
	}
	for _, m := range algorithm.FindAllSubmatch(data, -1) {
		if a := string(m[1]); a != "http://www.idpf.org/2008/embedding" && a != "http://ns.adobe.com/pdf/enc#RC" {
			return true
		}
	}
	return false
}

var (
	// XHTML may close any element at once, which HTML does not know.
	closedAtOnce = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9]*)((?:\s[^<>]*?)?)/>`)
	// Covers are often a picture within a drawing.
	drawnPicture = regexp.MustCompile(`(?is)<svg\b[^>]*>(?:[^<]|<(?:/?g|title|desc|/title|/desc)\b[^>]*>)*<image\b[^>]*?href\s*=\s*["']([^"']+)["'][^>]*>.*?</svg>`)
	staysOpen    = map[string]bool{"br": true, "hr": true, "img": true, "source": true, "track": true, "meta": true, "link": true, "col": true, "wbr": true, "input": true, "area": true, "base": true, "embed": true, "param": true}
)

// Links says where things in a book are found.
type Links struct {
	Chapter func(n int) string
	Media   func(path string) string
}

// Chapter gives a chapter as a small and safe web page.
func (b *Book) Chapter(n int, l Links) (clean.Result, error) {
	if n < 0 || n >= len(b.Chapters) {
		return clean.Result{}, errBook
	}
	from := b.Chapters[n].Path
	data, err := b.Read(from, mostChapter)
	if err != nil {
		return clean.Result{}, err
	}
	s := drawnPicture.ReplaceAllString(string(data), `<img src="$1" alt=""/>`)
	s = closedAtOnce.ReplaceAllStringFunc(s, func(t string) string {
		m := closedAtOnce.FindStringSubmatch(t)
		if staysOpen[strings.ToLower(m[1])] {
			return t
		}
		return "<" + m[1] + m[2] + "></" + m[1] + ">"
	})
	return clean.HTML(s, func(tag, link string) string {
		u, err := url.Parse(link)
		if err != nil {
			return ""
		}
		if u.Scheme != "" || u.Host != "" {
			if tag == "a" {
				return link
			}
			return ""
		}
		if tag == "a" && u.Path == "" {
			return link
		}
		to := within(from, link)
		if tag != "a" {
			if b.files[to] == nil {
				return ""
			}
			return l.Media(to)
		}
		at, ok := b.at[to]
		if !ok {
			return ""
		}
		out := l.Chapter(at)
		if u.Fragment != "" {
			out += "#" + u.EscapedFragment()
		}
		return out
	}), nil
}
