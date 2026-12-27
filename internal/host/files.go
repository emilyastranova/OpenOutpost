package host

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// What the helper writes for NetworkManager, dnsmasq and systemd. All of it is
// plain text made here, so that it can be tested without a Raspberry Pi.

const (
	ownID   = "openoutpost-own"
	joinID  = "openoutpost-join"
	usbID   = "openoutpost-usb"
	winPort = "usbwin0" // Windows takes this one
	ecmPort = "usbecm0" // all others
	usbLink = "usb0"    // both of them together
)

// Fixed, so that writing a file again changes the same connection.
var ids = map[string]string{
	ownID: "6f1f7e0a-5d0c-4a57-9d3b-0a1c73000001", joinID: "6f1f7e0a-5d0c-4a57-9d3b-0a1c73000002", usbID: "6f1f7e0a-5d0c-4a57-9d3b-0a1c73000003",
	winPort: "6f1f7e0a-5d0c-4a57-9d3b-0a1c73000004", ecmPort: "6f1f7e0a-5d0c-4a57-9d3b-0a1c73000005",
}

// ssidValue writes a name as numbers, so that no letter has a special meaning.
func ssidValue(name string) string {
	var b strings.Builder
	for _, c := range []byte(name) {
		b.WriteString(strconv.Itoa(int(c)) + ";")
	}
	return b.String()
}

// keyValue escapes a password for a key file.
func keyValue(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	if strings.HasPrefix(v, " ") {
		v = `\s` + v[1:]
	}
	return v
}

func head(id, kind, device string, auto bool, more string) string {
	return fmt.Sprintf("# Written by OpenOutpost. Changes here are lost.\n[connection]\nid=%s\nuuid=%s\ntype=%s\ninterface-name=%s\nautoconnect=%t\n%s\n", id, ids[id], kind, device, auto, more)
}

func ownFile(w WiFi, device string, channel int, auto bool) string {
	s := head(ownID, "wifi", device, auto, "autoconnect-priority=20\nautoconnect-retries=0\n")
	s += fmt.Sprintf("[wifi]\nmode=ap\nband=bg\nchannel=%d\nssid=%s\npowersave=2\n\n", channel, ssidValue(w.Name))
	if w.Password != "" {
		// Older built-in Wi-Fi fails with anything newer than this.
		s += "[wifi-security]\nkey-mgmt=wpa-psk\nproto=rsn;\npairwise=ccmp;\ngroup=ccmp;\npmf=1\npsk=" + keyValue(w.Password) + "\n\n"
	}
	return s + "[ipv4]\nmethod=shared\naddress1=" + OwnIP + "/24\n\n[ipv6]\nmethod=disabled\n"
}

func joinFile(w WiFi, device string, hidden bool) string {
	s := head(joinID, "wifi", device, true, "autoconnect-priority=10\nautoconnect-retries=0\n")
	s += "[wifi]\nmode=infrastructure\nssid=" + ssidValue(w.Name) + "\npowersave=2\n"
	if hidden {
		s += "hidden=true\n"
	}
	if w.Password != "" {
		s += "\n[wifi-security]\nkey-mgmt=wpa-psk\npsk=" + keyValue(w.Password) + "\n"
	}
	return s + "\n[ipv4]\nmethod=auto\n\n[ipv6]\nmethod=auto\n"
}

func usbFiles() map[string]string {
	port := func(id string) string {
		return head(id, "ethernet", id, true, "master="+usbLink+"\nslave-type=bridge\n")
	}
	return map[string]string{
		usbID:   head(usbID, "bridge", usbLink, true, "autoconnect-slaves=1\n") + "[bridge]\nstp=false\n\n[ipv4]\nmethod=shared\naddress1=" + USBIP + "/24\n\n[ipv6]\nmethod=link-local\n",
		winPort: port(winPort), ecmPort: port(ecmPort),
	}
}

// managedFile makes NetworkManager look after the USB link, which it would
// otherwise leave alone.
const managedFile = "# Written by OpenOutpost.\n[device-openoutpost]\nmatch-device=interface-name:" + winPort + ",interface-name:" + ecmPort + "\nmanaged=1\n"

// dnsmasqFile is for the networks that the outpost makes. A computer at the USB
// cable gets only an address, so that it keeps using its own Internet.
//
// The names it answers for never go to a server outside. That one would add an
// IPv6 address, and phones would miss the welcome page.
var dnsmasqFile = "# Written by OpenOutpost.\nlocal=/local/" + AnyName + "/" + strings.Join(Probes, "/") + "/\naddn-hosts=/etc/openoutpost/hosts\nlocalise-queries\ndhcp-option=tag:" + usbLink + ",3\ndhcp-option=tag:" + usbLink + ",6\n"

// hostsFile has the names that the outpost answers for. Many Android phones
// ask for names in .local here, and not everyone around them.
func hostsFile(names []string) string {
	all := []string{AnyName, "outpost.local"}
	for _, n := range names {
		if !slices.Contains(all, n) {
			all = append(all, n)
		}
	}
	return "# Written by OpenOutpost.\n" + OwnIP + " " + strings.Join(all, " ") + "\n" + OwnIP + " " + strings.Join(Probes, " ") + "\n" + USBIP + " " + strings.Join(all, " ") + "\n"
}

