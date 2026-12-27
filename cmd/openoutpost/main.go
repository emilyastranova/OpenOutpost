// Command openoutpost runs an offline knowledge hub: a reference library, a
// community board and a web interface, in one file with nothing to install.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"openoutpost/internal/announce"
	"openoutpost/internal/carry"
	"openoutpost/internal/host"
	"openoutpost/internal/library"
	_ "openoutpost/internal/names"
	"openoutpost/internal/plugins"
	"openoutpost/internal/self"
	"openoutpost/internal/server"
	"openoutpost/internal/zim"
)

var version = "dev"

const announceName = "outpost.local" // the certificate has it too

const usage = `OpenOutpost, an offline knowledge hub

  openoutpost [serve]              start the outpost
  openoutpost setup                make this Raspberry Pi or Linux computer an outpost
                                   that starts by itself (with sudo)
  openoutpost password             set the operator password
  openoutpost get [NAME...]        list or download Wikipedia and other references
  openoutpost index [NAME...]      make archives searchable word by word
  openoutpost source FILE URL      record where a library file came from
  openoutpost backup FILE          back up everything but the library, also while
                                   the outpost runs (-with-library, -secret FILE)
  openoutpost restore FILE         put a backup in place (stop the outpost first)
  openoutpost check                check library files for damage or changes
  openoutpost verify FILE          check a parcel and say who packed it
  openoutpost plugin NAME          create a new plugin to start from
  openoutpost lang CODE            write a file for translating the site, such as fr
  openoutpost demo                 add sample content (stop the outpost first)
  openoutpost demo remove          take the sample content away again
  openoutpost linktest [KIND]      pretend to be two radios or a cable, to try a link
  openoutpost version

Options (put them after the command):
  -data DIR      where everything is kept (default "data")
  -library DIR   reference files (default DATA/library)
  -http ADDR     web address (default ":8080")
  -https ADDR    secure web address, "" to turn off (default ":8443")
  -name NAME     name of this outpost
  -announce=false  do not answer for outpost.local on the network
  -proxy ADDR    a web server in front of this one, such as 127.0.0.1
  -secret FILE   with backup and restore: a file with the password
  -with-library  with backup: library files too
  -demo TIME     a public demo without an operator that starts over this often,
                 such as 6h. What is in DIR stays as it is
`

func main() {
	log.SetFlags(log.Ltime)
	cmd, args := "serve", self.Args()
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	fl.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	data := fl.String("data", "data", "")
	libDir := fl.String("library", "", "")
	httpAddr := fl.String("http", ":8080", "")
	httpsAddr := fl.String("https", ":8443", "")
	name := fl.String("name", "", "")
	tell := fl.Bool("announce", true, "")
	every := fl.Duration("demo", 0, "")
	proxies := fl.String("proxy", "", "")
	secret := fl.String("secret", "", "")
	withLib := fl.Bool("with-library", false, "")
	card := fl.String("card", "", "")
	fl.Parse(args)
	if *libDir == "" {
		*libDir = filepath.Join(*data, "library")
	}

	var err error
	switch cmd {
	case "serve":
		var known []netip.Prefix
		if known, err = server.ParseProxies(*proxies); err != nil {
			err = fmt.Errorf("-proxy: %w", err)
			break
		}
		err = serve(*data, *libDir, *httpAddr, *httpsAddr, *name, *tell, *every, known)
	case "setup":
		err = setup(*card)
	case "host":
		err = helper()
	case "password":
		err = password(*data)
	case "source":
		if fl.NArg() != 2 {
			err = errors.New("usage: openoutpost source FILE URL")
		} else {
			err = source(*libDir, fl.Arg(0), fl.Arg(1))
		}
	case "backup":
		if fl.NArg() != 1 {
			err = errors.New("usage: openoutpost backup [-secret FILE] [-with-library] FILE")
		} else {
			err = makeBackup(*data, *libDir, *secret, *withLib, fl.Arg(0))
		}
	case "restore":
		if fl.NArg() != 1 {
			err = errors.New("usage: openoutpost restore [-secret FILE] FILE")
		} else {
			err = restoreBackup(*data, *libDir, *secret, *httpAddr, fl.Arg(0))
		}
	case "check":
		err = check(*libDir)
	case "get":
		err = get(*data, *libDir, fl.Args())
	case "index":
		err = index(*data, *libDir, fl.Args())
	case "verify":
		if fl.NArg() != 1 {
			err = errors.New("usage: openoutpost verify FILE.parcel")
		} else {
			err = verify(fl.Arg(0))
		}
	case "demo":
		err = demo(*data, *libDir, fl.Arg(0))
	case "plugin":
		if fl.NArg() != 1 {
			err = errors.New("usage: openoutpost plugin NAME")
		} else if err = plugins.Scaffold(filepath.Join(*data, "plugins"), fl.Arg(0)); err == nil {
			fmt.Printf("Created %s\nTurn it on from the operator page.\n", filepath.Join(*data, "plugins", fl.Arg(0)))
		}
	case "lang":
		if fl.NArg() != 1 {
			err = errors.New("usage: openoutpost lang CODE, such as fr or pt-BR")
		} else {
			err = language(*data, fl.Arg(0))
		}
	case "linktest":
		err = linkTest(fl.Arg(0))
	case "version":
		fmt.Println(version)
	case "help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "openoutpost:", err)
		os.Exit(1)
	}
}

