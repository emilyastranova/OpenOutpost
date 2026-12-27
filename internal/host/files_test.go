package host

import (
	"strings"
	"testing"
)

func holds(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q in\n%s", w, body)
		}
	}
}

func TestCheck(t *testing.T) {
	own := WiFi{"Outpost", ""}
	for _, c := range []struct {
		n  Network
		ok bool
	}{
		{Network{Mode: Off}, true},
		{Network{}, false},
		{Network{Mode: Own, Own: own, Country: "US"}, true},
		{Network{Mode: Own, Own: own}, false},
		{Network{Mode: Own, Own: WiFi{"Outpost", "short"}, Country: "US"}, false},
		{Network{Mode: Own, Own: WiFi{"Outpost", "eightlet"}, Country: "US"}, true},
		{Network{Mode: Own, Own: WiFi{"Outpost", "contraseña"}, Country: "US"}, false},
		{Network{Mode: Own, Own: WiFi{"Out\npost", ""}, Country: "US"}, false},
		{Network{Mode: Own, Own: WiFi{strings.Repeat("a", 33), ""}, Country: "US"}, false},
		{Network{Mode: Join, Own: own, Country: "US"}, false},
		{Network{Mode: Join, Own: own, Join: WiFi{"Home", "password"}, Country: "US"}, true},
		{Network{Mode: Join, Join: WiFi{"Home", "password"}, Country: "US"}, false},
		{Network{Mode: Join, Join: WiFi{"Home", "password"}, Country: "US", Alone: true}, true},
		{Network{Mode: Own, Own: own, Country: "../"}, false},
	} {
		if err := c.n.Check(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.n, err)
		}
	}
}

func TestNetworkFiles(t *testing.T) {
	open := ownFile(WiFi{"Cafe; é", ""}, "wlan0", 11, true)
	holds(t, open, "mode=ap", "channel=11", "ssid=67;97;102;101;59;32;195;169;\n", "address1=10.73.0.1/24", "method=shared", "autoconnect=true")
	if strings.Contains(open, "wifi-security") {
		t.Error("an open network has no security")
	}
	holds(t, ownFile(WiFi{"A", ` back\slash`}, "wlan0", 1, false), "psk=\\sback\\\\slash\n", "proto=rsn;", "autoconnect=false")
	holds(t, joinFile(WiFi{"Home", "password"}, "wlan0", true), "mode=infrastructure", "hidden=true", "psk=password")
	u := usbFiles()
	holds(t, u[usbID], "type=bridge", "address1=10.73.1.1/24")
	holds(t, u[winPort], "interface-name=usbwin0", "master=usb0")
	h := hostsFile([]string{"moab-abcd.local", "outpost.local"})
	holds(t, h, "10.73.0.1 outpost.internal outpost.local moab-abcd.local\n", "10.73.1.1 outpost.internal outpost.local moab-abcd.local\n", "10.73.0.1 captive.apple.com")
	if strings.Contains(h, "10.73.1.1 captive") {
		t.Error("a computer at the cable has its own Internet")
	}
	holds(t, serviceFile(512<<20), "GOMEMLIMIT=204MiB", "-http :80 -https :443")
	holds(t, mountFile("ABCD-1234", "vfat", 990, 991), "uid=990,gid=991", "nosuid")
	if strings.Contains(mountFile("a-b", "ext4", 990, 991), "uid=") {
		t.Error("ext4 knows owners")
	}
}

func TestScan(t *testing.T) {
	l := parseScan("80:6:WPA2:Home\n40:1::Open\\: one\n90:6:WPA2:Home\n30:11:WPA2:\n\n")
	if len(l) != 4 || l[1].Name != "Open: one" || l[1].Locked || !l[0].Locked {
		t.Fatal(l)
	}
	if c := quietest(l); c != 11 {
		t.Error("channel", c)
	}
	if n := networks(l); len(n) != 2 || n[0].Signal != 90 {
		t.Error(n)
	}
	if quietest(nil) != 6 {
		t.Error("6 is a good start")
	}
}

func TestOverlay(t *testing.T) {
	for _, c := range []string{"arm_64bit=1\n[pi5]\nx=1\n", "a=1\n"} {
		on := withOverlay(c, true)
		holds(t, on, "[all]\n"+overlay+"\n")
		if again := withOverlay(on, true); again != on {
			t.Error("changed twice", again)
		}
		if off := withOverlay(on, false); off != c {
			t.Errorf("%q", off)
		}
	}
}

func TestModels(t *testing.T) {
	for m, want := range map[string]bool{"Raspberry Pi Zero W Rev 1.1": true, "Raspberry Pi Zero 2 W Rev 1.0": true, "Raspberry Pi 4 Model B Rev 1.4": true, "Raspberry Pi 5 Model B Rev 1.0": true,
		"Raspberry Pi 500 Rev 1.0": true, "Raspberry Pi 3 Model A Plus Rev 1.0": true, "Raspberry Pi 3 Model B Plus Rev 1.3": false, "Raspberry Pi 2 Model B Rev 1.1": false, "Raspberry Pi Model B Rev 2": false, "": false} {
		if usbModel(m) != want {
			t.Error(m)
		}
	}
	if len(Countries) < 240 || Countries[0].Name != "Afghanistan" {
		t.Error("countries", len(Countries))
	}
}
