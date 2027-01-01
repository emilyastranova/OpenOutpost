//go:build !linux && !windows

package load

import "time"

// This system does not say without a library of its own.
func take() sample { return sample{at: time.Now()} }