// verify reads a whole parcel without storing any of it.
func verify(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	p, err := carry.Open(f)
	if err != nil {
		return err
	}
	bad, from := 0, map[string]int{}
	for {
		x, r, err := p.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if x.Kind == carry.Items && p.ByRunner() {
			b, err := io.ReadAll(io.LimitReader(r, carry.MaxItems))
			if err != nil {
				return fmt.Errorf("%s: %w", x.Path, err)
			}
			lines, err := carry.DecodeLines(b)
			if err != nil {
				return err
			}
			for _, l := range lines {
				var i carry.Item
				if l.Open("item", &i) != nil {
					bad++
				} else {
					from[i.Outpost+" ("+carry.Code(l.Key)+")"]++
				}
			}
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			return fmt.Errorf("%s: %w", x.Path, err)
		}
		if x.Kind == carry.Library || x.Kind == carry.Program {
			if c, key, ok := x.Origin(); ok {
				fmt.Printf("%s, first added by %s (%s)\n", x.Path, c.Outpost, carry.Code(key))
			} else {
				fmt.Printf("%s, with no proof of where it came from\n", x.Path)
			}
		}
	}
	if p.ByRunner() {
		fmt.Printf("A runner's device put this parcel together on %s. The outposts that wrote these things signed them:\n", time.Unix(p.Made, 0).Format("2 January 2006"))
		for _, k := range slices.Sorted(maps.Keys(from)) {
			fmt.Printf("  %d from %s\n", from[k], k)
		}
		if bad > 0 {
			return fmt.Errorf("%d more have a wrong signature. Outposts leave them out", bad)
		}
		return nil
	}
	fmt.Printf("Nothing in this parcel was changed. It holds %d contributions and was packed by %s on %s.\nIts code is %s. Compare that with the code the outpost's operator gives you.\n",
		p.Count, p.Outpost, time.Unix(p.Made, 0).Format("2 January 2006"), carry.Code(p.Key))
	return nil
}

func pluginDirs(data string) []string {
	return []string{filepath.Join(data, "plugins")} // the rest are inside the program
}

func demo(data, libDir, what string) error {
	s, err := server.New(server.Options{DataDir: data, LibraryDir: libDir, PluginDirs: pluginDirs(data), Version: version, Idle: true})
	if err != nil {
		return err
	}
	defer s.Close()
	switch what {
	case "":
		if err := s.AddDemo(); err != nil {
			return err
		}

		if s.FirstPassword != "" {
			fmt.Println("Operator password (shown only once, write it down):", s.FirstPassword)
		}
		fmt.Println("Added sample content. Take it away again with: openoutpost demo remove")
	case "remove":
		if err := s.RemoveDemo(); err != nil {
			return err
		}
		fmt.Println("Removed the sample content.")
	default:
		return errors.New("usage: openoutpost demo [remove]")
	}
	return nil
}

