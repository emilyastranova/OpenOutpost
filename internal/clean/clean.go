// Package clean turns HTML from archives into a small, safe, well-formed
// subset: no scripts, styles or forms. The output is rebuilt from an allowlist
// rather than filtered, so markup we misread can only come out as plain text.
// It is also valid XHTML, which EPUB needs.
package clean

import (
	"html"
	"net/url"
	"strings"
)

// Result is a cleaned document.
type Result struct {
	HTML  string
	Text  string
	Title string
	// Refresh is where the page immediately sends its reader, if it does.
	// Kiwix archives use this for titles that redirect to a section.
	Refresh string
	// Script is set when the page had scripts, which are left out.
	Script bool
}

// Rewrite maps a link found in the document. Returning "" drops it.
type Rewrite func(tag, link string) string

var allowed = set(`p br hr h1 h2 h3 h4 h5 h6 ul ol li dl dt dd table caption thead tbody tfoot tr th td
 blockquote pre code em strong b i u s sub sup small mark abbr cite q kbd samp var figure figcaption
 img a div span section article details summary time del ins video audio source track`)

var void = set(`br hr img source track`)

// skipped elements disappear along with everything inside them.
var skipped = set(`script style template svg math iframe object select button head nav noscript form canvas`)

// rawText elements contain text up to their end tag, never nested markup.
var rawText = set(`script style textarea title xmp iframe noembed noframes`)

var block = set(`p hr h1 h2 h3 h4 h5 h6 ul ol li dl dt dd table caption thead tbody tfoot tr blockquote pre
 figure figcaption div section article details summary br video audio`)

var closes = map[string]map[string]bool{
	"li": set("li p"), "dt": set("dt dd p"), "dd": set("dt dd p"),
	"td": set("td th p"), "th": set("td th p"), "tr": set("td th tr p caption"),
	"tbody": set("td th tr thead tbody caption"), "tfoot": set("td th tr tbody thead"), "thead": set("caption"),
}

var attrs = map[string]map[string]bool{
	"a": set("href"), "img": set("src alt width height"), "td": set("colspan rowspan"),
	"th": set("colspan rowspan scope"), "ol": set("start"), "video": set("src poster"),
	"audio": set("src"), "source": set("src type"), "track": set("src kind srclang label"), "time": set("datetime"),
}

var global = set("id title lang dir")

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Fields(s) {
		m[f] = true
	}
	return m
}

type attr struct{ name, value string }

// HTML cleans src.
func HTML(src string, rewrite Rewrite) Result {
	var out, text strings.Builder
	var stack []string
	var res Result
	skip, depth := "", 0

	pop := func() {
		out.WriteString("</" + stack[len(stack)-1] + ">")
		stack = stack[:len(stack)-1]
	}
	emit := func(s string) {
		if skip != "" || s == "" {
			return
		}
		s = html.UnescapeString(s)
		out.WriteString(Escape(s))
		text.WriteString(s)
	}

	for i := 0; i < len(src); {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			emit(src[i:])
			break
		}
		emit(src[i : i+lt])
		i += lt
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			i += until(rest, "-->")
			continue
		case strings.HasPrefix(rest, "<!"), strings.HasPrefix(rest, "<?"):
			i += until(rest, ">")
			continue
		}
		name, list, end, n, ok := parseTag(rest)
		if !ok {
			emit("&lt;")
			i++
			continue
		}
		i += n

		if skip != "" && name == skip {
			if end {
				depth--
			} else if src[i-2] != '/' {
				depth++
			}
			if depth == 0 {
				skip = ""
			}
			continue
		}
		if !end && rawText[name] {
			res.Script = res.Script || name == "script"
			stop := indexFold(src[i:], "</"+name)
			if stop < 0 {
				stop = len(src) - i
			}
			if name == "title" && res.Title == "" {
				res.Title = strings.TrimSpace(html.UnescapeString(src[i : i+stop]))
			}
			i += stop
			i += until(src[i:], ">")
			continue
		}
		if name == "meta" && !end && res.Refresh == "" {
			res.Refresh = refreshTarget(list, rewrite)
		}
		if skip != "" {
			// <body> ends an unclosed <head>.
			if name == "body" && skip == "head" {
				skip, depth = "", 0
			}
			continue
		}
		if skipped[name] {
			if !end && src[i-2] != '/' {
				skip, depth = name, 1
			}
			continue
		}
		if !allowed[name] {
			continue
		}
		if block[name] {
			text.WriteByte('\n')
			if name == "li" && !end {
				text.WriteString("- ")
			}
		} else if name == "td" || name == "th" {
			text.WriteByte(' ')
		}
		if end {
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j] == name {
					for len(stack) > j {
						pop()
					}
					break
				}
			}
			continue
		}
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			if closes[name][top] || (top == "p" && block[name] && name != "br") {
				pop()
				continue
			}
			break
		}
		if len(stack) > 200 && !void[name] {
			continue
		}
		out.WriteString("<" + name)
		used := map[string]bool{}
		for _, a := range list {
			if used[a.name] || !(global[a.name] || attrs[name][a.name]) {
				continue
			}
			v := a.value
			if a.name == "href" || a.name == "src" || a.name == "poster" {
				if v = safeURL(name, v); v != "" && rewrite != nil && !strings.HasPrefix(v, "data:") {
					v = rewrite(name, v)
				}
				if v == "" {
					continue
				}
			}
			used[a.name] = true
			out.WriteString(" " + a.name + `="` + Escape(v) + `"`)
		}
		switch name {
		case "img":
			if !used["alt"] {
				out.WriteString(` alt=""`)
			}
			out.WriteString(` loading="lazy"`)
		case "video", "audio":
			out.WriteString(` controls="controls" preload="none"`)
		}
		if void[name] {
			out.WriteString("/>")
		} else {
			out.WriteString(">")
			stack = append(stack, name)
		}
	}
	for len(stack) > 0 {
		pop()
	}
	res.HTML, res.Text = out.String(), tidy(text.String())
	return res
}

