// Package webui embeds the built dashboard in the crowsnest binary.
package webui

import "embed"

//go:embed all:dist
var FS embed.FS
