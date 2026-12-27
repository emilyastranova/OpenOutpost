//go:build !windows

package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	etc       = "/etc/openoutpost"
	nmDir     = "/etc/NetworkManager"
	connected = nmDir + "/system-connections"
	waitJoin  = 2 * time.Minute // before it falls back to its own Wi-Fi
	lookAgain = 10 * time.Minute
)

var modelFile = "/proc/device-tree/model" // tests in another computer change it

type saved struct {
	Network Network  `json:"network"`
	Names   []string `json:"names,omitempty"`
	Drive   string   `json:"drive,omitempty"`
	Managed bool     `json:"managed"`
}

type helper struct {
	version string

	card sync.Mutex // one is written at a time

	mu       sync.Mutex
	set      saved
	problem  string
	changing bool
	restart  bool
	lost     time.Time // when the other network was last seen missing
	looked   time.Time // when it was last looked for
	scanned  []Seen
}

// run starts a system program and gives what it printed.
func run(limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var fault strings.Builder
	c.Stderr = &fault
	out, err := c.Output()
	if err != nil {
		if t := strings.TrimSpace(fault.String()); t != "" {
			err = errors.New(t)
		}
		err = fmt.Errorf("%s: %w", name, err)
	}
	return string(out), err
}

func has(name string) bool { _, err := exec.LookPath(name); return err == nil }

func read(file string) string {
	b, _ := os.ReadFile(file)
	return strings.TrimSpace(strings.Trim(string(b), "\x00"))
}

// write replaces a file in one step, and does nothing if it is the same.
func write(file, text string, mode os.FileMode) (changed bool, err error) {
	if b, err := os.ReadFile(file); err == nil && string(b) == text {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".openoutpost-")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil || errors.Is(err, fs.ErrPermission) { // FAT has no modes
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	return true, err
}

func load() (s saved) {
	if b, err := os.ReadFile(etc + "/host.json"); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Print("host.json: ", err)
		}
	}
	return
}

func (s saved) save() error {
	b, _ := json.MarshalIndent(s, "", "  ")
	_, err := write(etc+"/host.json", string(b)+"\n", 0o600)
	return err
}

// Serve is the helper. It runs as root until it is stopped.
func Serve(version string) error {
	if os.Getuid() != 0 {
		return errors.New("this part has to run as root. \"sudo openoutpost setup\" starts it")
	}
	u, err := user.Lookup("openoutpost")
	if err != nil {
		return err
	}
	gid, _ := strconv.Atoi(u.Gid)
	os.MkdirAll(filepath.Dir(Socket), 0o755)
	os.Remove(Socket)
	old := syscall.Umask(0o177)
	l, err := net.Listen("unix", Socket)
	syscall.Umask(old)
	if err != nil {
		return err
	}
	if err := errors.Join(os.Chown(Socket, 0, gid), os.Chmod(Socket, 0o660)); err != nil {
		return err
	}
	h := &helper{version: version, set: load()}
	h.rescue()
	if h.set.Network.USB {
		if err := usbUp(); err != nil {
			log.Print("USB cable: ", err)
		}
	}
	if h.set.Managed {
		if err := h.fence(); err != nil {
			log.Print(err)
		}
		if changed, err := h.common(); err != nil {
			log.Print(err)
		} else if changed && !h.changing && now() == Own {
			go up(ownID, 40) // so that it reads the names again
		}
	}
	go h.watch()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(time.Minute))
			var q Request
			if json.NewDecoder(&limited{c, 64 << 10}).Decode(&q) != nil {
				return
			}
			if q.Do == "write" {
				h.write(c, q)
				return
			}
			r, err := h.do(q)
			if err != nil {
				r.Error = err.Error()
			}
			json.NewEncoder(c).Encode(r)
		}()
	}
}

type limited struct {
	c    net.Conn
	left int
}

func (l *limited) Read(b []byte) (int, error) {
	if l.left <= 0 {
		return 0, errors.New("too long")
	}
	n, err := l.c.Read(b[:min(len(b), l.left)])
	l.left -= n
	return n, err
}

