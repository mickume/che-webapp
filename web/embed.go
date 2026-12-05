// Package web holds the static assets served by che-webapp. They are compiled
// into the binary, so the server is a single self-contained executable.
package web

import "embed"

// Assets contains index.html and everything under static/.
//
//go:embed index.html static
var Assets embed.FS
