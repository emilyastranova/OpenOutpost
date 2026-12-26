package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"openoutpost/internal/store"
)

func pngFile(w, h int) string {
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h)))
	return b.String()
}

// multi sends a form the way a browser without scripts does. Values starting
// with "\x89PNG" become files.
func (x *site) multi(path string, kv ...string) (int, string) {
	x.t.Helper()
	x.s.limit = limiter{}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for i := 0; i < len(kv); i += 2 {
		if strings.HasPrefix(kv[i+1], "\x89PNG") {
			f, _ := m.CreateFormFile(kv[i], "p.png")
			io.WriteString(f, kv[i+1])
		} else {
			m.WriteField(kv[i], kv[i+1])
		}
	}
	m.Close()
	r, body := x.do("POST", path, m.FormDataContentType(), b.String())
	return r.StatusCode, body
}

func TestPictures(t *testing.T) {
	x := start(t)
	big := pngFile(1800, 900)
	// A mistake elsewhere in the form must not lose the picture.
	code, body := x.multi("/board", "body", "x", "image", big, "caption", "A <map>", "quality", "full")
	if code != 400 {
		t.Fatal(code)
	}
	id := regexp.MustCompile(`name="keep" value="(\w+)"`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("picture was not kept with the draft")
	}
	if r, _ := x.do("GET", "/images/"+id[1]+".jpg", "", ""); r.StatusCode != 404 {
		t.Error("a picture nobody posted is public")
	}
	code, body = x.multi("/board", "title", "Map", "body", "x", "keep", id[1], "caption-"+id[1], "A <map>")
	if code != 200 {
		t.Fatal(code, body)
	}
	has(t, body, `src="/images/`+id[1]+`.jpg" alt="A &lt;map&gt;" width="1600" height="800"`, id[1]+"-full.png")
	x.get("/images/" + id[1] + ".jpg")
	x.get("/images/" + id[1] + "-full.png")

	// Pictures alone are enough for a reply, and count is limited.
	post := x.s.posts(false)[0]
	if code, _ := x.multi("/board/"+post.ID, "image", pngFile(10, 10)); code != 200 {
		t.Error("reply with only a picture:", code)
	}
	var many []string
	for i := range 7 {
		many = append(many, "image", pngFile(10+i, 10))
	}
	if code, body := x.multi("/board", append(many, "title", "x")...); code != 400 || !strings.Contains(body, "up to 6 pictures") {
		t.Error("too many pictures:", code)
	}
	if code, _ := x.multi("/board", "title", "Bad", "image", "\x89PNG broken"); code != 400 {
		t.Error("broken picture:", code)
	}

	// Through the API.
	x.s.limit = limiter{}
	r, body := x.do("POST", "/api/v1/images", "image/png", pngFile(20, 20))
	var im store.Image
	json.Unmarshal([]byte(body), &im)
	if r.StatusCode != 201 || im.Width != 20 || im.Full != "" {
		t.Fatal(r.StatusCode, body)
	}
	b, _ := json.Marshal(map[string]any{"title": "API", "images": []map[string]string{{"id": im.ID, "caption": "dot"}}})
	r, body = x.do("POST", "/api/v1/posts", "application/json", string(b))
	if r.StatusCode != 201 {
		t.Fatal(body)
	}
	has(t, body, `"url":"/images/`+im.ID+`.jpg"`)
	if r, _ := x.do("POST", "/api/v1/posts", "application/json", `{"title":"x","images":[{"id":"../../etc"}]}`); r.StatusCode != 400 {
		t.Error("accepted a bad picture ID")
	}

	// Downloads.
	plain := x.get("/export?what=board&format=html")
	if strings.Contains(plain, "data:image") || strings.Contains(plain, `href="/`) {
		t.Error("text-only download has pictures or dead links")
	}
	has(t, x.get("/export?what=board&format=html&pictures=1"), "data:image/jpeg;base64,")
	files := unzip(t, x.get("/export?what=board&format=epub&pictures=1"))
	has(t, files["OEBPS/book.opf"], `href="media/1.jpg" media-type="image/jpeg"`)
	if files["OEBPS/media/1.jpg"] == "" {
		t.Error("e-book has no pictures")
	}
	files = unzip(t, x.get("/export?what=board&format=zip"))
	full := false
	for n, c := range files {
		full = full || strings.HasSuffix(n, ".png") && len(c) > 100
	}
	if !full {
		t.Error("full-size picture missing from the .zip")
	}

	// Hiding and removing.
	x.login()
	x.form("/operator/moderate", "target", post.ID, "action", "hide", "reason", "spam")
	if r, _ := x.do("GET", "/images/"+id[1]+".jpg", "", ""); r.StatusCode != 200 {
		t.Error("operators should still see hidden pictures")
	}
	jar := x.c.Jar
	x.c.Jar = nil
	if r, _ := x.do("GET", "/images/"+id[1]+".jpg", "", ""); r.StatusCode != 404 {
		t.Error("hidden picture is public")
	}
	x.c.Jar = jar
	x.form("/operator/moderate", "target", post.ID, "action", "remove", "sure", "1")
	if l, _ := filepath.Glob(filepath.Join(x.dir, "community/images", id[1]+"*")); len(l) != 0 {
		t.Error("removed picture is still on disk:", l)
	}
	if _, err := os.Stat(x.s.imageFile(im.ID, ".jpg")); err != nil {
		t.Error("removed a picture that is still used")
	}
	before := x.s.imageUse()
	x.s.sweepImages(0)
	if x.s.imageUse() >= before {
		t.Error("unused pictures were not swept")
	}
	if _, err := os.Stat(x.s.imageFile(im.ID, ".jpg")); err != nil {
		t.Error("swept a picture that is still used")
	}
}

