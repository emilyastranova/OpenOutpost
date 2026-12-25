// Package bundled holds the plugins that come inside the program.
package bundled

import "embed"

//go:embed calendar directory games jobs market supplies
var FS embed.FS
