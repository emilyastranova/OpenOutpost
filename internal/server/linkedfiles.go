package server

import (
	"fmt"
	"html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"openoutpost/internal/library"
)

// Pages in archives may link to files, such as PDFs. The links go straight to
// the file and say how large it is, so that a browser can keep it as well.

var (
	fileEnding = regexp.MustCompile(`(?i)\.(pdf|epub|mobi|djvu|docx?|odt|rtf|xlsx?|ods|csv|pptx?|odp|zip)$`)
	fileLink   = regexp.MustCompile(`<a href="(/zim/[^"]+)"`)
)

// linkedFile gives the address of a file inside an archive. The path is that
// of an entry, such as /C/files/a.pdf.
func linkedFile(z library.Archive, p string) (string, bool) {
	if !fileEnding.MatchString(p) || len(p) < 4 {
		return "", false
	}
	e, err := z.Zim.Find(p[1], p[3:])
	if err == nil {
		e, err = z.Zim.Resolve(e)
	}
	if err != nil || e.IsHTML() {
		return "", false
	}
	return readURL("/zim/", z.Name, e), true
}

// withSizes notes the size of each file that a page links to. Files in
// compressed parts take long to measure, so there is a limit to that.
func withSizes(z library.Archive, page string) string {
	until := time.Now().Add(2 * time.Second)
	return fileLink.ReplaceAllStringFunc(page, func(a string) string {
		u, err := url.Parse(html.UnescapeString(fileLink.FindStringSubmatch(a)[1]))
		p, ok := "", false
		if err == nil {
			p, ok = strings.CutPrefix(u.Path, "/zim/"+z.Name+"/")
		}
		if !ok || len(p) < 3 {
			return a
		}
		n := int64(0)
		if e, err := z.Zim.Find(p[0], p[2:]); err == nil && time.Now().Before(until) {
			if c, err := z.Zim.Content(e); err == nil {
				n, _ = c.Seek(0, io.SeekEnd)
			}
		}
		return a + fmt.Sprintf(` data-size="%d"`, n)
	})
}

// fileLabel is the name of a linked file in a download, without its ending.
func fileLabel(link string) string {
	u, err := url.Parse(link)
	if err != nil || !fileEnding.MatchString(u.Path) {
		return ""
	}
	return "-" + fileName(strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path)))
}
