package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"openoutpost/internal/lang"
	"openoutpost/internal/store"
	"openoutpost/web"
)

// language writes a file with every text of the site, and the translations that
// are there already. The outpost uses it from the next start.
func language(data, code string) error {
	file := filepath.Join(data, "lang", code+".json")
	l, err := lang.Read(code+".json", []byte(`{"name":"`+"?"+`"}`))
	if err != nil {
		return err
	}
	old := func(b []byte, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		x, err := lang.Read(code+".json", b)
		if err == nil {
			l = l.With(x)
		}
		return err
	}
	if err := old(fs.ReadFile(web.FS, "lang/"+code+".json")); err != nil {
		return err
	}
	if err := old(os.ReadFile(file)); err != nil {
		return fmt.Errorf("%w. Correct that first", err)
	}
	var texts []struct{ Text, Where string }
	b, err := web.FS.ReadFile("lang/en.json")
	if err == nil {
		err = json.Unmarshal(b, &texts)
	}
	if err != nil {
		return err
	}
	str := func(s string) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(s)
		return string(bytes.TrimSpace(b.Bytes()))
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "{\n\"name\": %s,\n\"status\": %s,\n\"texts\": {", str(l.Name), str(l.Status))
	done := 0
	for i, x := range texts {
		if i > 0 {
			out.WriteString(",")
		}
		t := l.Texts[x.Text]
		if t != "" {
			done++
		}
		fmt.Fprintf(&out, "\n%s: %s", str(x.Text), str(t))
	}
	out.WriteString("\n}\n}\n")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := store.WriteFile(file, out.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s holds %d texts, and %d are translated.\nFill in the empty ones, and the name of the language in itself. Then start the outpost again.\n", file, len(texts), done)
	return nil
}
