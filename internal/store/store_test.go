package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSurvivesRestartAndPowerLoss(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Add(Record{Kind: Post, Title: "one"})
	b, _ := s.Add(Record{Kind: Post, Title: "secret words"})
	s.Moderate(a.ID, Pin)
	_, cursor := s.Changes(0)
	if err := s.Moderate(b.ID, Remove); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.Changes(cursor); len(ids) != 1 || ids[0] != b.ID {
		t.Errorf("removal missing from changes: %v", ids)
	}
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "secret") {
		t.Error("removed text is still on disk")
	}
	c, err := s.Add(Record{Kind: Post, Title: "after"})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":99,"id":"half`)
	f.Close()
	if s, err = Open(p); err != nil {
		t.Fatal(err)
	}
	d, _ := s.Add(Record{Kind: Post, Title: "later"})
	s.Close()
	if s, err = Open(p); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Skipped != 1 {
		t.Errorf("skipped %d", s.Skipped)
	}
	l := s.List(func(Item) bool { return true })
	if len(l) != 3 || l[0].ID != d.ID || l[1].ID != c.ID || !l[2].Pinned || d.Seq <= c.Seq {
		t.Errorf("wrong state: %+v", l)
	}
}
