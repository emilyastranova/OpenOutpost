package load

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel      = syscall.NewLazyDLL("kernel32.dll")
	systemTimes = kernel.NewProc("GetSystemTimes")
	memoryState = kernel.NewProc("GlobalMemoryStatusEx")
)

func take() sample {
	x := sample{at: time.Now()}
	var idle, system, user syscall.Filetime
	if r, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&system)), uintptr(unsafe.Pointer(&user))); r != 0 {
		n := func(t syscall.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
		x.all = n(system) + n(user) // the system's time includes the idle time
		x.busy = less(x.all, n(idle))
		var a, b, sys, usr syscall.Filetime
		if p, err := syscall.GetCurrentProcess(); err == nil && syscall.GetProcessTimes(p, &a, &b, &sys, &usr) == nil {
			x.own = n(sys) + n(usr)
		}
	}
	var m struct {
		length, percent uint32
		total, free     uint64
		rest            [5]uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	if r, _, _ := memoryState.Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		x.total, x.used = int64(m.total), int64(less(m.total, m.free))
	}
	return x
}
