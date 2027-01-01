// Command build makes OpenOutpost on any computer with Go, with no network.
//
//	go run ./tools/build             a program for this machine
//	go run ./tools/build all         programs for every platform, in dist/
//	go run ./tools/build toolchains  Go itself for other computers, in toolchain/
//	go run ./tools/build kit         everything an outpost needs to start,
//	                                 repair or change others, in dist/
//	go run ./tools/build release     the kit without Go itself, for the web
//	go run ./tools/build version     say which version this is
//
// build.sh and build.cmd do the same.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var platforms = strings.Fields(`linux/amd64 linux/386 linux/arm64 linux/arm linux/riscv64 linux/mipsle linux/ppc64le
 android/arm64 windows/amd64 windows/386 windows/arm64 darwin/amd64 darwin/arm64 freebsd/amd64 freebsd/arm64 openbsd/amd64`)

// The computers people are likely to work on.
var workshops = strings.Fields(`windows/amd64 windows/arm64 darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 linux/arm`)

// Only these go into the source archive. A folder with an outpost's data and
// keys may well be sitting next to them.
var parts = strings.Fields(`.gitignore .github CONTRIBUTING.md LICENSE README.md build.cmd build.sh cmd docs docs.go go.mod go.sum internal plugins
 starter-library tools vendor web`)

// Change this before tagging a release. See docs/DEVELOPING.md.
var version = "0.1.8"

func main() {
	if v := os.Getenv("VERSION"); v != "" {
		version = v
	}
	what := ""
	if len(os.Args) > 1 {
		what = os.Args[1]
	}
	var err error
	if _, e := os.Stat("go.mod"); e != nil {
		err = fmt.Errorf("run this from the folder with go.mod")
	} else {
		switch what {
		case "":
			err = program(runtime.GOOS, runtime.GOARCH, "openoutpost"+exe(runtime.GOOS))
		case "all":
			err = all()
		case "toolchains":
			err = toolchains()
		case "kit":
			err = kit()
		case "release":
			err = sources()
		case "version":
			fmt.Println(version)
		default:
			err = fmt.Errorf("usage: build [all|toolchains|kit|release|version]")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
}

func exe(system string) string {
	if system == "windows" {
		return ".exe"
	}
	return ""
}

func run(dir string, env []string, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Dir, c.Env, c.Stderr = dir, append(os.Environ(), env...), os.Stderr
	return c.Run()
}

func program(system, arch, out string) error {
	fmt.Println("building", out)
	// GOARM=6 covers the first Raspberry Pi, softfloat covers cheap routers.
	return run(".", []string{"GOFLAGS=-mod=vendor", "GOTOOLCHAIN=local", "GOPROXY=off", "CGO_ENABLED=0",
		"GOOS=" + system, "GOARCH=" + arch, "GOARM=6", "GOMIPS=softfloat", "GO386=softfloat"},
		"go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -X main.version="+version, "-o", out, "./cmd/openoutpost")
}

func all() error {
	if err := os.RemoveAll("dist"); err != nil {
		return err
	}
	for _, p := range platforms {
		system, arch, _ := strings.Cut(p, "/")
		if err := program(system, arch, filepath.Join("dist", "openoutpost-"+version+"-"+system+"-"+arch+exe(system))); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	if err := licenses(); err != nil {
		return err
	}
	return sums()
}

// sources builds everything that comes from this source.
func sources() error {
	if err := all(); err != nil {
		return err
	}
	if err := source(filepath.Join("dist", "openoutpost-"+version+"-source.tar.gz")); err != nil {
		return err
	}
	// The history lets people merge changes they made apart from each other.
	if _, err := os.Stat(".git"); err == nil {
		if err := run(".", nil, "git", "bundle", "create", "-q", filepath.Join("dist", "openoutpost-"+version+"-history.bundle"), "HEAD"); err != nil {
			fmt.Println("no history in the kit:", err)
		}
	}
	return sums()
}

func kit() error {
	if l, _ := filepath.Glob("toolchain/go*"); len(l) == 0 {
		if err := toolchains(); err != nil {
			return err
		}
	}
	if err := sources(); err != nil {
		return err
	}
	l, err := os.ReadDir("toolchain")
	if err != nil {
		return err
	}
	for _, e := range l {
		if e.Type().IsRegular() {
			if err := copyFile(filepath.Join("toolchain", e.Name()), filepath.Join("dist", e.Name())); err != nil {
				return err
			}
		}
	}
	if err := sums(); err != nil {
		return err
	}
	fmt.Println("\nThe kit is in dist/. Copy what is inside to data/kit/ at an outpost.")
	return nil
}

func goEnv(name string) string {
	b, _ := exec.Command("go", "env", name).Output()
	return strings.TrimSpace(string(b))
}

// toolchains rebuilds the archives Go is released as, from the source that
// comes with Go. Those for Windows and Linux are the same, byte for byte, as on
// go.dev. Those for Mac lack the signature that Apple gives the Go project.
func toolchains() error {
	root := goEnv("GOROOT")
	if _, err := os.Stat(filepath.Join(root, "src", "make.bash")); err != nil {
		return fmt.Errorf("Go in %s came without its source. Use an archive from another outpost or go.dev, or put Go archives in toolchain/ yourself", root)
	}
	tmp, err := os.MkdirTemp("", "oo-go-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.MkdirAll("toolchain", 0o755); err != nil {
		return err
	}
	// Each one keeps several processors busy, and clears the results of the
	// one before, so they take turns in separate copies.
	queue := make(chan string, len(workshops))
	for _, p := range workshops {
		queue <- p
	}
	close(queue)
	hands := min(max(runtime.NumCPU()/4, 1), 3)
	fail := make(chan error, hands)
	for n := range hands {
		go func() {
			work := filepath.Join(tmp, fmt.Sprint(n), "go")
			err := os.CopyFS(work, os.DirFS(root))
			for p := range queue {
				if err != nil {
					break
				}
				if err = toolchain(root, work, p); err != nil {
					err = fmt.Errorf("Go for %s: %w", p, err)
				}
			}
			fail <- err
		}()
	}
	for range hands {
		if e := <-fail; err == nil {
			err = e
		}
	}
	return err
}

var release = regexp.MustCompile(`^go[0-9.]+\.[a-z]+-[a-z0-9]+\.(tar\.gz|zip)$`)

func toolchain(root, work, platform string) error {
	fmt.Println("building Go for", platform)
	system, arch, _ := strings.Cut(platform, "/")
	env := []string{"GOOS=" + system, "GOARCH=" + arch, "GOROOT_BOOTSTRAP=" + root, "GOROOT=", "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=", "CGO_ENABLED="}
	if arch == "arm" {
		env = append(env, "GOARM=6")
	}
	script := []string{"bash", "make.bash", "-distpack"}
	if runtime.GOOS == "windows" {
		script = []string{"cmd", "/c", "make.bat", "-distpack"}
	}
	if err := run(filepath.Join(work, "src"), env, script[0], script[1:]...); err != nil {
		return err
	}
	packed := filepath.Join(work, "pkg", "distpack")
	l, err := os.ReadDir(packed)
	if err != nil {
		return err
	}
	for _, e := range l {
		if release.MatchString(e.Name()) {
			if err := copyFile(filepath.Join(packed, e.Name()), filepath.Join("toolchain", e.Name())); err != nil {
				return err
			}
			fmt.Println("finished", e.Name())
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func source(to string) error {
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	t := tar.NewWriter(z)
	for _, p := range parts {
		err := filepath.WalkDir(p, func(name string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || strings.HasSuffix(name, ".tmp") {
				return err
			}
			i, err := d.Info()
			if err != nil {
				return err
			}
			h := &tar.Header{Name: filepath.ToSlash(name), Mode: 0o644, Size: i.Size(), ModTime: i.ModTime().Truncate(1e9), Format: tar.FormatPAX}
			if strings.HasSuffix(name, ".sh") {
				h.Mode = 0o755
			}
			if err := t.WriteHeader(h); err != nil {
				return err
			}
			in, err := os.Open(name)
			if err != nil {
				return err
			}
			defer in.Close()
			_, err = io.Copy(t, in)
			return err
		})
		if err != nil {
			return err
		}
	}
	if err := t.Close(); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Close()
}

// licenses collects the notices of Go and the libraries inside the programs,
// which have to go along with every copy.
func licenses() error {
	files := []string{}
	err := filepath.WalkDir("vendor", func(p string, d fs.DirEntry, err error) error {
		n := strings.ToUpper(d.Name())
		if err == nil && d.Type().IsRegular() && slices.ContainsFunc([]string{"LICENSE", "COPYING", "NOTICE", "PATENTS"}, func(s string) bool { return strings.HasPrefix(n, s) }) {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	slices.Sort(files)
	out, err := os.ReadFile("LICENSE")
	if err != nil {
		return err
	}
	add := func(name, p string) error {
		b, err := os.ReadFile(p)
		out = append(append(out, "\n\n===== "+name+" =====\n\n"...), b...)
		return err
	}
	for _, p := range files {
		if err := add(filepath.ToSlash(p), p); err != nil {
			return err
		}
	}
	if p := filepath.Join(goEnv("GOROOT"), "LICENSE"); fileExists(p) {
		if err := add("Go", p); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join("dist", "LICENSES.txt"), out, 0o644)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func sums() error {
	l, err := os.ReadDir("dist")
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range l {
		if e.Name() == "SHA256SUMS" {
			continue
		}
		f, err := os.Open(filepath.Join("dist", e.Name()))
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(h.Sum(nil)), e.Name())
		fmt.Printf("%8.1f MB  %s\n", float64(n)/1e6, e.Name())
	}
	return os.WriteFile(filepath.Join("dist", "SHA256SUMS"), []byte(b.String()), 0o644)
}