func (h *helper) do(q Request) (r Reply, err error) {
	switch q.Do {
	case "status":
		s := h.status()
		r.Status = &s
	case "scan":
		r.Seen = h.scan()
	case "network":
		if q.Network == nil {
			return r, errors.New("nothing to change")
		}
		err = h.change(*q.Network)
	case "clock":
		err = setClock(q.Time, q.Zone)
	case "names":
		err = h.names(q.Names)
	case "drives":
		r.Drives, err = h.drives()
	case "library":
		err = h.library(q.Drive)
	case "disks":
		h.mu.Lock()
		used := h.set.Drive
		h.mu.Unlock()
		var l []disk
		if l, err = disks(used); err == nil {
			for _, d := range l {
				r.Disks = append(r.Disks, d.Disk)
			}
		}
	case "restart":
		log.Print("Restarting the computer, as asked.")
		later("systemctl", "reboot")
	case "off":
		log.Print("Shutting the computer down, as asked.")
		later("systemctl", "poweroff")
	default:
		err = errors.New("this helper is too old for that. Run \"sudo openoutpost setup\" again")
	}
	return
}

// later leaves time for the answer to arrive.
func later(name string, args ...string) {
	time.AfterFunc(2*time.Second, func() {
		if _, err := run(time.Minute, name, args...); err != nil {
			log.Print(err)
		}
	})
}

// --- Wi-Fi -----------------------------------------------------------------

// wifiDevice finds the Wi-Fi adapter: the built-in one, or one on USB.
func wifiDevice() string {
	l, _ := filepath.Glob("/sys/class/net/*/phy80211")
	slices.Sort(l)
	if len(l) == 0 {
		return ""
	}
	return filepath.Base(filepath.Dir(l[0]))
}

// canOwn reports whether the adapter can make a network of its own.
func canOwn(dev string) bool {
	phy, err := os.Readlink("/sys/class/net/" + dev + "/phy80211")
	if err != nil {
		return false
	}
	out, err := run(5*time.Second, "iw", "phy", filepath.Base(phy), "info")
	return err != nil || strings.Contains(out, "* AP\n") // without the tool, try it
}

func (h *helper) scan() []Seen {
	dev := wifiDevice()
	if dev == "" {
		return nil
	}
	// While it makes its own network it may not be able to look around. Then
	// what it saw before is better than nothing.
	out, err := run(25*time.Second, "nmcli", "-t", "-f", "SIGNAL,CHAN,SECURITY,SSID", "device", "wifi", "list", "ifname", dev, "--rescan", "yes")
	if err != nil {
		out, _ = run(5*time.Second, "nmcli", "-t", "-f", "SIGNAL,CHAN,SECURITY,SSID", "device", "wifi", "list", "ifname", dev, "--rescan", "no")
	}
	l := parseScan(out)
	h.mu.Lock()
	defer h.mu.Unlock()
	mine := h.set.Network.Own.Name
	l = slices.DeleteFunc(l, func(s Seen) bool { return s.Name == mine })
	if len(l) > 0 {
		h.scanned = l
	}
	return networks(slices.Clone(h.scanned))
}

// now says which of the two connections is working.
func now() string {
	out, _ := run(5*time.Second, "nmcli", "-t", "-f", "NAME,STATE", "connection", "show", "--active")
	for l := range strings.Lines(out) {
		switch strings.TrimSpace(l) {
		case joinID + ":activated":
			return Join
		case ownID + ":activated":
			return Own
		}
	}
	return ""
}

func up(id string, limit int) error {
	_, err := run(time.Duration(limit+5)*time.Second, "nmcli", "-w", strconv.Itoa(limit), "connection", "up", "id", id)
	return err
}

func down(id string) { run(15*time.Second, "nmcli", "-w", "10", "connection", "down", "id", id) }

// setCountry allows the channels of a country. Raspberry Pis keep the Wi-Fi
// off until someone has chosen one.
func setCountry(c string) error {
	var err error
	if has("raspi-config") {
		_, err = run(30*time.Second, "raspi-config", "nonint", "do_wifi_country", c)
	} else if _, err = write("/etc/modprobe.d/openoutpost.conf", "options cfg80211 ieee80211_regdom="+c+"\n", 0o644); err == nil {
		run(5*time.Second, "iw", "reg", "set", c)
	}
	run(5*time.Second, "rfkill", "unblock", "wifi")
	run(5*time.Second, "nmcli", "radio", "wifi", "on")
	return err
}

