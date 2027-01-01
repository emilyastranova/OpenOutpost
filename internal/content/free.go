package content

// Free returns the space available in a folder, if it can be found out.
func Free(dir string) (int64, bool) {
	free, _, ok := Disk(dir)
	return free, ok
}
