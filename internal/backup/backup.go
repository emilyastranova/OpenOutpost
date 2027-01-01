// Package backup copies what an outpost cannot get back from elsewhere into
// one file, and puts it in place again. The file is an ordinary zip. With a
// password it is encrypted as an OpenPGP message, which gpg can open too.
package backup

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"openoutpost/internal/carry"
	"openoutpost/internal/content"
	"openoutpost/internal/library"
	"openoutpost/internal/store"
)

const (
	format    = 1
	listName  = "backup.json"
	staging   = "restore"         // unpacked and checked, but not in place yet
	Before    = "before-restore-" // what a restore replaced, with the time
	lastFile  = "last-backup.json"
	spareRoom = 100 << 20
)

// left are parts of the data folder that a backup leaves out and a restore
// leaves alone. They are large and can be had again, or only matter here.
var left = []string{"library", "index", "covers", "kit", "cards", "updates", "incoming", staging, lastFile, "verified.json", "downloads.json", "demo-copy"}

func leftOut(name string) bool {
	return slices.Contains(left, name) || strings.HasPrefix(name, Before) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp")
}

var (
	ErrPassword = errors.New("that password does not open this backup")
	ErrLocked   = errors.New("this backup has a password")
	errDamaged  = errors.New("this backup is damaged or not complete")
	errFormat   = errors.New("this is not a backup of an outpost")
)

// About describes a backup.
type About struct {
	Format        int               `json:"format"`
	Name          string            `json:"name"`
	Code          string            `json:"code"`
	Version       string            `json:"version"`
	Made          int64             `json:"made"`
	Contributions int               `json:"contributions"`
	Library       int               `json:"library_files"`
	Files         map[string]string `json:"files"` // checksums
}

type Options struct {
	Data, Library string
	WithLibrary   bool
	Password      string
	Version       string
}

// Write makes a backup. The outpost may be running.
func Write(w io.Writer, o Options) (About, error) {
	a := About{Format: format, Version: o.Version, Made: time.Now().Unix(), Files: map[string]string{}}
	var err error
	if a.Name, a.Code, err = whose(o.Data); err != nil {
		return a, err
	}
	var lock io.WriteCloser
	if o.Password != "" {
		lock, err = openpgp.SymmetricallyEncrypt(w, []byte(o.Password), &openpgp.FileHints{IsBinary: true}, &packet.Config{DefaultCipher: packet.CipherAES256, DefaultHash: crypto.SHA256, S2KCount: 65011712})
		if err != nil {
			return a, err
		}
		w = lock
	}
	z := zip.NewWriter(w)
	add := func(name, file string, whole bool) error {
		var in io.Reader
		f, err := os.Open(file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // taken away in the meantime
		} else if err != nil {
			return err
		}
		defer f.Close()
		i, err := f.Stat()
		if err != nil {
			return err
		}
		in = f
		if strings.HasSuffix(name, ".jsonl") { // a line may just be being added
			b, err := io.ReadAll(f)
			if err != nil {
				return err
			}
			b = b[:bytes.LastIndexByte(b, '\n')+1]
			if name == "data/community/log.jsonl" {
				a.Contributions = bytes.Count(b, []byte("\n"))
			}
			in = bytes.NewReader(b)
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: i.ModTime()}
		if whole {
			h.Method = zip.Store // most of the library is compressed already
		}
		h.SetMode(i.Mode().Perm())
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		sum := sha256.New()
		if _, err := io.Copy(io.MultiWriter(out, sum), in); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		a.Files[name] = hex.EncodeToString(sum.Sum(nil))
		return nil
	}
	// The log goes first. Pictures and accounts are saved before the posts that
	// use them, so whatever is written meanwhile leaves no post without its own.
	const posts = "data/community/log.jsonl"
	if err := add(posts, filepath.Join(o.Data, "community", "log.jsonl"), false); err != nil {
		return a, err
	}
	list, err := os.ReadDir(o.Data)
	if err != nil {
		return a, err
	}
	for _, e := range list {
		if leftOut(e.Name()) {
			continue
		}
		if err := walk(o.Data, e.Name(), func(rel, file string) error {
			if "data/"+rel == posts {
				return nil
			}
			return add("data/"+rel, file, false)
		}); err != nil {
			return a, err
		}
	}
	if o.WithLibrary {
		err := walk(o.Library, ".", func(rel, file string) error {
			a.Library++
			return add("library/"+rel, file, true)
		})
		if err != nil {
			return a, err
		}
	}
	b, _ := json.MarshalIndent(a, "", " ")
	out, err := z.Create(listName)
	if err == nil {
		_, err = out.Write(b)
	}
	if err == nil {
		err = z.Close()
	}
	if err == nil && lock != nil {
		err = lock.Close()
	}
	return a, err
}

