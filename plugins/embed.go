// Package bundled holds the plugins that come inside the program.
package bundled

import "embed"

//go:embed calendar checkin directory games jobs market sound supplies
var FS embed.FS