// Escape escapes text for HTML or XHTML and removes characters XML forbids.
func Escape(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' && r != '\r' || r == 0xfffe || r == 0xffff {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\ufffd"))
	return html.EscapeString(s)
}

func safeURL(tag, s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s))
	if tag == "img" {
		for _, p := range []string{"png", "jpeg", "gif", "webp"} {
			if strings.HasPrefix(s, "data:image/"+p+";base64,") {
				return s
			}
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "", "http", "https", "mailto":
		return s
	}
	return ""
}

func refreshTarget(list []attr, rewrite Rewrite) string {
	var kind, content string
	for _, a := range list {
		switch a.name {
		case "http-equiv":
			kind = a.value
		case "content":
			content = a.value
		}
	}
	delay, to, ok := strings.Cut(content, ";")
	to = strings.TrimSpace(to)
	if !strings.EqualFold(kind, "refresh") || !ok || strings.TrimSpace(delay) != "0" || len(to) < 4 || !strings.EqualFold(to[:4], "url=") {
		return ""
	}
	to = safeURL("a", strings.Trim(strings.TrimSpace(to[4:]), `'"`))
	if to != "" && rewrite != nil {
		to = rewrite("a", to)
	}
	return to
}

func until(s, end string) int {
	if i := strings.Index(s, end); i >= 0 {
		return i + len(end)
	}
	return len(s)
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		j := strings.IndexByte(s[i:], sub[0])
		if j < 0 {
			return -1
		}
		i += j
		if i+len(sub) <= len(s) && strings.EqualFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f' }

func parseTag(s string) (name string, list []attr, end bool, n int, ok bool) {
	i := 1
	if i < len(s) && s[i] == '/' {
		end = true
		i++
	}
	start := i
	for i < len(s) && !isSpace(s[i]) && s[i] != '>' && s[i] != '/' {
		i++
	}
	name = strings.ToLower(s[start:i])
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return
	}
	for {
		for i < len(s) && (isSpace(s[i]) || s[i] == '/') {
			i++
		}
		if i >= len(s) {
			return // unterminated tag
		}
		if s[i] == '>' {
			return name, list, end, i + 1, true
		}
		start = i
		i++ // an attribute name is at least one byte, even if it is '='
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		a := attr{name: strings.ToLower(s[start:i])}
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && isSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := strings.IndexByte(s[i+1:], s[i])
				if q < 0 {
					return
				}
				a.value = s[i+1 : i+1+q]
				i += q + 2
			} else {
				start = i
				for i < len(s) && !isSpace(s[i]) && s[i] != '>' {
					i++
				}
				a.value = s[start:i]
			}
		}
		a.value = html.UnescapeString(a.value)
		list = append(list, a)
	}
}

func tidy(s string) string {
	var out []string
	blank := true
	for _, l := range strings.Split(s, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" || l == "-" {
			if !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
