package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/search"
)

func gigabytes(n int64) string {
	if n < 1e9 {
		return fmt.Sprintf("%d MB", n/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// get downloads archives from Kiwix, or lists what is worth having.
func get(data, dir string, ids []string) error {
	if len(ids) == 0 {
		for _, g := range content.Essentials {
			fmt.Printf("\n%s\n", g.Title)
			for _, i := range g.Items {
				t := i.Title
				if i.Edition != "" {
					t += ", " + strings.ToLower(i.Edition)
				}
				fmt.Printf("  %-44s %9s  %s\n", i.ID(), gigabytes(i.Bytes), t)
			}
		}
		fmt.Println("\nSets")
		for _, p := range content.Presets {
			fmt.Printf("  %-44s %9s  %s. %s\n", p.ID, gigabytes(p.Bytes()), p.Title, p.For)
		}
		if free, ok := content.Free(existing(dir)); ok {
			fmt.Printf("\n%s free. ", gigabytes(free))
		}
		fmt.Println("Download with: openoutpost get NAME...")
		return nil
	}
	lib, err := library.Open(dir, filepath.Join(data, "verified.json"))
	if err != nil {
		return err
	}
	var want []string
	for _, id := range ids {
		set := []string{id}
		for _, p := range content.Presets {
			if p.ID == id {
				set = p.Items
			}
		}
		want = append(want, set...)
	}
	// Interrupted downloads continue when the same command is given again.
	queue := filepath.Join(data, "get.json")
	m := content.NewManager(content.Kiwix(), lib, dir, queue)
	for _, id := range want {
		i, _ := content.Find(id)
		m.Add(id, i.Title, i.Bytes, false)
	}
	m.Start()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt)
	reported := map[string]bool{}
	for {
		left, failed := 0, 0
		for _, j := range m.Jobs() {
			switch j.State {
			case content.Done, content.Failed:
				if j.State == content.Failed {
					failed++
				}
				if !reported[j.ID] {
					reported[j.ID] = true
					if j.State == content.Done {
						fmt.Printf("\r\033[KAdded %s\n", j.ID)
					} else {
						fmt.Printf("\r\033[KFailed %s: %s\n", j.ID, j.Error)
					}
				}
			case content.Downloading:
				left++
				fmt.Printf("\r\033[K%s  %s of %s, %d%% %s", j.ID, gigabytes(j.Got), gigabytes(j.Bytes), j.Percent(), j.Left())
			case content.Checking:
				left++
				fmt.Printf("\r\033[K%s  checking", j.ID)
			default:
				left++
			}
		}
		if left == 0 {
			m.Stop()
			if failed > 0 {
				return fmt.Errorf("%d download(s) failed", failed)
			}
			os.Remove(queue)
			fmt.Println("If the outpost is running, press Scan for new files on its operator page.")
			return nil
		}
		select {
		case <-quit:
			m.Stop()
			fmt.Println("\nStopped. Give the same command again to continue.")
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// existing finds the nearest folder that is already there.
func existing(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

// index builds full-text indexes for archives.
func index(data, dir string, names []string) error {
	lib, err := library.Open(dir, filepath.Join(data, "verified.json"))
	if err != nil {
		return err
	}
	pick := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSuffix(filepath.Base(n), ".zim")
		if _, ok := lib.Archive(n); !ok {
			return fmt.Errorf("there is no archive called %s", n)
		}
		pick[n] = true
	}
	for _, z := range lib.Archives() {
		if len(pick) > 0 && !pick[z.Name] {
			continue
		}
		out := filepath.Join(data, "index", z.Name+".idx")
		begun := time.Now()
		err := search.BuildArchive(z.Zim, out+".new", func(done, total int) {
			fmt.Printf("\r\033[K%s  %d%%", z.Name, done*100/max(1, total))
		}, func() bool { return false })
		if err == nil {
			err = os.Rename(out+".new", out)
		}
		if err != nil {
			return err
		}
		st, err := os.Stat(out)
		if err != nil {
			return err
		}
		fmt.Printf("\r\033[KIndexed %s in %s, using %s\n", z.Title, time.Since(begun).Round(time.Second), gigabytes(st.Size()))
	}
	fmt.Println("If the outpost is running, press Scan for new files on its operator page.")
	return nil
}
