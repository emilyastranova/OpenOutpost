//go:build !windows

package host

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Install sets this computer up as an outpost that starts by itself. It can run
// again at any time, for a newer version or after something broke, and keeps
// what is there. exe is the program to install. card is the folder on the boot
// partition with someone's answers, or "".
func Install(version, exe, card string, in io.Reader, prepare func(data string, c Card) (string, error)) error {
	if runtime.GOOS != "linux" {
		return errors.New("this is for a Raspberry Pi or another computer with Linux")
	}
	if os.Getuid() != 0 {
		return errors.New("this changes the system, so start it with sudo")
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return errors.New("this system does not use systemd. See MAINTAINING.md for how to start the outpost with the computer")
	}
	var c Card
	if card != "" {
		light("timer")
		b, err := os.ReadFile(card + "/settings.json")
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return fmt.Errorf("settings.json: %w", err)
		}
		// Most models have no clock, and start on the day the system was made.
		if m := time.Unix(c.Made, 0); time.Now().Before(m) {
			setClock(m.UnixMilli(), "")
		}
		if c.Zone != "" {
			if err := setZone(c.Zone); err != nil {
				fmt.Println("Time zone:", err)
			}
		}
	}
	fmt.Println("Putting the program in place")
	if _, err := user.Lookup("openoutpost"); err != nil {
		if _, err := run(30*time.Second, "useradd", "--system", "--user-group", "--home-dir", home, "--shell", "/usr/sbin/nologin", "openoutpost"); err != nil {
			return err
		}
	}
	uid, gid, err := owner()
	if err != nil {
		return err
	}
	if card == "" {
		if err := os.MkdirAll(home, 0o755); err != nil {
			return err
		}
		if err := adopt(in); err != nil {
			return err
		}
	}
	if err := errors.Join(os.MkdirAll(home+"/data", 0o755), os.Chown(home, uid, gid), os.Chown(home+"/data", uid, gid)); err != nil {
		return err
	}
	// One copy is for the outpost, which may replace it with a newer version.
	// The other runs as root, so the outpost must not be able to change it.
	for _, to := range []string{program, home + "/openoutpost"} {
		if err := place(exe, to); err != nil {
			return err
		}
	}
	if err := os.Chown(home+"/openoutpost", uid, gid); err != nil {
		return err
	}
	os.Remove("/usr/local/bin/openoutpost")
	if err := os.Symlink(program, "/usr/local/bin/openoutpost"); err != nil {
		fmt.Println(err)
	}

	set := load()
	if !set.Managed {
		set.Managed = managed(card != "")
	}
	if set.Network.Mode == "" {
		set.Network.Mode = Off
	}
	n := set.Network
	if card != "" {
		n = c.Network
		if err := n.Check(); err != nil {
			return err
		}
	}
	password, err := prepare(home+"/data", c)
	if err != nil {
		return err
	}
	if err := give(home+"/data", uid, gid); err != nil {
		return err
	}
	fresh := card == "" && set.Network.Mode == Off && now() == "" // a system whose Wi-Fi someone set up already stays as it is
	if err := set.save(); err != nil {
		return err
	}

	services := func() error {
		fmt.Println("Starting it with the computer")
		for f, t := range map[string]string{"openoutpost.service": serviceFile(memory()), "openoutpost-host.service": helperFile} {
			if _, err := write("/etc/systemd/system/"+f, t, 0o644); err != nil {
				return err
			}
		}
		if _, err := run(time.Minute, "systemctl", "daemon-reload"); err != nil {
			return err
		}
		if _, err := run(time.Minute, "systemctl", "enable", "openoutpost", "openoutpost-host"); err != nil {
			return err
		}
		for _, s := range []string{"openoutpost-host", "openoutpost"} {
			if _, err := run(time.Minute, "systemctl", "--no-block", "restart", s); err != nil {
				return err
			}
		}
		return nil
	}
	if card == "" {
		if err := services(); err != nil {
			return err
		}
		if err := ready(3 * time.Minute); err != nil {
			return err
		}
		finish(password, fresh && set.Managed)
		return nil
	}

	fmt.Println("Setting up the network")
	if !set.Managed {
		return errors.New("this system does not use NetworkManager, so the Wi-Fi was left as it is. Use the current Raspberry Pi OS")
	}
	h := &helper{version: version, set: set}
	if n.USB && !usbModel(read(modelFile)) {
		fmt.Println("The USB port of this model cannot be used for a cable to a computer.")
		n.USB = false
	}
	if n.Mode != Off && wifiDevice() == "" { // adapters take a moment
		time.Sleep(10 * time.Second)
	}
	if n.Mode != Off && wifiDevice() == "" {
		fmt.Println("This computer has no Wi-Fi. Use a network cable.")
	}
	h.set.Network = n
	// The helper would save what it knows over this, so it starts afterwards.
	run(time.Minute, "systemctl", "stop", "openoutpost", "openoutpost-host")
	if err := h.set.save(); err != nil {
		return err
	}
	problem := h.use(set.Network, n)
	if err := services(); err != nil {
		return err
	}
	if err := ready(5 * time.Minute); err != nil {
		return err
	}
	// The answers hold passwords, so they do not stay on the card, where every
	// computer can read them.
	if err := os.Remove(card + "/settings.json"); err != nil {
		return err
	}
	os.RemoveAll(card)
	done := sentence(n, problem)
	fmt.Println(done)
	Report(card, "OpenOutpost was set up. "+done+".\nIf you cannot reach it, put an empty file called rescue.txt on this card. The outpost then makes an open Wi-Fi when it starts.")
	light("heartbeat")
	if h.restart {
		fmt.Println("Restarting once, for the USB cable.")
		exec.Command("sync").Run()
		run(time.Minute, "systemctl", "reboot")
	}
	return nil
}

