package load

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Android hides some of these files from apps. What cannot be read stays zero.
func take() sample {
	read := func(f string) string { b, _ := os.ReadFile(f); return string(b) }
	x := sample{at: time.Now()}
	x.busy, x.all = cpu(read("/proc/stat"))
	x.own = ownCPU(read("/proc/self/stat"))
	x.used, x.total = memory(read("/proc/meminfo"))
	// Archives that are open count as memory too, but the system can take that
	// back at any time.
	s := fields(read("/proc/self/status"))
	if x.mine = s["RssAnon"]; x.mine == 0 {
		x.mine = s["VmRSS"]
	}
	x.nets = nets(read("/proc/net/dev"), func(name, what string) bool {
		_, err := os.Stat("/sys/class/net/" + name + "/" + what)
		return err == nil
	})
	return x
}

func number(s string) uint64 { n, _ := strconv.ParseUint(s, 10, 64); return n }

// cpu reads the line for all cores together: user, nice, system, idle, waiting
// for a drive, interrupts twice, and stolen by other virtual machines.
func cpu(s string) (busy, all uint64) {
	line, _, _ := strings.Cut(s, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0
	}
	for i, v := range f[1:min(len(f), 9)] {
		n := number(v)
		if all += n; i != 3 && i != 4 {
			busy += n
		}
	}
	return
}

// ownCPU skips the name of the program, which may have spaces in it.
func ownCPU(s string) uint64 {
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 13 {
		return 0
	}
	return number(f[11]) + number(f[12])
}

// fields reads lines such as "MemTotal:  1024 kB", in bytes.
func fields(s string) map[string]int64 {
	out := map[string]int64{}
	for l := range strings.Lines(s) {
		k, v, _ := strings.Cut(l, ":")
		if f := strings.Fields(v); len(f) == 2 && f[1] == "kB" {
			out[k] = int64(number(f[0])) * 1024
		}
	}
	return out
}

func memory(s string) (used, total int64) {
	m := fields(s)
	free, ok := m["MemAvailable"]
	if !ok { // before Linux 3.14
		free = m["MemFree"] + m["Buffers"] + m["Cached"]
	}
	return max(0, m["MemTotal"]-free), m["MemTotal"]
}

// nets leaves out connections inside the computer, such as those of containers,
// or the same bytes would count twice. has looks for a file about a connection.
func nets(s string, has func(name, what string) bool) []net {
	var all, real []net
	for l := range strings.Lines(s) {
		name, v, ok := strings.Cut(l, ":")
		f := strings.Fields(v)
		if name = strings.TrimSpace(name); !ok || len(f) < 9 || name == "lo" {
			continue
		}
		x := net{name: name, wifi: has(name, "wireless"), in: number(f[0]), out: number(f[8])}
		if x.in+x.out == 0 {
			continue // nothing is plugged in
		}
		all = append(all, x)
		if has(name, "device") {
			real = append(real, x)
		}
	}
	if len(real) == 0 { // in a container
		return all
	}
	return real
}
