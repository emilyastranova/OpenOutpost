// Package host looks after the small computer that an outpost runs on, such as
// a Raspberry Pi: its Wi-Fi, USB cable, clock, drive and power.
//
// The outpost itself has no rights over the system. A second process, the
// helper, runs as root and does the few things listed in Request, and nothing
// else. The two talk over a socket that only the outpost's own user can open.
package host

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Socket is where the helper listens.
const Socket = "/run/openoutpost/host.sock"

// Addresses of the outpost on the networks that it makes itself.
const (
	OwnIP = "10.73.0.1" // its own Wi-Fi
	USBIP = "10.73.1.1" // the USB cable
)

// Ways to use the Wi-Fi.
const (
	Own  = "own"  // make a network
	Join = "join" // use one that is there
	Off  = "off"
)

// Kept stands for a password that is there already. It is never sent out, and
// sending this back leaves it as it is.
const Kept = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"

// WiFi is a network's name and password. An open one has no password.
type WiFi struct {
	Name     string `json:"name,omitempty"`
	Password string `json:"password,omitempty"`
}

// Network is how people reach the outpost. A cable always works too.
type Network struct {
	Mode    string `json:"mode"`
	Country string `json:"country,omitempty"` // two letters, which decide the channels
	Own     WiFi   `json:"own"`               // also what it falls back to
	Join    WiFi   `json:"join"`
	Hidden  bool   `json:"hidden,omitempty"` // the network to join does not show its name
	Alone   bool   `json:"alone,omitempty"`  // do not fall back when the other network is gone
	USB     bool   `json:"usb,omitempty"`    // be a network adapter for the computer at the USB cable
}

// Card is what someone chose before the computer started for the first time.
type Card struct {
	Network
	Name string `json:"outpost,omitempty"` // of the outpost
	Code string `json:"code,omitempty"`    // to set it up with
	Zone string `json:"zone,omitempty"`
	Made int64  `json:"made,omitempty"` // when, as the clock may be far behind
}