// managed reports whether NetworkManager looks after the network. When a small
// model starts for the first time, that takes a while to be there.
func managed(wait bool) bool {
	for end := time.Now().Add(3 * time.Minute); has("nmcli"); time.Sleep(3 * time.Second) {
		out, err := run(20*time.Second, "nmcli", "-t", "-f", "RUNNING", "general")
		if err == nil && strings.TrimSpace(out) == "running" {
			return true
		}
		if !wait || time.Now().After(end) {
			break
		}
	}
	return false
}

func sentence(n Network, problem string) string {
	s := ""
	if problem != "" {
		s = problem + ". "
		if n.Mode == Join && n.Own.Name != "" {
			return s + "Until then, join the Wi-Fi " + n.Own.Name + " and open http://" + AnyName + ", or http://outpost.local on an iPhone"
		}
	}
	switch n.Mode {
	case Own:
		s += "Join the Wi-Fi " + n.Own.Name + " and open http://" + AnyName + ", or http://outpost.local on an iPhone"
	case Join:
		s += "In the network " + n.Join.Name + ", open http://outpost.local"
	default:
		s += "On the same network, open http://outpost.local"
	}
	return s
}

// ready waits until the outpost answers. The first start of a small model takes
// a while.
func ready(limit time.Duration) error {
	fmt.Println("Waiting for the outpost to start")
	c := http.Client{Timeout: 5 * time.Second}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if r, err := c.Get("http://127.0.0.1/api/v1/status"); err == nil {
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if r.StatusCode == 200 {
				return nil
			}
		}
	}
	return errors.New("the outpost did not start. \"journalctl -u openoutpost\" says why")
}

func finish(password string, wifi bool) {
	fmt.Println("\nThe outpost is running, and starts with this computer. Open http://outpost.local on the same network.")
	if password != "" {
		fmt.Println("Code to set it up with (shown only once, write it down):", password)
	}
	fmt.Println("Change the Wi-Fi, clock and drive there, under Duties, This computer.")
	if wifi {
		fmt.Println("It has no Wi-Fi of its own yet.")
	}
}

// place copies the program over one that may be running.
func place(from, to string) error {
	a, err := os.Stat(from)
	if err != nil {
		return err
	}
	if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	os.Remove(to + ".new")
	out, err := os.OpenFile(to+".new", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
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
	if err == nil {
		err = os.Chmod(to+".new", 0o755)
	}
	if err == nil {
		err = os.Rename(to+".new", to)
	}
	return err
}

// give hands over the files that were made for the outpost. It does not follow
// links, as the outpost could have made them.
func give(dir string, uid, gid int) error {
	return filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

// light shows on the board how far it is: it blinks evenly while it sets up,
// and beats like a heart when it is ready.
func light(how string) {
	for _, l := range []string{"ACT", "led0"} {
		if os.WriteFile("/sys/class/leds/"+l+"/trigger", []byte(how), 0o644) == nil {
			if how == "timer" {
				os.WriteFile("/sys/class/leds/"+l+"/delay_on", []byte("150"), 0o644)
				os.WriteFile("/sys/class/leds/"+l+"/delay_off", []byte("150"), 0o644)
			}
			return
		}
	}
}

// Report leaves a note on the card, for someone who opens it on another
// computer to see why nothing works.
func Report(card, text string) {
	b := filepath.Dir(strings.TrimSuffix(card, "/"))
	os.WriteFile(b+"/openoutpost-report.txt", []byte(strings.ReplaceAll(strings.TrimSpace(text), "\n", "\r\n")+"\r\n"), 0o644)
	exec.Command("sync").Run()
}

// AskNetwork lets someone at a terminal choose the Wi-Fi.
func AskNetwork(in io.Reader, name string) (*Network, error) {
	r := bufio.NewReader(in)
	line := func(q string) string {
		fmt.Print(q + ": ")
		s, _ := r.ReadString('\n')
		return strings.TrimSpace(s)
	}
	fmt.Println("\nWhat should the Wi-Fi do?\n  1  Make its own network\n  2  Join one that is there, and make its own if that is gone\n  3  Leave it as it is")
	n := &Network{Mode: Own, Own: WiFi{Name: name}}
	switch k, _ := strconv.Atoi(line("1, 2 or 3")); k {
	case 1:
	case 2:
		n.Mode, n.Join = Join, WiFi{line("Name of the network"), line("Its password (it is visible as you type)")}
	default:
		return nil, nil
	}
	if v := line("Name for its own network [" + name + "]"); v != "" {
		n.Own.Name = v
	}
	n.Own.Password = line("Password for its own network, or nothing to let everyone in")
	n.Country = strings.ToUpper(line("Country, as two letters such as US"))
	if n.USB = usbModel(read(modelFile)) && strings.HasPrefix(strings.ToLower(line("Also use a USB cable to a computer? y or n")), "y"); n.USB {
		fmt.Println("The USB cable works after a restart.")
	}
	return n, n.Check()
}
