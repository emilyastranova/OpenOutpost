package library

import (
	"encoding/hex"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"openoutpost/internal/clean"
	"openoutpost/internal/epub"
)

// Details is what a file says about itself, or what a librarian wrote instead.
type Details struct {
	ISBN      string   `json:"isbn,omitempty"` // always 13 digits
	Subjects  []string `json:"subjects,omitempty"`
	Series    string   `json:"series,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	Published string   `json:"published,omitempty"` // the year
	Summary   string   `json:"summary,omitempty"`
}

// found is what was read from the file itself.
type found struct {
	title, author string
	Details
	cover bool
}

// The classes of things in the library. They follow from what a file is, not
// from its folder.
const (
	Books     = "books"
	Documents = "documents"
	Pages     = "pages"
	Videos    = "videos"
	Sound     = "sound"
	Pictures  = "pictures"
	Others    = "files"
)

var bookTypes = map[string]bool{".epub": true, ".mobi": true, ".azw": true, ".azw3": true, ".fb2": true, ".cbz": true, ".cbr": true, ".djvu": true}

func classOf(d *Doc) string {
	if c := d.Info.Class; (c == Books || c == Documents || c == Others) && (d.Kind == "pdf" || d.Kind == "file") {
		return c
	}
	switch d.Kind {
	case "book":
		return Books
	case "pdf":
		// PDFs are anything from a leaflet to a novel.
		if d.ISBN != "" || strings.EqualFold(d.Shelf, "Books") {
			return Books
		}
		return Documents
	case "page":
		return Pages
	case "video":
		return Videos
	case "audio":
		return Sound
	case "image":
		return Pictures
	case "file":
		if bookTypes[strings.ToLower(path.Ext(d.Path))] {
			return Books
		}
	}
	return Others // maps and apps have pages of their own
}

// FolderFor names the folder that suits a file that is in no collection.
func FolderFor(name string) string {
	switch kindOf(name) {
	case "book":
		return "Books"
	case "pdf":
		return "Documents"
	case "video":
		return "Videos"
	case "audio":
		return "Sound"
	case "image":
		return "Pictures"
	}
	if bookTypes[strings.ToLower(path.Ext(name))] {
		return "Books"
	}
	return "General"
}

// Author, title and the rest as found in the file, whatever a librarian wrote.
func (d Doc) Found() (title, author string, about Details) {
	return first(d.found.title, humanise(strings.TrimSuffix(path.Base(d.Path), path.Ext(d.Path)))), d.found.author, d.found.Details
}

// HasCover reports whether a small picture can be made for it.
func (d Doc) HasCover() bool { return d.found.cover }

// describe settles the details of a document.
func (d *Doc) describe() {
	i, f := d.Info, d.found
	d.Title = first(i.Title, f.title, d.Title)
	d.Author = first(i.Author, f.author)
	d.Details = f.Details
	d.ISBN, d.Series = first(ISBN(i.ISBN), f.ISBN), first(i.Series, f.Series)
	if len(i.Subjects) > 0 {
		d.Subjects = i.Subjects
	}
	d.Class = classOf(d)
}

// Tidy limits details that came from elsewhere.
func (i *SourceInfo) Tidy() {
	i.Author, i.Series, i.ISBN = clip(i.Author, 200), clip(i.Series, 200), ISBN(i.ISBN)
	i.Subjects = Subjects(i.Subjects...)
	if len(i.Class) > 20 {
		i.Class = ""
	}
}

func clip(s string, most int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// Subjects gives a clean list of categories, each of them once.
func Subjects(l ...string) (out []string) {
	for _, s := range l {
		for _, x := range strings.Split(s, ";") {
			x = clip(x, 80)
			if x != "" && len(out) < 12 && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, x) }) {
				out = append(out, x)
			}
		}
	}
	return
}

// ISBN reads the number of a book, old or new and with or without hyphens, and
// gives it with 13 digits. It is empty if the check digit does not fit.
func ISBN(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	for _, p := range []string{"URN:", "ISBN-13", "ISBN-10", "ISBN", ":"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, p))
	}
	s = strings.NewReplacer("-", "", " ", "", "\u2010", "", "\u2011", "", "\u2013", "").Replace(s)
	for i, c := range []byte(s) {
		if (c < '0' || c > '9') && !(c == 'X' && i == 9 && len(s) == 10) {
			return ""
		}
	}
	sum := 0
	switch len(s) {
	case 10:
		for i, c := range []byte(s) {
			n := int(c - '0')
			if c == 'X' {
				n = 10
			}
			sum += (10 - i) * n
		}
		if sum%11 != 0 {
			return ""
		}
		s = "978" + s[:9]
		return s + string(rune('0'+check13(s)))
	case 13:
		if (strings.HasPrefix(s, "978") || strings.HasPrefix(s, "979")) && int(s[12]-'0') == check13(s) {
			return s
		}
	}
	return ""
}

func check13(s string) int {
	sum := 0
	for i, c := range []byte(s[:12]) {
		sum += int(c-'0') * (1 + i%2*2)
	}
	return (10 - sum%10) % 10
}

// isbn10 is the older form, which is what many books have printed on them.
func isbn10(s string) string {
	if len(s) != 13 || !strings.HasPrefix(s, "978") {
		return ""
	}
	sum := 0
	for i, c := range []byte(s[3:12]) {
		sum += (10 - i) * int(c-'0')
	}
	if n := (11 - sum%11) % 11; n < 10 {
		return s[3:12] + string(rune('0'+n))
	}
	return s[3:12] + "X"
}

// Terms cuts what someone searches for into words. The number of a book is one
// word, however it is written.
func Terms(q string) []string {
	if n := ISBN(q); n != "" {
		return []string{n}
	}
	return strings.Fields(strings.ToLower(q))
}

func (d *Doc) text() string {
	return strings.ToLower(strings.Join([]string{d.Title, d.Author, d.ISBN, isbn10(d.ISBN), d.Series, strings.Join(d.Subjects, "\n"), d.Publisher, d.Body}, "\n"))
}

func fromBook(b *epub.Book) found {
	f := found{title: b.Title, author: b.Author}
	for _, id := range b.Identifiers {
		if f.ISBN = ISBN(id); f.ISBN != "" {
			break
		}
	}
	f.Subjects, f.Series, f.Publisher = Subjects(b.Subjects...), clip(b.Series, 200), clip(b.Publisher, 200)
	f.Published = year(b.Published)
	f.Summary = clip(clean.HTML(b.Summary, nil).Text, 1500)
	f.cover = smallable(b.Cover) && !b.Locked
	return f
}

func smallable(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	}
	return false
}

var aYear = regexp.MustCompile(`\b(1[4-9]|20)\d\d\b`)

func year(s string) string { return aYear.FindString(s) }

var (
	pdfInfo   = regexp.MustCompile(`/Info\s+(\d+)\s+(\d+)\s+R`)
	xmpTitle  = regexp.MustCompile(`(?s)<dc:title>.*?<rdf:li[^>]*>(.*?)</rdf:li>`)
	xmpAuthor = regexp.MustCompile(`(?s)<dc:creator>.*?<rdf:li[^>]*>(.*?)</rdf:li>`)
	xmpISBN   = regexp.MustCompile(`(?i)isbn[^<>]{0,20}>\s*([\d -]{9,20}[\dX])\s*<`)
	inName    = regexp.MustCompile(`(?:^|\D)(97[89][\d-]{10,14})(?:\D|$)`)
	// Programs often fill in the name of a file, which says less than ours.
	noTitle = regexp.MustCompile(`(?i)^(untitled|title|document\d*|microsoft (word|powerpoint|excel)\b.*|.*\.(docx?|odt|rtf|indd|qxd|qxp|pdf|tex|dvi|pptx?|xlsx?|fm|pub|p65|cdr|ai|html?))$`)
)

// fromPDF looks in the two places where a PDF may name its title and author.
// Some hide both in a packed part. Those keep the name of their file.
func fromPDF(file string) (f found) {
	h, err := os.Open(file)
	if err != nil {
		return
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil {
		return
	}
	const part = 1 << 20
	head, _ := io.ReadAll(io.LimitReader(h, part))
	tail := head
	if st.Size() > part {
		at := max(part, st.Size()-part)
		tail, _ = io.ReadAll(io.NewSectionReader(h, at, part))
	}
	data := string(head)
	if st.Size() > part {
		data += "\n" + string(tail)
	}
	if !strings.Contains(data, "/Encrypt") {
		if all := pdfInfo.FindAllStringSubmatch(data, -1); len(all) > 0 {
			m := all[len(all)-1]
			re := regexp.MustCompile(`(?:^|[\r\n\s])` + m[1] + `\s+` + m[2] + `\s+obj\b`)
			if at := re.FindAllStringIndex(data, -1); len(at) > 0 {
				info := data[at[len(at)-1][1]:]
				if end := strings.Index(info, "endobj"); end >= 0 {
					info = info[:end]
				}
				f.title, f.author = pdfText(info, "/Title"), pdfText(info, "/Author")
			}
		}
	}
	get := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(data); m != nil {
			return clip(clean.HTML(m[1], nil).Text, 300)
		}
		return ""
	}
	if good(f.title) == "" {
		f.title = get(xmpTitle)
	}
	f.title = good(f.title)
	f.author = first(f.author, get(xmpAuthor))
	if noTitle.MatchString(f.author) || strings.EqualFold(f.author, "user") || strings.EqualFold(f.author, "admin") {
		f.author = ""
	}
	f.ISBN = ISBN(get(xmpISBN))
	return
}

func good(title string) string {
	if noTitle.MatchString(title) || !strings.ContainsFunc(title, unicode.IsLetter) {
		return ""
	}
	return title
}

// pdfText reads one value of a list in a PDF.
func pdfText(info, key string) string {
	i := strings.Index(info, key)
	if i < 0 {
		return ""
	}
	s := strings.TrimLeft(info[i+len(key):], " \r\n\t")
	if s == "" {
		return ""
	}
	var b []byte
	switch {
	case s[0] == '(':
		depth := 0
	loop:
		for i := 0; i < len(s) && len(b) < 4000; i++ {
			switch c := s[i]; c {
			case '\\':
				if i++; i >= len(s) {
					break loop
				}
				switch c := s[i]; {
				case c == 'n' || c == 'r' || c == 't' || c == 'b' || c == 'f':
					b = append(b, ' ')
				case c >= '0' && c <= '7':
					n := 0
					for j := 0; j < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7'; j++ {
						n = n*8 + int(s[i]-'0')
						i++
					}
					i--
					b = append(b, byte(n))
				case c == '\r' || c == '\n': // the text goes on
				default:
					b = append(b, c)
				}
			case '(':
				if depth++; depth > 1 {
					b = append(b, c)
				}
			case ')':
				if depth--; depth == 0 {
					break loop
				}
				b = append(b, c)
			default:
				b = append(b, c)
			}
		}
	case s[0] == '<' && !strings.HasPrefix(s, "<<"):
		end := strings.IndexByte(s, '>')
		if end < 0 || end > 8000 {
			return ""
		}
		x := strings.Join(strings.Fields(s[1:end]), "")
		if len(x)%2 == 1 {
			x += "0"
		}
		b, _ = hex.DecodeString(x)
	}
	t := ""
	switch {
	case len(b) > 1 && b[0] == 0xfe && b[1] == 0xff:
		var u []uint16
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		t = string(utf16.Decode(u))
	case utf8.Valid(b):
		t = strings.TrimPrefix(string(b), "\ufeff")
	default: // nearly the same as Latin-1
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		t = string(r)
	}
	return clip(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, t), 300)
}
