// Package web holds the templates and static files built into the binary.
package web

import "embed"

//go:embed static templates lang
var FS embed.FS