// publicDemo prepares the copy that a public demo runs on.
func publicDemo(data, libDir string) (string, error) {
	if _, err := os.Stat(filepath.Join(data, "config.json")); os.IsNotExist(err) {
		if err := demo(data, libDir, ""); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	to, err := server.CopyForDemo(data)
	if err != nil {
		return "", err
	}
	s, err := server.New(server.Options{DataDir: to, LibraryDir: libDir, PluginDirs: pluginDirs(to), Version: version, Idle: true})
	if err != nil {
		return "", err
	}
	defer s.Close()
	return to, s.RenewDemo()
}

func serve(data, libDir, httpAddr, httpsAddr, name string, tell bool, every time.Duration, proxies []netip.Prefix) (err error) {
	again := false
	if every != 0 {
		if every < 10*time.Minute || every > 7*24*time.Hour || every%time.Minute != 0 {
			return errors.New("-demo is how often it starts over, such as 6h. It can be from 10m to 168h")
		}
		if data, err = publicDemo(data, libDir); err != nil {
			return err
		}
		tell = false
	}
	_, webPort, _ := net.SplitHostPort(httpAddr)
	port := ""
	if httpsAddr != "" {
		_, p, err := net.SplitHostPort(httpsAddr)
		if err != nil {
			return fmt.Errorf("-https: %w", err)
		}
		port = p
	}
	restart := make(chan bool, 1)
	var askHost func(host.Request) (host.Reply, error)
	var writeDisk func(string, int64, func(io.Writer) error, func()) error
	if os.Getenv("OPENOUTPOST_HOST") != "" && every == 0 {
		askHost, writeDisk = host.Ask, host.WriteDisk
	}
	names := &answering{on: map[string]*announce.Responder{}}
	defer names.set(nil)
	s, err := server.New(server.Options{DataDir: data, LibraryDir: libDir, PluginDirs: pluginDirs(data), Name: name, Version: version, HTTPPort: webPort, HTTPSPort: port, Unlisted: !tell,
		Restart: func() { restart <- true }, Host: askHost, WriteDisk: writeDisk, Named: names.also, Proxies: proxies, Demo: every, Idle: every != 0})
	if err != nil {
		return err
	}
	defer func() {
		s.Close()
		if again {
			err = startAgain()
		}
	}()

	h := s.Handler()
	mk := func() *http.Server {
		return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10,
			// Browsers probe untrusted certificates constantly. Not worth logging.
			ErrorLog: log.New(quiet{}, "", 0)}
	}
	fail := make(chan error, 2)
	plain := mk()
	l, err := net.Listen("tcp", httpAddr)
	if err != nil {
		return err
	}
	go func() { fail <- plain.Serve(l) }()
	servers := []*http.Server{plain}
	var extra []string
	if httpsAddr != "" {
		ca, err := s.Authority()
		if err != nil {
			return err
		}
		extra = ca.Extra()
		tl, err := net.Listen("tcp", httpsAddr)
		if err != nil {
			return err
		}
		sec := mk()
		sec.TLSConfig = ca.TLS()
		go func() { fail <- sec.ServeTLS(tl, "", "") }()
		servers = append(servers, sec)
	}

	fmt.Println("OpenOutpost is running. Open one of these:")
	_, p, _ := net.SplitHostPort(l.Addr().String())
	fmt.Printf("  http://localhost%s\n", tail(p, "80"))
	host, _, _ := net.SplitHostPort(httpAddr)
	ip := net.ParseIP(host)
	if everywhere := host == "" || ip != nil && ip.IsUnspecified(); everywhere {
		ip = nil
		addrs, _ := net.InterfaceAddrs()
		if len(addrs) == 0 { // Android keeps the list to itself
			tell = false // which also takes the list
			if ip := ownAddress(); ip != nil {
				fmt.Printf("  http://%s%s\n", ip, tail(p, "80"))
				if httpsAddr != "" {
					fmt.Printf("  https://%s%s (for the app and passkeys)\n", ip, tail(port, "443"))
				}
			}
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
				fmt.Printf("  http://%s:%s\n", n.IP, p)
			}
		}
	}
	if tell && httpsAddr != "" && (ip == nil && host != "localhost" || ip != nil && !ip.IsLoopback()) {
		names.start(ip)
		names.also(extra)
		fmt.Printf("  http://%s%s (open this first on every device)\n", announceName, tail(p, "80"))
		fmt.Printf("  https://%s%s (for the app and passkeys, once a device is set up)\n", s.Address(), tail(port, "443"))
	}
	if every != 0 {
		fmt.Printf("\nThis is a public demo. It starts over every %s, and also when you restart it.\n", s.DemoEvery())
	} else if s.FirstPassword != "" {
		fmt.Printf("\nOperator password (shown only once, write it down): %s\nChange it any time with: openoutpost password\n", s.FirstPassword)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var reset <-chan time.Time
	if every != 0 {
		reset = time.After(every)
	}
	select {
	case err := <-fail:
		return err
	case <-ctx.Done():
	case <-reset:
		again = true
		log.Print("The demo starts over.")
	case again = <-restart:
		fmt.Println("Starting again with the new version.")
	}
	end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, x := range servers {
		x.Shutdown(end)
	}
	return nil
}

