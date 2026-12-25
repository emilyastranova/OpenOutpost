package clean

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		`<p onclick="x()">Hi <script>bad()</script>there`:           `<p>Hi there</p>`,
		`<a href="javascript:x()">a</a>`:                            `<a>a</a>`,
		`<a href="java&#10;script:x()">a</a>`:                       `<a>a</a>`,
		`<ul><li>a<li>b<ul><li>c</ul></ul>`:                         `<ul><li>a</li><li>b<ul><li>c</li></ul></li></ul>`,
		`<p>one<p>two<div>three</div>`:                              `<p>one</p><p>two</p><div>three</div>`,
		`a < b & c &amp; d`:                                         `a &lt; b &amp; c &amp; d`,
		`<svg/><p>after</p>`:                                        `<p>after</p>`,
		`<svg><svg><p>in</p></svg></svg>out`:                        `out`,
		`<style>p{}</style><!-- <p>c</p> -->x</b>`:                  `x`,
		`<img src=x onerror=alert(1)>`:                              `<img src="x" alt="" loading="lazy"/>`,
		`<img src="data:text/html,x">`:                              `<img alt="" loading="lazy"/>`,
		`<scr<script>ipt>alert(1)</script>`:                         `ipt&gt;alert(1)`,
		`<table><tr><td>a<td>b<tr><td>c</table>`:                    `<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>`,
		`<title>T &amp; U</title><body><b title='"><script>'>x</b>`: `<b title="&#34;&gt;&lt;script&gt;">x</b>`,
	} {
		if got := HTML(in, nil).HTML; got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	if got := HTML("<title>T &amp; U</title>x", nil).Title; got != "T & U" {
		t.Errorf("title %q", got)
	}
}

// Whatever goes in, what comes out must be well-formed and free of anything
// that can run.
func FuzzClean(f *testing.F) {
	for _, s := range []string{`<p a=b c='d'>x</p>`, `<a href=//x>`, `<<p>>`, `<img src="`, `</p><td>`, "<p\x00>", `<title><textarea></title>`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := HTML(s, nil).HTML
		d := xml.NewDecoder(strings.NewReader("<x>" + out + "</x>"))
		for {
			tok, err := d.Token()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatalf("%q gave %q: %v", s, out, err)
			}
			if e, ok := tok.(xml.StartElement); ok && e.Name.Local != "x" {
				if !allowed[e.Name.Local] {
					t.Fatalf("%q let through <%s>", s, e.Name.Local)
				}
				for _, a := range e.Attr {
					if strings.HasPrefix(a.Name.Local, "on") || a.Name.Local == "style" {
						t.Fatalf("%q let through %s", s, a.Name.Local)
					}
				}
			}
		}
	})
}
