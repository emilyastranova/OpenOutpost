package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func TestTown(t *testing.T) {
	open := func(name string) *site {
		x := start(t).named(name)
		x.s.opt.HTTPSPort = "8443"
		if _, err := x.s.Authority(); err != nil {
			t.Fatal(err)
		}
		if err := x.s.moveAddress(x.s.addressFor(x.s.config().handle())); err != nil {
			t.Fatal(err)
		}
		x.login()
		return x
	}
	cedar, birch, aspen := open("Cedar"), open("Birch"), open("Aspen")
	key := func(x *site) string { return x.s.net.id.Key }
	same := func(x *site) bool { return bytes.Equal(x.s.auth.DER(), cedar.s.auth.DER()) }
	go2 := func(from, to *site) {
		t.Helper()
		if _, e := to.drop(from.parcel("")); e != "" {
			t.Fatal(e)
		}
	}
	birch.trust(cedar)
	cedar.trust(birch)

	has(t, birch.get("/operator/town"), "Start one here", "Join by hand")
	if c, page := cedar.form("/operator/town", "do", "start", "name", " "); c != 400 {
		t.Error("started without a name", page)
	}
	cedar.form("/operator/town", "do", "start", "name", "Moab")
	has(t, cedar.get("/operator/town"), "Moab", "Only this one so far")
	has(t, cedar.get("/setup"), "every outpost of <strong>Moab</strong>", ".home.arpa")

	// With runners: an offer, a request and an answer.
	go2(cedar, birch)
	has(t, birch.get("/operator"), "/operator/town#offers")
	has(t, birch.get("/operator/town"), "Looked after by Cedar", ">Join<")
	go2(birch, cedar)
	hasNot(t, cedar.get("/operator"), "#asks") // it was not asked to join yet
	birch.form("/operator/town", "do", "join", "key", key(cedar))
	has(t, birch.get("/operator/town"), "Waiting for Cedar")
	hasNot(t, birch.get("/setup"), "Moab")
	go2(birch, cedar)
	has(t, cedar.get("/operator"), "1 outpost asks", "#asks")
	has(t, cedar.get("/operator/town"), "Asking for a share", birch.s.Address())
	go2(cedar, birch)
	if same(birch) {
		t.Fatal("got a share before anyone agreed")
	}
	cedar.form("/operator/town", "do", "add", "key", key(birch))
	go2(cedar, birch)
	if !same(birch) {
		t.Fatal("has no share")
	}
	has(t, birch.get("/setup"), "every outpost of <strong>Moab</strong>")
	has(t, birch.get("/operator/town"), "that <strong>Cedar</strong> looks after")
	if n := birch.s.townNote("", false); n != nil {
		t.Error("goes on asking")
	}

	// A new address with the outpost's own code is covered without asking.
	birch.s.moveAddress(birch.s.addressFor("birch-hill"))
	go2(birch, cedar)
	hasNot(t, cedar.get("/operator/town"), "Asking for a share")
	go2(cedar, birch)
	if o := birch.s.auth.Outside(); len(o) != 0 {
		t.Error("not covered", o)
	}
	// Any other name is not, and never that of another outpost.
	birch.s.auth.SetExtra([]string{birch.s.Address(), "library.lan", cedar.s.Address()})
	go2(birch, cedar)
	_, page, _ := strings.Cut(cedar.get("/operator/town"), "Asking for a share")
	page, _, _ = strings.Cut(page, "</section>")
	has(t, page, "library.lan", "New names")
	hasNot(t, page, cedar.s.Address())
	cedar.form("/operator/town", "do", "turndown", "key", key(birch))
	go2(birch, cedar)
	hasNot(t, cedar.get("/operator/town"), "Asking for a share")
	if !same(birch) {
		t.Error("lost its share")
	}

	// By hand, between outposts that have never met.
	file := func(x *site) string {
		r, err := x.c.Get(x.url + "/operator/town/file")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 || strings.Contains(string(b), "PRIVATE") {
			t.Fatal(r.Status)
		}
		return string(b)
	}
	hand := func(from, to *site) string { return uploadDo(to, "/operator/town", file(from)) }
	has(t, hand(aspen, cedar), "asks for a share", aspen.s.ownCode())
	cedar.form("/operator/town", "do", "add", "key", key(aspen))
	answer := file(cedar)
	has(t, uploadDo(aspen, "/operator/town", answer), "now shares the town")
	if !same(aspen) {
		t.Error("no share by hand")
	}
	has(t, uploadDo(cedar, "/operator/town", answer), "from this outpost")
	has(t, uploadDo(aspen, "/operator/town", strings.Replace(answer, `"sig":"`, `"sig":"A`, 1)), "damaged")
	has(t, uploadDo(aspen, "/operator/town", "hello"), "not a file from this page")

	// Leaving.
	if c, _ := aspen.form("/operator/town", "do", "leave"); c != 400 {
		t.Error("left without asking")
	}
	aspen.form("/operator/town", "do", "leave", "sure", "1")
	if same(aspen) || !bytes.Equal(aspen.s.auth.DER(), aspen.s.auth.Own()) {
		t.Error("did not leave")
	}
	if r, err := http.Get(cedar.url + "/operator/town/file"); err != nil || r.StatusCode == 200 {
		t.Error("anyone can have the file")
	}
}

func uploadDo(x *site, path, data string) string {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("do", "file")
	f, _ := w.CreateFormFile("file", "x.town")
	f.Write([]byte(data))
	w.Close()
	_, page := x.do("POST", path, w.FormDataContentType(), b.String())
	return page
}
