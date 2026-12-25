package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeAPK(on ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("AndroidManifest.xml")
	w.Write(bytes.Repeat([]byte("manifest "), 100))
	for _, p := range on {
		w, _ = z.Create("lib/" + p + "/libx.so")
		w.Write([]byte("code for " + p))
	}
	z.Close()
	return b.Bytes()
}

func TestApps(t *testing.T) {
	files := map[string][]byte{
		"app.organicmaps_30.apk":  fakeAPK("arm64-v8a", "armeabi-v7a", "x86_64"),
		"org.videolan.vlc_13.apk": fakeAPK("x86_64"), "org.videolan.vlc_12.apk": fakeAPK("arm64-v8a"), "org.videolan.vlc_11.apk": fakeAPK("armeabi-v7a"), "org.videolan.vlc_9.apk": fakeAPK(),
	}
	served := map[string]int{}
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := strings.CutPrefix(r.URL.Path, "/repo/"); ok {
			if files[p] == nil {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("Range") == "" {
				served[p]++
			}
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(files[p]))
			return
		}
		switch r.URL.Path {
		case "/api/v1/packages/app.organicmaps":
			fmt.Fprint(w, `{"suggestedVersionCode":30,"packages":[{"versionName":"3","versionCode":30},{"versionName":"2","versionCode":20}]}`)
		case "/api/v1/packages/org.videolan.vlc":
			fmt.Fprint(w, `{"suggestedVersionCode":13,"packages":[{"versionName":"1.3","versionCode":13},{"versionName":"1.3","versionCode":12},{"versionName":"1.3","versionCode":11},{"versionName":"1.2","versionCode":9}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer f.Close()
	was := fdroid
	fdroid = f.URL
	defer func() { fdroid = was }()

	x := start(t)
	if code, _ := x.form("/operator/apps", "app", "app.organicmaps"); code != 403 {
		t.Error("a visitor could fetch apps", code)
	}
	x.login()
	wait := func() []appJob {
		for range 200 {
			if l, busy := x.s.shelf.view(); !busy {
				return l
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still busy")
		return nil
	}
	x.do("POST", "/operator/apps", "application/x-www-form-urlencoded", "app=app.organicmaps&app=org.videolan.vlc&app=org.fdroid.fdroid")
	jobs := wait()
	if len(jobs) != 3 || jobs[0].State != "done" || jobs[1].State != "done" || jobs[2].State != "failed" {
		t.Fatalf("%+v", jobs)
	}
	if served["org.videolan.vlc_13.apk"]+served["org.videolan.vlc_9.apk"] != 0 {
		t.Error("downloaded a version that suits no phone")
	}
	has(t, x.get("/apps"), "Organic Maps", "VLC for older phones", "org.videolan.vlc_12.apk", "SHA-256")
	r, _ := x.do("GET", "/files/Apps/app.organicmaps_30.apk", "", "")
	if r.Header.Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Error(r.Header)
	}

	// Nothing is fetched twice, and a new version replaces the old one.
	files["app.organicmaps_40.apk"] = fakeAPK()
	x.do("POST", "/operator/apps", "application/x-www-form-urlencoded", "app=app.organicmaps")
	wait()
	if served["app.organicmaps_30.apk"] != 1 {
		t.Error("fetched again")
	}
	info := x.s.apps()[0].Info
	info.Version = "4"
	if err := x.s.keepApp(bytes.NewReader(files["app.organicmaps_40.apk"]), "app.organicmaps_40.apk", 0, info, nil); err != nil {
		t.Fatal(err)
	}
	if l := x.s.apps(); len(l) != 3 || l[0].Info.Version != "4" {
		t.Errorf("%+v", l)
	}

	up := func(name string, data []byte) (int, string) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		w.WriteField("title", "Tool <b>")
		p, _ := w.CreateFormFile("file", name)
		p.Write(data)
		w.Close()
		r, page := x.do("POST", "/operator/apps/upload", w.FormDataContentType(), b.String())
		return r.StatusCode, page
	}
	if code, _ := up("../../evil.sh", []byte("x")); code != 400 {
		t.Error("took a file that is not an app")
	}
	if code, _ := up("broken.apk", []byte("not a zip")); code != 400 {
		t.Error("took a damaged app")
	}
	_, page := up("../My tool.AppImage", []byte("program"))
	has(t, page, "Tool &lt;b&gt;", "Linux", "/files/Apps/My-tool.AppImage")
	var d struct{ Apps []map[string]any }
	json.Unmarshal([]byte(x.get("/api/v1/apps")), &d)
	if len(d.Apps) != 4 {
		t.Error(d)
	}
	x.form("/operator/apps/remove", "path", "Apps/My-tool.AppImage")
	if len(x.s.apps()) != 3 {
		t.Error("not removed")
	}
	if _, err := findAPK(context.Background(), "../x"); err == nil {
		t.Error("accepted a strange package name")
	}
}