// walk visits the files in part of a folder, with names that use slashes.
func walk(root, part string, do func(rel, file string) error) error {
	err := filepath.WalkDir(filepath.Join(root, part), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if n := d.Name(); rel != "." && (n[0] == '.' || strings.HasSuffix(n, ".tmp") || strings.HasSuffix(n, ".part")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if i, err := os.Stat(p); err != nil || !i.Mode().IsRegular() { // follows links
			return nil
		}
		return do(filepath.ToSlash(rel), p)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func whose(data string) (name, code string, err error) {
	var c struct{ Name string }
	b, err := os.ReadFile(filepath.Join(data, "config.json"))
	if err != nil {
		return "", "", fmt.Errorf("there is no outpost in %s: %w", data, err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return "", "", fmt.Errorf("config.json: %w", err)
	}
	file := filepath.Join(data, "identity.json")
	if _, err := os.Stat(file); err != nil { // Load would make a new one
		return "", "", err
	}
	id, err := carry.Load(file)
	if err != nil {
		return "", "", err
	}
	return c.Name, carry.Code(id.Key), nil
}

// Whose says which outpost a data folder belongs to.
func Whose(data string) (name, code string, err error) { return whose(data) }

// Note remembers that a backup was made, and Last says when.
func Note(data string, a About) error {
	b, _ := json.Marshal(map[string]int64{"made": a.Made})
	return store.WriteFile(filepath.Join(data, lastFile), b, 0o600)
}

func Last(data string) int64 {
	var x struct{ Made int64 }
	b, _ := os.ReadFile(filepath.Join(data, lastFile))
	json.Unmarshal(b, &x)
	return x.Made
}

// Size is about how large a backup will be, without and with the library.
func Size(data, lib string) (small, whole int64) {
	sum := func(root, part string) (n int64) {
		walk(root, part, func(_, file string) error {
			if i, err := os.Stat(file); err == nil {
				n += i.Size()
			}
			return nil
		})
		return n
	}
	list, _ := os.ReadDir(data)
	for _, e := range list {
		if !leftOut(e.Name()) {
			small += sum(data, e.Name())
		}
	}
	return small, small + sum(lib, ".")
}

// --- Restoring --------------------------------------------------------------

// Unpack checks a backup and puts it next to the data, without changing
// anything yet. Take puts it in place.
func Unpack(in io.Reader, data, password string) (a About, err error) {
	dir := filepath.Join(data, staging)
	if err := Cancel(data); err != nil {
		return a, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return a, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	head := make([]byte, 4)
	if _, err := io.ReadFull(in, head); err != nil {
		return a, errFormat
	}
	in = io.MultiReader(bytes.NewReader(head), in)
	if string(head) != "PK\x03\x04" {
		if head[0]&0x80 == 0 { // every OpenPGP message starts with this bit
			return a, errFormat
		}
		if password == "" {
			return a, ErrLocked
		}
		asked := false
		m, err := openpgp.ReadMessage(in, openpgp.EntityList{}, func([]openpgp.Key, bool) ([]byte, error) {
			if asked {
				return nil, ErrPassword
			}
			asked = true
			return []byte(password), nil
		}, nil)
		if err != nil {
			if asked {
				return a, ErrPassword
			}
			return a, errFormat
		}
		in = m.UnverifiedBody // its end is only reached if nothing was changed
	}
	file := filepath.Join(dir, "backup.zip")
	size, err := save(in, file, 0o600, data, nil)
	if err != nil {
		return a, err
	}
	f, err := os.Open(file)
	if err != nil {
		return a, err
	}
	defer f.Close()
	z, err := zip.NewReader(f, size)
	if err != nil {
		return a, errDamaged
	}
	l, err := z.Open(listName)
	if err != nil {
		return a, errFormat
	}
	err = json.NewDecoder(l).Decode(&a)
	l.Close()
	if err != nil || a.Format < 1 {
		return a, errFormat
	}
	if a.Format > format {
		return a, fmt.Errorf("this backup was made by a newer version (%s). Update OpenOutpost first", a.Version)
	}
	got := 0
	for _, x := range z.File {
		if x.Name == listName {
			continue
		}
		want, listed := a.Files[x.Name]
		top, rel, _ := strings.Cut(x.Name, "/")
		first, _, _ := strings.Cut(rel, "/")
		if !listed || !filepath.IsLocal(filepath.FromSlash(x.Name)) || rel == "" || top != "data" && top != "library" || top == "data" && leftOut(first) || strings.Contains(x.Name, `\`) {
			return a, errDamaged
		}
		r, err := x.Open()
		if err != nil {
			return a, errDamaged
		}
		sum := sha256.New()
		_, err = save(r, filepath.Join(dir, filepath.FromSlash(x.Name)), x.Mode().Perm()&0o644|0o600, data, sum)
		r.Close()
		if err != nil {
			return a, err
		}
		if hex.EncodeToString(sum.Sum(nil)) != want {
			return a, errDamaged
		}
		got++
	}
	if got != len(a.Files) {
		return a, errDamaged
	}
	name, code, err := whose(filepath.Join(dir, "data"))
	if err != nil || code != a.Code {
		return a, errDamaged
	}
	a.Name = name
	f.Close()
	if err := os.Remove(file); err != nil {
		return a, err
	}
	b, _ := json.Marshal(a)
	return a, store.WriteFile(filepath.Join(dir, "about.json"), b, 0o600)
}

// save copies to a file, and stops before the drive is full.
func save(r io.Reader, file string, mode os.FileMode, data string, sum hash.Hash) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var w io.Writer = f
	if sum != nil {
		w = io.MultiWriter(f, sum)
	}
	n := int64(0)
	for {
		if free, ok := content.Free(data); ok && free < spareRoom {
			return n, errors.New("there is not enough space on this drive to unpack the backup")
		}
		m, err := io.CopyN(w, r, 32<<20)
		n += m
		if err == io.EOF {
			return n, f.Sync()
		} else if err != nil {
			var p *fs.PathError
			if errors.As(err, &p) {
				return n, err
			}
			return n, errDamaged
		}
	}
}

// Staged describes a backup that was checked and waits for a decision.
func Staged(data string) (a About, ok bool) {
	b, err := os.ReadFile(filepath.Join(data, staging, "about.json"))
	return a, err == nil && json.Unmarshal(b, &a) == nil
}

func Cancel(data string) error {
	if _, err := os.Stat(planFile(data)); err == nil {
		return errors.New("a restore has been started already. Start the outpost again to finish it")
	}
	return os.RemoveAll(filepath.Join(data, staging))
}

// plan is written before anything moves, so that a power cut in the middle
// does no harm. The next start carries on from there.
type plan struct {
	From   string `json:"from"`   // the folder with what goes in place
	Before string `json:"before"` // the folder for what was there
	Half   bool   `json:"half"`   // everything old has been moved away
}

func planFile(data string) string { return filepath.Join(data, staging, "plan.json") }

func (p plan) save(data string) error {
	b, _ := json.Marshal(p)
	if err := os.MkdirAll(filepath.Join(data, staging), 0o700); err != nil {
		return err
	}
	return store.WriteFile(planFile(data), b, 0o600)
}

func newBefore(data string) string {
	for t := time.Now(); ; t = t.Add(time.Second) {
		n := Before + t.Format("20060102-150405")
		if _, err := os.Lstat(filepath.Join(data, n)); err != nil {
			return n
		}
	}
}

// Take decides to put the checked backup in place. It happens in Finish, at
// the next start.
func Take(data string) error {
	if _, ok := Staged(data); !ok {
		return errors.New("there is no backup to restore. Upload it again")
	}
	return plan{From: staging + "/data", Before: newBefore(data)}.save(data)
}

// GoBack decides to return to what a restore replaced.
func GoBack(data, before string) error {
	if !isBefore(data, before) {
		return errors.New("that is no longer here")
	}
	if err := Cancel(data); err != nil {
		return err
	}
	return plan{From: before, Before: newBefore(data)}.save(data)
}

func isBefore(data, name string) bool {
	if !strings.HasPrefix(name, Before) || name != filepath.Base(name) {
		return false
	}
	_, _, err := whose(filepath.Join(data, name))
	return err == nil
}

// Forget deletes what a restore replaced.
func Forget(data, before string) error {
	if !isBefore(data, before) {
		return errors.New("that is no longer here")
	}
	return os.RemoveAll(filepath.Join(data, before))
}

// Earlier is what a restore replaced.
type Earlier struct {
	Folder, Name, Code string
	Time               int64
}

func Earliers(data string) (out []Earlier) {
	list, _ := os.ReadDir(data)
	for _, e := range list {
		if !strings.HasPrefix(e.Name(), Before) {
			continue
		}
		name, code, err := whose(filepath.Join(data, e.Name()))
		t, terr := time.ParseInLocation("20060102-150405", strings.TrimPrefix(e.Name(), Before), time.Local)
		if err == nil && terr == nil {
			out = append(out, Earlier{e.Name(), name, code, t.Unix()})
		}
	}
	slices.Reverse(out)
	return out
}

// Finish puts a backup in place if that was decided. It runs before anything
// else opens the data. It reports whether it did something.
func Finish(data, lib string) (bool, error) {
	b, err := os.ReadFile(planFile(data))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var p plan
	if json.Unmarshal(b, &p) != nil || !strings.HasPrefix(p.Before, Before) || !filepath.IsLocal(p.Before) || !filepath.IsLocal(filepath.FromSlash(p.From)) {
		return false, fmt.Errorf("%s is damaged. Move it elsewhere to start without restoring", planFile(data))
	}
	from, before := filepath.Join(data, filepath.FromSlash(p.From)), filepath.Join(data, p.Before)
	move := func(a, b string, skip func(string) bool) error {
		list, err := os.ReadDir(a)
		if err != nil {
			return err
		}
		for _, e := range list {
			if !skip(e.Name()) {
				if err := os.Rename(filepath.Join(a, e.Name()), filepath.Join(b, e.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if !p.Half {
		if _, err := os.Stat(from); err != nil {
			return false, err
		}
		if err := os.MkdirAll(before, 0o700); err != nil {
			return false, err
		}
		if err := move(data, before, leftOut); err != nil {
			return false, err
		}
		os.Remove(before) // only if there was nothing before
		p.Half = true
		if err := p.save(data); err != nil {
			return false, err
		}
	}
	if err := move(from, data, func(n string) bool { return leftOut(n) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if p.From == staging+"/data" {
		if err := addLibrary(filepath.Join(data, staging, "library"), lib); err != nil {
			return false, fmt.Errorf("library: %w", err)
		}
	} else if err := os.RemoveAll(from); err != nil {
		return false, err
	}
	return true, os.RemoveAll(filepath.Join(data, staging))
}

// addLibrary adds files that the library does not have. What is there stays.
func addLibrary(from, lib string) error {
	if _, err := os.Stat(from); err != nil {
		return nil
	}
	old, err := library.ReadSources(from)
	if err != nil {
		return err
	}
	now, err := library.ReadSources(lib)
	if err != nil {
		return err
	}
	err = walk(from, ".", func(rel, file string) error {
		to := filepath.Join(lib, filepath.FromSlash(rel))
		if rel == "sources.json" {
			return nil
		}
		if _, err := os.Stat(to); err == nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if os.Rename(file, to) != nil { // the library can be on another drive
			if err := copyTo(file, to); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	changed := false
	for rel, x := range old {
		if _, ok := now[rel]; !ok {
			if _, err := os.Stat(filepath.Join(lib, filepath.FromSlash(rel))); err == nil {
				now[rel], changed = x, true
			}
		}
	}
	if !changed {
		return nil
	}
	return library.WriteSources(lib, now)
}

func copyTo(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(to + ".part")
		return err
	}
	return os.Rename(to+".part", to)
}
