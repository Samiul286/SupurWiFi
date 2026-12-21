// Package assets embeds the admin dashboard SPA (ui/*) into the binary.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:ui
var embedded embed.FS

// UI returns the dashboard SPA filesystem rooted at ui/.
func UI() fs.FS {
	sub, err := fs.Sub(embedded, "ui")
	if err != nil {
		panic(err)
	}
	return sub
}