// writeNetwork writes all files for the settings, without using them yet.
func (h *helper) writeNetwork(n Network) error {
	dev := wifiDevice()
	files := map[string]string{ownID: "", joinID: "", usbID: "", winPort: "", ecmPort: ""}
	if dev != "" && n.Mode != Off {
		if n.Own.Name != "" {
			files[ownID] = ownFile(n.Own, dev, quietest(h.scanned), n.Mode == Own)
		}
		if n.Mode == Join {
			files[joinID] = joinFile(n.Join, dev, n.Hidden)
		}
	}
	if n.USB {
		for id, t := range usbFiles() {
			files[id] = t
		}
	}
	for id, text := range files {
		file := connected + "/" + id + ".nmconnection"
		if text == "" {
			if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		} else if _, err := write(file, text, 0o600); err != nil {
			return err
		}
	}
	if _, err := h.common(); err != nil {
		return err
	}
	_, err := run(10*time.Second, "nmcli", "connection", "reload")
	return err
}

// common writes what does not depend on the settings, and may be different in a
// newer version.
func (h *helper) common() (changed bool, err error) {
	x, a := write(nmDir+"/dnsmasq-shared.d/50-openoutpost.conf", dnsmasqFile, 0o644)
	y, b := write(nmDir+"/conf.d/50-openoutpost.conf", managedFile, 0o644)
	z, c := write(etc+"/hosts", hostsFile(h.set.Names), 0o644)
	if x || y || z {
		run(10*time.Second, "nmcli", "general", "reload", "conf")
	}
	return x || y || z, errors.Join(a, b, c)
}

func (h *helper) fence() error {
	dev := wifiDevice()
	if dev == "" {
		dev = "wlan0"
	}
	if has("nft") {
		c := exec.Command("nft", "-f", "-")
		c.Stdin = strings.NewReader(fence(dev))
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("nft: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	for _, rule := range [][]string{{"-i", usbLink, "-j", "REJECT"}, {"-i", dev, "-s", OwnIP + "/24", "-j", "REJECT"}} {
		if _, err := run(5*time.Second, "iptables", append([]string{"-w", "-C", "FORWARD"}, rule...)...); err != nil {
			if _, err := run(5*time.Second, "iptables", append([]string{"-w", "-I", "FORWARD", "1"}, rule...)...); err != nil {
				return err
			}
		}
	}
	return nil
}

// change checks new settings and starts to use them. The answer has to leave
// before the network goes, so the rest happens afterwards. If the other network
// cannot be joined, the outpost's own comes back.
func (h *helper) change(n Network) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.set.Network
	if !h.set.Managed {
		return errors.New("this system looks after its network in another way, so change it there")
	}
	if h.changing {
		return errors.New("the last change is not finished yet. Wait a minute")
	}
	for _, x := range []struct{ to, was *WiFi }{{&n.Own, &old.Own}, {&n.Join, &old.Join}} {
		if x.to.Password == Kept {
			if x.to.Password = x.was.Password; x.to == &n.Join && n.Join.Name != old.Join.Name {
				return errors.New("write the password of the new network")
			}
		}
	}
	if err := n.Check(); err != nil {
		return err
	}
	dev := wifiDevice()
	if dev == "" && n.Mode != Off {
		return errors.New("this computer has no Wi-Fi. Use the cable, or plug in an adapter")
	}
	if dev != "" && n.Mode != Off && (n.Mode == Own || !n.Alone) && !canOwn(dev) {
		return errors.New("this Wi-Fi adapter cannot make a network of its own")
	}
	if (n.Mode != Off || n.USB) && !has("dnsmasq") {
		return errors.New("a program is missing, which gives addresses to visitors. With Internet, run \"sudo apt install dnsmasq-base\" on this computer")
	}
	if n.USB && !usbModel(read(modelFile)) {
		return errors.New("the USB port of this model cannot do that")
	}
	h.set.Network, h.changing, h.problem = n, true, ""
	if err := h.set.save(); err != nil {
		h.set.Network, h.changing = old, false
		return err
	}
	go func() {
		time.Sleep(3 * time.Second)
		problem := h.use(old, n)
		h.mu.Lock()
		h.changing, h.problem = false, problem
		h.mu.Unlock()
	}()
	return nil
}

