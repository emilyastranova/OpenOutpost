//go:build !windows

package host

import (
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestDrives(t *testing.T) {
	all := []blockDevice{
		{Path: "/dev/mmcblk0", Children: []blockDevice{
			{UUID: "AAAA-0001", Fstype: "vfat", Mountpoints: []string{"/boot/firmware"}},
			{UUID: "root-0001", Fstype: "ext4", Mountpoints: []string{"/"}}}},
		{Path: "/dev/sda", Children: []blockDevice{{UUID: "BBBB-0002", Fstype: "exfat", Label: "Books", Size: 5 << 30}, {UUID: "swap-0001", Fstype: "swap"}}},
		{Path: "/dev/sdb", UUID: "cccc-0003", Fstype: "ext4", Size: 5 << 30, Mountpoints: []string{driveDir}},
		{Path: "/dev/sdd", UUID: "DDDD-0004", Fstype: "vfat", Size: 1 << 20},
		{Path: "/dev/sdc", UUID: "../../x", Fstype: "ext4"},
	}
	l := pickDrives(all, "cccc-0003")
	if len(l) != 2 || l[0].Label != "Books" || l[0].Used || !l[1].Used {
		t.Fatalf("%+v", l)
	}
}

func TestChange(t *testing.T) {
	h := &helper{set: saved{Managed: true, Network: Network{Mode: Join, Country: "US", Own: WiFi{"Outpost", "ownsecret"}, Join: WiFi{"Home", "homesecret"}}}}
	n := h.set.Network
	n.Join = WiFi{"Other", Kept}
	if err := h.change(n); err == nil || !strings.Contains(err.Error(), "password of the new network") {
		t.Error(err)
	}
	s := h.status()
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "secret") || s.Network.Own.Password != Kept {
		t.Error("a password was sent out")
	}
	h.set.Managed = false
	if h.change(n) == nil {
		t.Error("changed a network that something else looks after")
	}
	for _, bad := range [][]string{{"x.local\n1.2.3.4 bank.example"}, {"bank.example"}, make([]string, 30)} {
		if h.names(bad) == nil {
			t.Error("took", bad)
		}
	}
	for _, z := range []string{"../../etc/passwd", "/etc/passwd", "Moon/Base", "America"} {
		if setZone(z) == nil {
			t.Error("took", z)
		}
	}
}

func TestAsk(t *testing.T) {
	at := filepath.Join(t.TempDir(), "s")
	if _, err := ask(at, Request{Do: "status"}); err == nil {
		t.Error("nobody is there")
	}
	l, err := net.Listen("unix", at)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var q Request
			json.NewDecoder(c).Decode(&q)
			json.NewEncoder(c).Encode(Reply{Error: "no " + q.Do})
			c.Close()
		}
	}()
	if _, err := ask(at, Request{Do: "off"}); err == nil || err.Error() != "no off" {
		t.Error(err)
	}
}

func TestSentence(t *testing.T) {
	n := Network{Mode: Join, Own: WiFi{Name: "Outpost"}, Join: WiFi{Name: "Home"}}
	holds(t, sentence(n, ""), "In the network Home")
	holds(t, sentence(n, "It could not join Home"), "It could not join Home. Until then, join the Wi-Fi Outpost")
}
