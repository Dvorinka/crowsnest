// Package api embeds the OpenAPI contract shared by the server, tests and
// generated dashboard client.
package api

import _ "embed"

//go:embed openapi.yaml
var YAML []byte
