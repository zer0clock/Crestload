// Package web embeds the zero-build frontend.
package web

import "embed"

//go:embed static
var Static embed.FS