func unzip(t *testing.T, s string) map[string]string {
	t.Helper()
	z, err := zip.NewReader(strings.NewReader(s), int64(len(s)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestShelfZip(t *testing.T) {
	x := start(t)
	files := unzip(t, x.get("/export?what=shelf:Medical&format=zip"))
	page := files["Medical/index.html"]
	has(t, page, `href="#part-`, `src="media/`, "Open this file")
	if strings.Contains(page, `"/files/`) || strings.Contains(page, `"/library/`) {
		t.Error("links point back at the outpost")
	}
	if len(files) < 3 {
		t.Error(len(files), "files")
	}
}

func TestDeepSearchAndIndex(t *testing.T) {
	x := start(t)
	z := x.s.lib.Archives()[0]
	// Find a word that is in some article but in no title.
	refs, err := z.Zim.Pages(func() bool { return false })
	if err != nil || len(refs) == 0 {
		t.Fatal(err, len(refs))
	}
	word := ""
	for _, r := range refs {
		e, _ := z.Zim.Entry(r.Index)
		c, _ := loadArticle(z, e)
		for _, w := range regexp.MustCompile(`[a-z]{5,}`).FindAllString(c.Text, -1) {
			if word == "" && len(x.s.find(w, 20, nil)) == 0 {
				word = w
			}
		}
	}
	if word == "" {
		t.Skip("the test archive has no such word")
	}
	has(t, x.get("/search?q="+word), "Deep search")
	has(t, x.get("/search?q="+word+"&deep=1"), "Every article has been read", "/read/"+z.Name+"/")
	has(t, x.get("/api/v1/search?q="+word+"&deep=1"), `"running":false`, "/api/v1/articles/"+z.Name)

	x.login()
	x.form("/operator/content/index", "archive", z.Name, "do", "build")
	for range 200 {
		if x.s.idx.job(z.Name) == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	page := x.get("/search?q=" + word)
	has(t, page, "/read/"+z.Name+"/")
	if strings.Contains(page, "Deep search") {
		t.Error("deep search offered although everything is indexed")
	}
	has(t, x.get("/operator/content"), "Every word is searchable")
	x.form("/operator/content/index", "archive", z.Name, "do", "delete")
	if len(x.s.find(word, 20, nil)) != 0 {
		t.Error("index still used after deletion")
	}
}

func TestBranding(t *testing.T) {
	x := start(t)
	if r, _ := x.do("GET", "/operator/branding", "", ""); r.StatusCode != 403 {
		t.Error("branding is open to everyone")
	}
	x.login()
	code, _ := x.multi("/operator/branding", "name", "Town of <Test>", "tagline", "Hello", "colour", "#ffee00", "image_limit", "50", "about", "**Hi** <script>x</script>",
		"contacts", "Clinic | 555-0100 | Always\nHall\n\nMail | a@b.example", "logo", pngFile(200, 200))
	if code != 200 {
		t.Fatal(code)
	}
	home := x.get("/")
	has(t, home, "Town of &lt;Test&gt;", "Hello", `href="tel:5550100"`, "/branding/logo-", "/static/brand.css?v=")
	has(t, x.get("/contacts"), "<strong>Hi</strong>", "mailto:a@b.example")
	if strings.Contains(x.get("/contacts"), "<script>x") {
		t.Error("script in About")
	}
	has(t, x.get("/static/brand.css"), "--pine:#ffee00;--pine-ink:#10201a")
	has(t, x.get("/manifest.webmanifest"), `"sizes":"200x200"`, "#ffee00")
	x.get(regexp.MustCompile(`/branding/logo-\w+\.png`).FindString(home))
	has(t, x.get("/export?what=contacts&format=txt"), "555-0100")
	if code, _ := x.multi("/operator/branding", "name", "x", "colour", "red;}", "image_limit", "50"); code != 400 {
		t.Error("accepted a bad colour")
	}
}

func TestDirectoryAndJobs(t *testing.T) {
	x := start(t)
	x.login()
	x.form("/operator/plugin", "id", "directory", "enable", "1")
	x.form("/operator/plugin", "id", "jobs", "enable", "1")
	x.do("POST", "/operator/logout", "", "")
	code := regexp.MustCompile(`class="code">([a-z0-9-]+)<`)
	for _, c := range []struct {
		id, list string
		form     []string
	}{
		{"directory", "entries", []string{"kind", "business", "name", "Ann <b>", "group", "Health", "phone", "555-0199", "agree", "1"}},
		{"jobs", "jobs", []string{"kind", "help", "title", "Ann <b>", "contact", "555-0199", "days", "7"}},
	} {
		_, page := x.form("/x/"+c.id+"/add", c.form...)
		secret := code.FindStringSubmatch(page)
		if secret == nil {
			t.Fatal(c.id, "gave no code", page)
		}
		has(t, x.get("/x/"+c.id), "Ann &lt;b&gt;", "555-0199")
		has(t, x.get("/search?q=ann"), "/x/"+c.id+"/#")
		has(t, x.get("/export?what=x:"+c.id+"/&format=txt"), "555-0199")
		has(t, x.get("/api/v1/packs"), `"x:`+c.id+`/"`)
		list := x.get("/x/" + c.id + "/list")
		if strings.Contains(list, `"code"`) {
			t.Error(c.id, "leaks codes")
		}
		var d map[string][]map[string]any
		json.Unmarshal([]byte(list), &d)
		edit := "/x/" + c.id + "/edit?id=" + d[c.list][0]["id"].(string)
		change := append([]string{"code", "wrong"}, c.form...)
		if _, page := x.form(edit, change...); !strings.Contains(page, "does not belong") {
			t.Error(c.id, "changed with a wrong code")
		}
		change[1] = secret[1]
		change[5] = "Bea"
		x.form(edit, change...)
		has(t, x.get("/x/"+c.id), "Bea")
		x.form(edit, "code", secret[1], "action", "remove")
		if strings.Contains(x.get("/x/"+c.id), "Bea") {
			t.Error(c.id, "was not removed")
		}
	}
}

func TestDemo(t *testing.T) {
	x := start(t)
	x.post(map[string]string{"title": "Real post"})
	x.login()
	x.form("/operator/plugin", "id", "supplies", "enable", "1")
	x.form("/x/supplies", "name", "Real item", "count", "3")
	if err := x.s.AddDemo(); err != nil {
		t.Fatal(err)
	}
	x.s.plug.Load(x.s.config().Plugins)
	has(t, x.get("/board"), "Cedar Hollow", "Real post", "This is sample content")
	has(t, x.get("/x/supplies"), "Real item", "Blankets")
	has(t, x.get("/x/directory"), "Hollow Bakery")
	has(t, x.get("/x/jobs"), "goats")
	if x.s.AddDemo() == nil {
		t.Error("added twice")
	}
	if err := x.s.RemoveDemo(); err != nil {
		t.Fatal(err)
	}
	x.s.plug.Load(x.s.config().Plugins)
	if n := len(x.s.posts(true)) + len(x.s.communityPages()); n != 1 || x.s.imageUse() != 0 {
		t.Error("left behind:", n, x.s.imageUse())
	}
	c := x.s.config()
	if !x.s.unnamed() || !c.Plugins["supplies"] || c.Plugins["jobs"] || c.Branding.Logo != "" {
		t.Errorf("%+v", c)
	}
	page := x.get("/x/supplies")
	has(t, page, "Real item")
	if strings.Contains(page, "Blankets") {
		t.Error("sample supplies remain")
	}
}

func TestContentPage(t *testing.T) {
	x := start(t)
	if r, _ := x.do("GET", "/operator/content", "", ""); r.StatusCode != 403 {
		t.Error("open to everyone")
	}
	x.login()
	has(t, x.get("/operator/content?preset=small"), "Medical Library", "Ticked below", `value="zimgit-water_en" data-bytes="21000000" data-index="60000" checked`)
	_, page := x.form("/operator/content", "do", "estimate", "item", "zimgit-water_en")
	has(t, page, "<strong data-total>21.0 MB</strong>")
	if len(x.s.down.Jobs()) != 0 {
		t.Error("an estimate started a download")
	}
}