// fence keeps visitors on the outpost's own networks from going on to the
// Internet, or into the home of whoever plugged in a cable.
func fence(wifi string) string {
	return "table inet openoutpost\ndelete table inet openoutpost\ntable inet openoutpost {\n chain forward {\n  type filter hook forward priority -10; policy accept;\n" +
		"  iifname " + strconv.Quote(usbLink) + " reject\n" +
		"  iifname " + strconv.Quote(wifi) + " ip saddr 10.73.0.0/24 reject\n }\n}\n"
}

// quietest picks the channel with the least going on around it. Only these
// three do not get in each other's way, and all countries allow them.
func quietest(seen []Seen) int {
	best, least := 6, 1<<30
	for _, c := range []int{6, 1, 11} {
		load := 0
		for _, s := range seen {
			if s.Chan > 0 && s.Chan < 15 {
				load += s.Signal * max(0, 5-max(s.Chan-c, c-s.Chan))
			}
		}
		if load < least {
			best, least = c, load
		}
	}
	return best
}

// parseScan reads "SIGNAL:CHAN:SECURITY:SSID" lines from nmcli, where a colon
// inside a name comes with a backslash.
func parseScan(out string) (l []Seen) {
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimRight(line, "\r\n"), ":", 4)
		if len(f) != 4 {
			continue
		}
		var s Seen
		s.Signal, _ = strconv.Atoi(f[0])
		s.Chan, _ = strconv.Atoi(f[1])
		s.Locked = f[2] != "" && f[2] != "--"
		s.Name = strings.NewReplacer(`\:`, `:`, `\\`, `\`).Replace(f[3])
		l = append(l, s)
	}
	return
}

// names keeps the strongest of each network, for a list to choose from.
func networks(seen []Seen) (l []Seen) {
	slices.SortStableFunc(seen, func(a, b Seen) int { return b.Signal - a.Signal })
	for _, s := range seen {
		if s.Name != "" && !slices.ContainsFunc(l, func(x Seen) bool { return x.Name == s.Name }) {
			l = append(l, s)
		}
	}
	return
}

const overlay = "dtoverlay=dwc2,dr_mode=peripheral"

// withOverlay turns the USB port into a device in config.txt, or back. Lines
// after a filter such as [pi5] count only for that model.
func withOverlay(config string, on bool) string {
	const mark = "# OpenOutpost: USB cable to a computer"
	var keep []string
	lines := strings.Split(strings.TrimRight(config, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == mark {
			i += 2 // [all] and the line itself
			continue
		}
		keep = append(keep, lines[i])
	}
	if on {
		keep = append(keep, mark, "[all]", overlay)
	}
	return strings.Join(keep, "\n") + "\n"
}

// usbModel reports whether a model has a USB port that can act as a device
// with an ordinary cable.
func usbModel(m string) bool {
	m = strings.TrimPrefix(m, "Raspberry Pi ")
	for _, p := range []string{"Zero", "3 Model A Plus", "4 Model B", "400", "5 Model B", "500"} {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}

// serviceFile starts the outpost. It may listen on the usual web ports, and
// write only in its own folders.
func serviceFile(memory int64) string {
	limit := ""
	if memory > 0 {
		limit = fmt.Sprintf("Environment=GOMEMLIMIT=%dMiB\n", min(max(memory>>20*2/5, 48), 2048))
	}
	return ours + `
[Unit]
Description=OpenOutpost
After=network.target openoutpost-host.service
Wants=openoutpost-host.service

[Service]
User=openoutpost
Group=openoutpost
SupplementaryGroups=dialout
WorkingDirectory=` + home + `
EnvironmentFile=-/etc/openoutpost/service
Environment=OPENOUTPOST_HOST=1
Environment=LIBRARY=` + home + `/data/library
` + limit + `ExecStart=` + home + `/openoutpost serve -data ` + home + `/data -library ${LIBRARY} -http :80 -https :443
Restart=always
RestartSec=5
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=` + home + ` -` + driveDir + `

[Install]
WantedBy=multi-user.target
`
}

const helperFile = `# Written by "openoutpost setup".
[Unit]
Description=OpenOutpost helper for Wi-Fi, clock and power
After=NetworkManager.service
Wants=NetworkManager.service

[Service]
ExecStart=` + program + ` host
RuntimeDirectory=openoutpost
RuntimeDirectoryMode=0755
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`

// ours is how the services start that were made here.
const ours = `# Written by "openoutpost setup".`

const (
	home     = "/var/lib/openoutpost"
	program  = "/usr/local/lib/openoutpost/openoutpost" // the copy that runs as root, which the outpost cannot change
	driveDir = "/srv/openoutpost"
	onDrive  = driveDir + "/OpenOutpost library"
)

// mountFile brings in the drive with the library, and lets the computer start
// without it.
func mountFile(id, kind string, uid, gid int) string {
	opts := "noatime,nofail,nosuid,nodev"
	if kind != "ext4" && kind != "btrfs" { // these do not know who owns a file
		opts += fmt.Sprintf(",uid=%d,gid=%d,umask=022", uid, gid)
	}
	return "# Written by OpenOutpost.\n[Unit]\nDescription=Drive with the library of the outpost\nBefore=openoutpost.service\nJobTimeoutSec=20\n\n[Mount]\nWhat=/dev/disk/by-uuid/" + id + "\nWhere=" + driveDir + "\nType=" + mountKind(kind) + "\nOptions=" + opts + "\nTimeoutSec=30\n\n[Install]\nWantedBy=multi-user.target\n"
}

func mountKind(k string) string {
	if k == "ntfs" {
		return "ntfs-3g"
	}
	return k
}

var driveKinds = []string{"ext4", "exfat", "vfat", "ntfs", "btrfs"}