// use puts settings to work and says what went wrong.
func (h *helper) use(old, n Network) (problem string) {
	bad := func(what string, err error) {
		if err != nil {
			log.Print(what, ": ", err)
			if problem == "" {
				problem = what
			}
		}
	}
	if n.Mode != Off && (n.Country != old.Country || old.Mode == Off || old.Mode == "") {
		bad("The Wi-Fi country could not be set", setCountry(n.Country))
		for range 20 { // it takes a moment to wake up
			if out, _ := run(5*time.Second, "nmcli", "-t", "-f", "DEVICE,STATE", "device"); !strings.Contains(out, wifiDevice()+":unavailable") {
				break
			}
			time.Sleep(time.Second)
		}
	}
	if now() != Own {
		h.scan()
	}
	h.mu.Lock()
	err := h.writeNetwork(n)
	h.mu.Unlock()
	bad("The network settings could not be saved", err)
	if err := h.fence(); err != nil {
		log.Print(err)
	}
	if n.USB != old.USB {
		reboot, err := usbSwitch(n.USB)
		bad("The USB cable could not be set up", err)
		h.mu.Lock()
		h.restart = h.restart || reboot
		h.mu.Unlock()
	}
	switch n.Mode {
	case Off:
		run(5*time.Second, "nmcli", "radio", "wifi", "off")
	case Own:
		if err := up(ownID, 40); err != nil {
			bad("Its own Wi-Fi did not start", err)
		}
	case Join:
		h.mu.Lock()
		h.lost, h.looked = time.Time{}, time.Now()
		h.mu.Unlock()
		var err error
		for range 3 {
			if err = up(joinID, 45); err == nil {
				break
			}
			time.Sleep(3 * time.Second)
		}
		if err != nil {
			why := "It could not join " + n.Join.Name + ". Check the name and the password"
			if n.Own.Name != "" { // also if it should be left alone, as nobody could correct a typing error otherwise
				bad(why, err)
				if err := up(ownID, 40); err != nil {
					bad("Its own Wi-Fi did not start", err)
				}
			} else {
				bad(why, err)
			}
		}
	}
	return
}

// watch brings the outpost's own Wi-Fi up when the other network is gone, and
// looks for that one again while nobody is connected.
func (h *helper) watch() {
	for tick := 0; ; tick++ {
		time.Sleep(15 * time.Second)
		if tick%240 == 0 {
			keepTime()
		}
		h.mu.Lock()
		n, busy, looked, lost := h.set.Network, h.changing || !h.set.Managed, h.looked, h.lost
		h.mu.Unlock()
		if busy || n.Mode != Join || n.Alone || n.Own.Name == "" {
			continue
		}
		was := lost
		switch now() {
		case Join:
			lost = time.Time{}
		case Own:
			if time.Since(looked) < lookAgain || people() > 0 {
				continue
			}
			looked = time.Now()
			if up(joinID, 30) != nil {
				if err := up(ownID, 40); err != nil {
					log.Print(err)
				}
			}
		default:
			if lost.IsZero() {
				lost = time.Now()
			} else if time.Since(lost) > waitJoin {
				log.Printf("%s is not there, so the outpost makes its own Wi-Fi.", n.Join.Name)
				looked, lost = time.Now(), time.Time{}
				if err := up(ownID, 40); err != nil {
					log.Print(err)
				}
			}
		}
		h.mu.Lock()
		if h.lost.Equal(was) { // or the settings changed in the meantime
			h.lost, h.looked = lost, looked
		}
		h.mu.Unlock()
	}
}

// people counts who is on the outpost's own Wi-Fi.
func people() int {
	out, _ := run(5*time.Second, "iw", "dev", wifiDevice(), "station", "dump")
	n := 0
	for l := range strings.Lines(out) {
		if strings.HasPrefix(l, "Station ") {
			n++
		}
	}
	return n
}

