//go:build !linux && !darwin && !freebsd && !windows

package content

// Disk is not available on this system.
func Disk(string) (free, total int64, ok bool) { return 0, 0, false }
