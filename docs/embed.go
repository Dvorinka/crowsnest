// Package docs embeds the generated operator documentation for MCP resources.
package docs

import "embed"

//go:embed mcp.md cli.md api-coverage.md
var files embed.FS

// Read returns a documentation file's text.
func Read(name string) (string, error) {
	raw, err := files.ReadFile(name)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