// names tells the outpost's own networks where to find it.
func (h *helper) names(l []string) error {
	if len(l) > 25 || slices.ContainsFunc(l, func(n string) bool { return !isLocal(n) }) {
		return errors.New("these are not names of an outpost")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(l, h.set.Names) {
		h.set.Names = l
		if err := h.set.save(); err != nil {
			return err
		}
	}
	if !h.set.Managed {
		return nil
	}
	if changed, err := write(etc+"/hosts", hostsFile(l), 0o644); err != nil || !changed {
		return err
	}
	pids, _ := filepath.Glob("/run/nm-dnsmasq-*.pid")
	for _, p := range pids { // which makes it read the names again
		if pid, err := strconv.Atoi(read(p)); err == nil && pid > 1 && read(fmt.Sprintf("/proc/%d/comm", pid)) == "dnsmasq" {
			syscall.Kill(pid, syscall.SIGHUP)
		}
	}
	return nil
}

// --- Rescue ----------------------------------------------------------------

func bootDir() string {
	for _, d := range []string{"/boot/firmware", "/boot"} {
		if _, err := os.Stat(d + "/config.txt"); err == nil {
			return d
		}
	}
	return ""
}

// rescue looks for a file that someone put on the card because they cannot get
// in any more. It brings back an open Wi-Fi, and touches nothing else.
func (h *helper) rescue() {
	b := bootDir()
	if b == "" {
		return
	}
	found := false
	for _, n := range []string{"rescue", "rescue.txt", "RESCUE", "RESCUE.TXT", "rescue.txt.txt"} {
		if os.Remove(b+"/"+n) == nil {
			found = true
		}
	}
	if !found || !h.set.Managed {
		return
	}
	log.Print("There was a rescue file on the card, so the outpost makes an open Wi-Fi.")
	old := h.set.Network
	n := old
	n.Mode, n.Own.Password = Own, ""
	if n.Own.Name == "" {
		n.Own.Name = "Outpost"
	}
	if n.Country == "" {
		n.Country = "US"
	}
	h.set.Network, h.changing = n, true
	if err := h.set.save(); err != nil {
		log.Print(err)
	}
	go func() {
		problem := h.use(Network{USB: old.USB}, n)
		h.mu.Lock()
		h.changing, h.problem = false, problem
		h.mu.Unlock()
	}()
}

// --- Clock -----------------------------------------------------------------

func synced() bool {
	_, err := os.Stat("/run/systemd/timesync/synchronized")
	return err == nil
}

func setZone(z string) error {
	st, err := os.Stat("/usr/share/zoneinfo/" + z)
	if !isZone(z) || err != nil || !st.Mode().IsRegular() {
		return errors.New("this computer does not know that time zone")
	}
	if _, err := run(20*time.Second, "timedatectl", "set-timezone", z); err != nil {
		return err
	}
	return nil
}

func setClock(ms int64, zone string) error {
	if zone != "" {
		if err := setZone(zone); err != nil {
			return err
		}
	}
	if ms == 0 || synced() {
		return nil
	}
	t := time.UnixMilli(ms)
	if t.Year() < 2026 || t.Year() > 2100 {
		return errors.New("that time cannot be right")
	}
	tv := syscall.NsecToTimeval(t.UnixNano())
	if err := syscall.Settimeofday(&tv); err != nil {
		return err
	}
	if has("hwclock") { // a Raspberry Pi 5 has a clock that can have a battery
		run(5*time.Second, "hwclock", "--systohc")
	}
	keepTime()
	return nil
}

// keepTime writes the time down, so that the clock goes on from there after a
// power cut and not from the day the system was made.
func keepTime() {
	const f = "/var/lib/systemd/timesync/clock"
	if t := time.Now(); t.Year() >= 2026 {
		if os.Chtimes(f, t, t) == nil {
			return
		}
	}
	if has("fake-hwclock") {
		run(5*time.Second, "fake-hwclock", "save")
	}
}

func zone() string {
	l, _ := os.Readlink("/etc/localtime")
	_, z, _ := strings.Cut(l, "zoneinfo/")
	return z
}

// --- State -----------------------------------------------------------------

func memory() int64 {
	for l := range strings.Lines(read("/proc/meminfo")) {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "MemTotal:" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n << 10
		}
	}
	return 0
}

func system() string {
	for l := range strings.Lines(read("/etc/os-release")) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

func (h *helper) status() Status {
	h.mu.Lock()
	n := h.set.Network
	s := Status{Version: h.version, Managed: h.set.Managed, Problem: h.problem, Changing: h.changing, Restart: h.restart, Library: h.set.Drive}
	h.mu.Unlock()
	n.Own.Password, n.Join.Password = hide(n.Own.Password), hide(n.Join.Password)
	s.Network, s.Model, s.System, s.Zone, s.Synced, s.Memory = n, read(modelFile), system(), zone(), synced(), memory()
	if s.Model == "" {
		s.Model = read("/sys/class/dmi/id/product_name")
	}
	if dev := wifiDevice(); dev != "" {
		s.HasWiFi, s.CanOwn = true, canOwn(dev)
	}
	s.CanUSB = usbModel(s.Model)
	s.OnUSB = read("/sys/class/net/"+winPort+"/carrier") == "1" || read("/sys/class/net/"+ecmPort+"/carrier") == "1"
	if s.Managed {
		if s.Now = now(); s.Now == Own {
			s.People = people()
		}
	}
	if t, err := strconv.ParseFloat(read("/sys/class/thermal/thermal_zone0/temp"), 64); err == nil {
		s.Heat = t / 1000
	}
	if v, err := strconv.ParseUint(strings.TrimPrefix(read("/sys/devices/platform/soc/soc:firmware/get_throttled"), "0x"), 16, 64); err == nil {
		s.LowPower = v&(1|1<<16) != 0
	}
	s.NoDrive = s.Library != "" && !mounted(driveDir)
	return s
}

// hide says that there is a password, and nothing about it.
func hide(p string) string {
	if p != "" {
		return Kept
	}
	return ""
}

// --- Drive -----------------------------------------------------------------

func mounted(dir string) bool {
	return strings.Contains(read("/proc/self/mounts"), " "+dir+" ")
}

type blockDevice struct {
	UUID, Fstype, Label, Path string
	Size                      int64
	Mountpoints               []string
	Children                  []blockDevice
}

func (h *helper) drives() (l []Drive, err error) {
	out, err := run(10*time.Second, "lsblk", "-J", "-b", "-o", "UUID,FSTYPE,LABEL,PATH,SIZE,MOUNTPOINTS")
	if err != nil {
		return nil, err
	}
	var all struct{ Blockdevices []blockDevice }
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return nil, err
	}
	h.mu.Lock()
	used := h.set.Drive
	h.mu.Unlock()
	return pickDrives(all.Blockdevices, used), nil
}

