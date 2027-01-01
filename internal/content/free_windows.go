package content

import (
	"syscall"
	"unsafe"
)

var freeSpace = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// Disk returns the space available in a folder and how much its drive holds,
// if it can be found out.
func Disk(dir string) (free, total int64, ok bool) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, false
	}
	var n, all uint64
	r, _, _ := freeSpace.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&all)), 0)
	return int64(n), int64(all), r != 0
}
