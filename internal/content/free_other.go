//go:build !linux && !darwin && !freebsd && !windows

package content

// Free is not available on this system.
func Free(string) (int64, bool) { return 0, false }
