package library

import (
	"testing"

	"openoutpost/internal/clean"
)

func TestPosted(t *testing.T) {
	for in, want := range map[string]string{
		"one\ntwo":                                   "<p>one<br/>\ntwo</p>\n",
		"# Top\n\n###### Low":                        "<h2>Top</h2>\n<h6>Low</h6>\n",
		"- [ ] rope\n- [x] tape":                     "<ul>\n<li>☐ rope</li>\n<li>☑ tape</li>\n</ul>\n",
		"![a well](http://x.org/w.png)":              "<p><a href=\"http://x.org/w.png\">a well</a></p>\n",
		"![](http://x.org/w.png)":                    "<p><a href=\"http://x.org/w.png\">Picture</a></p>\n",
		"![a](/images/b.jpg)":                        "<p><img src=\"/images/b.jpg\" alt=\"a\" loading=\"lazy\"/></p>\n",
		"[![a *b*](http://x/p)](http://x/)":          "<p><a href=\"http://x/\">a <em>b</em></a></p>\n",
		"![a](javascript:alert)":                     "<p><a>a</a></p>\n",
		"`<input disabled=\"\" type=\"checkbox\"> `": "<p><code>&lt;input disabled=&#34;&#34; type=&#34;checkbox&#34;&gt; </code></p>\n",
		"<img src=x onerror=alert(1)> hi":            "<p> hi</p>\n",
	} {
		if got := clean.HTML(Posted(in), nil).HTML; got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	if got := Markdown("one\ntwo"); got != "<p>one\ntwo</p>\n" {
		t.Errorf("library pages should keep ordinary line joining, got %q", got)
	}
}
