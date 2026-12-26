// Package openoutpost holds the documentation that comes inside the program.
package openoutpost

import "embed"

//go:embed README.md CONTRIBUTING.md LICENSE docs
var Docs embed.FS
