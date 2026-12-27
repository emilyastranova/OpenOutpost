package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Nothing is written after Close, and a long check does not hold it up.
func TestClose(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(64 << 30); err != nil { // takes minutes to read
		f.Close()
		t.Skip("no room for a large file: ", err)
	}
	f.Close()
	if err := WriteSources(dir, map[string]SourceInfo{"large.bin": {Origin: "https://x.example", SHA256: strings.Repeat("0", 64)}}); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "verified.json")
	l, err := Open(dir, cache)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	begin := time.Now()
	l.Close()
	if d := time.Since(begin); d > 5*time.Second {
		t.Error("closing took", d)
	}
	if !l.scan.TryLock() {
		t.Fatal("the check still runs")
	}
	l.scan.Unlock()
	if _, err := os.Stat(cache); err == nil {
		t.Error("an unfinished check was noted")
	}
	l.background(func() { t.Error("a job began after closing") })
}
