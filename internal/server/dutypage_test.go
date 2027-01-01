package server

import "testing"

// Duties says what needs someone, and shows each role only its own tools.
func TestDutyPage(t *testing.T) {
	x := start(t)
	mia, lib := x.with("Mia", "moderator"), x.with("Lib", "librarian")
	page := mia.get("/operator")
	has(t, page, "Nothing needs you right now", `href="/operator/posts"`)
	hasNot(t, page, `id="reports"`, `href="/operator/books"`, `href="/operator/backup"`)
	page = lib.get("/operator")
	has(t, page, "Only librarians add books", `href="/operator/books"`)
	hasNot(t, page, `href="/operator/posts"`)
	lib.form("/operator/books", "who", "accounts", "size", "50", "room", "1000")
	has(t, lib.get("/operator"), "People with an account can add books")
	has(t, lib.get("/operator/books?saved=1"), "Saved", `value="accounts" checked`)
	x.login()
	page = x.get("/operator") // there is no backup, and only one steward at most
	has(t, page, "no backup yet")
	hasNot(t, page, "Nothing needs you right now")
}