var (
	isCountry = regexp.MustCompile(`^[A-Z]{2}$`).MatchString
	isZone    = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2}$`).MatchString
	isUUID    = regexp.MustCompile(`^[0-9A-Za-z-]{4,40}$`).MatchString
	isLocal   = regexp.MustCompile(`^[a-z0-9-]{1,63}\.local$`).MatchString
)

func plain(s string) bool {
	return !strings.ContainsFunc(s, unicode.IsControl)
}

func (w WiFi) check() error {
	switch {
	case w.Name == "":
		return errors.New("write the name of the Wi-Fi")
	case len(w.Name) > 32:
		return errors.New("the name of a Wi-Fi can have up to 32 letters")
	case !plain(w.Name):
		return errors.New("the name of the Wi-Fi goes on one line")
	case w.Password == "":
		return nil
	case len(w.Password) < 8 || len(w.Password) > 63 || strings.ContainsFunc(w.Password, func(r rune) bool { return r < ' ' || r > '~' }):
		return errors.New("a Wi-Fi password has 8 to 63 letters, numbers or signs, without accents")
	}
	return nil
}

// Check says what is wrong with the settings, for a person.
func (n Network) Check() error {
	switch n.Mode {
	case Off:
		return nil
	case Own, Join:
	default:
		return errors.New("choose what the Wi-Fi is for")
	}
	if !isCountry(n.Country) {
		return errors.New("choose the country. It decides which Wi-Fi channels are allowed")
	}
	if n.Mode == Join {
		if err := n.Join.check(); err != nil {
			return err
		}
	}
	if n.Mode == Own || !n.Alone {
		return n.Own.check()
	}
	return nil
}

// Request is everything that the helper can be asked to do.
type Request struct {
	Do      string   `json:"do"` // status, scan, network, clock, names, drives, library, disks, write, restart or off
	Network *Network `json:"network,omitempty"`
	Time    int64    `json:"time,omitempty"` // in milliseconds
	Zone    string   `json:"zone,omitempty"`
	Names   []string `json:"names,omitempty"` // that belong to the outpost, ending in .local
	Drive   string   `json:"drive,omitempty"` // the UUID of a drive for the library, or "" for the card
	Disk    string   `json:"disk,omitempty"`  // a card to write, see WriteDisk
	Size    int64    `json:"size,omitempty"`  // of what is written to it
}

type Reply struct {
	Error  string  `json:"error,omitempty"`
	Status *Status `json:"status,omitempty"`
	Seen   []Seen  `json:"seen,omitempty"`
	Drives []Drive `json:"drives,omitempty"`
	Disks  []Disk  `json:"disks,omitempty"`
}

// Seen is a Wi-Fi network in range.
type Seen struct {
	Name   string `json:"name"`
	Signal int    `json:"signal"` // in percent
	Locked bool   `json:"locked,omitempty"`
	Chan   int    `json:"chan,omitempty"`
}

type Drive struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
	Size  int64  `json:"size"`
	Used  bool   `json:"used,omitempty"` // the library is on it
}

// Disk is a memory card or USB stick that can be erased.
type Disk struct {
	ID    string   `json:"id"` // changes with the card, not only with the reader
	Model string   `json:"model,omitempty"`
	Size  int64    `json:"size"`
	Has   []string `json:"has,omitempty"` // names of what is on it
}

type Status struct {
	Version  string  `json:"version"`
	Model    string  `json:"model"`
	System   string  `json:"system"`
	Network  Network `json:"network"` // without passwords
	Managed  bool    `json:"managed"` // it can change the network
	HasWiFi  bool    `json:"has_wifi"`
	CanOwn   bool    `json:"can_own"`
	CanUSB   bool    `json:"can_usb"`
	OnUSB    bool    `json:"on_usb"` // the USB link is working
	Now      string  `json:"now"`    // what the Wi-Fi does right now: own, join, or "" for nothing
	People   int     `json:"people"` // on its own Wi-Fi
	Problem  string  `json:"problem,omitempty"`
	Changing bool    `json:"changing,omitempty"`
	Restart  bool    `json:"restart,omitempty"` // to finish a change
	Zone     string  `json:"zone"`
	Synced   bool    `json:"synced"` // the clock follows one on the Internet
	Memory   int64   `json:"memory"`
	Heat     float64 `json:"heat,omitempty"` // in °C
	LowPower bool    `json:"low_power,omitempty"`
	Library  string  `json:"library,omitempty"`  // the drive it is on
	NoDrive  bool    `json:"no_drive,omitempty"` // that drive is missing
}

// Ask sends one request to the helper.
func Ask(q Request) (Reply, error) { return ask(Socket, q) }

func ask(socket string, q Request) (r Reply, err error) {
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return r, errors.New("the part that looks after this computer does not answer")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(45 * time.Second))
	if err := json.NewEncoder(c).Encode(q); err != nil {
		return r, err
	}
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return r, errors.New("the part that looks after this computer did not answer in time")
	}
	if r.Error != "" {
		err = errors.New(r.Error)
	}
	return r, err
}

// WriteDisk erases a card and writes size bytes to it, which fill provides.
// Afterwards the card is read again and compared. checking is called before.
func WriteDisk(id string, size int64, fill func(io.Writer) error, checking func()) error {
	return writeDisk(Socket, id, size, fill, checking)
}

func writeDisk(socket, id string, size int64, fill func(io.Writer) error, checking func()) error {
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return errors.New("the part that looks after this computer does not answer")
	}
	defer c.Close()
	if err := json.NewEncoder(c).Encode(Request{Do: "write", Disk: id, Size: size}); err != nil {
		return err
	}
	in := json.NewDecoder(c)
	answer := func(limit time.Duration) error {
		var r Reply
		c.SetReadDeadline(time.Now().Add(limit))
		if err := in.Decode(&r); err != nil {
			return errors.New("the part that looks after this computer stopped answering")
		}
		if r.Error != "" {
			return errors.New(r.Error)
		}
		return nil
	}
	if err := answer(time.Minute); err != nil { // it is ready
		return err
	}
	w := &slow{c: c}
	if err := fill(w); err != nil {
		if w.err != nil { // the other side gave up, and says why
			if why := answer(10 * time.Second); why != nil {
				return why
			}
		}
		return err
	}
	if w.n != size {
		return errors.New("the image is not whole")
	}
	if err := answer(diskWait); err != nil { // everything is on the card
		return err
	}
	checking()
	return answer(3 * time.Hour)
}

// diskWait is how long a slow card may take for one piece.
const diskWait = 5 * time.Minute

type slow struct {
	c   net.Conn
	n   int64
	err error
}

func (s *slow) Write(b []byte) (int, error) {
	s.c.SetWriteDeadline(time.Now().Add(diskWait))
	n, err := s.c.Write(b)
	s.n += int64(n)
	if err != nil {
		s.err = err
	}
	return n, err
}

// Probes are the addresses that phones and computers open to find out if a
// network has a welcome page. On its own Wi-Fi the outpost answers for them.
var Probes = []string{
	"captive.apple.com",
	"connectivitycheck.gstatic.com", "connectivitycheck.android.com", "clients3.google.com", "clients1.google.com",
	"www.msftconnecttest.com", "ipv6.msftconnecttest.com", "www.msftncsi.com",
	"detectportal.firefox.com", "connectivity-check.ubuntu.com", "nmcheck.gnome.org", "network-test.debian.org",
}

// AnyName works at every outpost that makes its own Wi-Fi.
const AnyName = "outpost.internal"
