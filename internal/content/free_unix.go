//go:build linux || darwin || freebsd

package content

import "syscall"

// Disk returns the space available in a folder and how much its drive holds,
// if it can be found out. What the system keeps for itself is in neither.
func Disk(dir string) (free, total int64, ok bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0, 0, false
	}
	size := int64(s.Bsize)
	free = max(0, int64(s.Bavail)) * size
	return free, (int64(s.Blocks)-int64(s.Bfree))*size + free, true
}