const smallest = 256 << 20 // smaller ones are for something else

// pickDrives leaves out whatever the system itself uses.
func pickDrives(all []blockDevice, used string) (l []Drive) {
	for _, d := range all {
		l = append(l, pickDrives(d.Children, used)...)
		busy := slices.ContainsFunc(d.Mountpoints, func(m string) bool { return m != "" && m != driveDir && !strings.HasPrefix(m, "/media/") })
		if d.UUID != "" && isUUID(d.UUID) && slices.Contains(driveKinds, d.Fstype) && !busy && d.Size >= smallest {
			l = append(l, Drive{ID: d.UUID, Label: d.Label, Kind: d.Fstype, Size: d.Size, Used: d.UUID == used})
		}
	}
	return
}

// library moves the library to a drive, or back to the card. It copies nothing.
func (h *helper) library(id string) error {
	const unit = "/etc/systemd/system/srv-openoutpost.mount"
	reload := func() error { _, err := run(20*time.Second, "systemctl", "daemon-reload"); return err }
	leave := func() {
		run(30*time.Second, "systemctl", "disable", "srv-openoutpost.mount")
		os.Remove(unit)
		reload()
	}
	if id == "" {
		if _, err := write(etc+"/service", "", 0o644); err != nil {
			return err
		}
		leave()
	} else {
		l, err := h.drives()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(l, func(d Drive) bool { return d.ID == id })
		if i < 0 {
			return errors.New("that drive is not there any more")
		}
		uid, gid, err := owner()
		if err != nil {
			return err
		}
		// Below the drive is an empty folder that nobody can write to. So a
		// missing drive means an empty library, and not a full card.
		if !mounted(driveDir) {
			if err := os.MkdirAll(onDrive, 0o755); err != nil {
				return err
			}
		} else if _, err := run(30*time.Second, "umount", "-l", driveDir); err != nil {
			return err
		}
		if _, err := write(unit, mountFile(id, l[i].Kind, uid, gid), 0o644); err != nil {
			return err
		}
		if err := reload(); err != nil {
			return err
		}
		if _, err := run(40*time.Second, "systemctl", "start", "srv-openoutpost.mount"); err != nil {
			leave()
			return errors.New("that drive could not be opened. It may be damaged, or it was not removed safely from another computer")
		}
		if err = os.MkdirAll(onDrive, 0o755); err == nil && l[i].Kind != "vfat" && l[i].Kind != "exfat" && l[i].Kind != "ntfs" {
			// Someone could have put a link there that leads out of the drive.
			if st, serr := os.Lstat(onDrive); serr != nil || !st.IsDir() {
				err = errors.New("not a folder")
			} else {
				err = os.Lchown(onDrive, uid, gid)
			}
		}
		if err != nil {
			leave()
			return errors.New("nothing can be written to that drive")
		}
		if _, err := write(etc+"/service", "LIBRARY=\""+onDrive+"\"\n", 0o644); err != nil {
			return err
		}
		run(20*time.Second, "systemctl", "enable", "srv-openoutpost.mount")
	}
	h.mu.Lock()
	h.set.Drive = id
	err := h.set.save()
	h.mu.Unlock()
	later("systemctl", "restart", "openoutpost")
	return err
}

func owner() (uid, gid int, err error) {
	u, err := user.Lookup("openoutpost")
	if err != nil {
		return 0, 0, err
	}
	uid, _ = strconv.Atoi(u.Uid)
	gid, _ = strconv.Atoi(u.Gid)
	return
}