// answering keeps the outpost reachable at its names ending in .local.
type answering struct {
	mu      sync.Mutex
	started bool
	ip      net.IP
	on      map[string]*announce.Responder
}

func (a *answering) start(ip net.IP) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.started, a.ip = true, ip
}

// also sets which names to answer for besides the usual one.
func (a *answering) also(names []string) { a.set(append([]string{announceName}, names...)) }

func (a *answering) set(names []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started {
		return
	}
	for n, r := range a.on {
		if !slices.Contains(names, n) {
			r.Close()
			delete(a.on, n)
		}
	}
	for _, n := range names {
		if a.on[n] == nil && strings.HasSuffix(n, ".local") {
			a.on[n] = announce.Start(n, a.ip)
		}
	}
}

type quiet struct{}

func (quiet) Write(b []byte) (int, error) {
	if !strings.Contains(string(b), "TLS handshake error") {
		log.Print(strings.TrimSpace(string(b)))
	}
	return len(b), nil
}

func password(data string) error {
	fmt.Print("New operator password (it will be visible as you type): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return err
	}
	if err := server.SetPassword(data, strings.TrimSpace(line)); err != nil {
		return err
	}
	fmt.Println("Saved. Restart the outpost for it to take effect.")
	return nil
}

// source records a file's origin and checksum in sources.json.
func source(dir, file, origin string) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%s is not inside the library folder %s", file, dir)
	}
	sum, err := library.HashFile(abs)
	if err != nil {
		return err
	}
	m, err := library.ReadSources(dir)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	i := m[rel]
	i.Origin, i.SHA256, i.Retrieved = origin, sum, time.Now().Format("2006-01-02")
	m[rel] = i
	if err := library.WriteSources(dir, m); err != nil {
		return err
	}
	fmt.Printf("Recorded %s\n  from   %s\n  sha256 %s\n", rel, origin, sum)
	return nil
}

func check(dir string) error {
	m, err := library.ReadSources(dir)
	if err != nil {
		return err
	}
	bad := 0
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if want := m[rel].SHA256; want != "" {
			sum, err := library.HashFile(p)
			switch {
			case err != nil:
				fmt.Printf("ERROR    %s: %v\n", rel, err)
				bad++
			case !strings.EqualFold(sum, want):
				fmt.Printf("CHANGED  %s\n", rel)
				bad++
			default:
				fmt.Printf("ok       %s\n", rel)
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(p), ".zim") {
			a, err := zim.Open(p)
			if err == nil {
				err = a.Check()
				a.Close()
			}
			if err != nil {
				fmt.Printf("DAMAGED  %s: %v\n", rel, err)
				bad++
			} else {
				fmt.Printf("ok       %s (built-in checksum only)\n", rel)
			}
		}
		return nil
	})
	if err == nil && bad > 0 {
		err = fmt.Errorf("%d file(s) need attention", bad)
	}
	return err
}

// ownAddress is the one this computer would use to reach others, or nil. It
// sends nothing: connecting with UDP only chooses where to send from.
func ownAddress() net.IP {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP
	}
	return nil
}

// tail is a port at the end of an address, unless it is the usual one.
func tail(port, usual string) string {
	if port == usual {
		return ""
	}
	return ":" + port
}
