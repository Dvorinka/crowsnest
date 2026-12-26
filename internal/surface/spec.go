// Package surface maps every OpenAPI operation to a CLI command, an MCP tool,
// or an explicit exclusion reason. The generated table is checked in CI so a
// new API operation cannot land without a coverage decision.
package surface

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Param is one path, query, or required header parameter from the contract.
type Param struct {
	Name     string `yaml:"name"`
	In       string `yaml:"in"`
	Required bool   `yaml:"required"`
	Type     string `yaml:"type"`
}

// Operation is one OpenAPI method + path plus its coverage decision.
type Operation struct {
	Method       string  `yaml:"method"`
	Path         string  `yaml:"path"`
	OperationID  string  `yaml:"operationId"`
	Summary      string  `yaml:"summary"`
	Tag          string  `yaml:"tag"`
	PathParams   []Param `yaml:"pathParams,omitempty"`
	QueryParams  []Param `yaml:"queryParams,omitempty"`
	HeaderParams []Param `yaml:"headerParams,omitempty"`
	HasBody      bool    `yaml:"hasBody,omitempty"`
	BodyRequired bool    `yaml:"bodyRequired,omitempty"`
	BodyType     string  `yaml:"bodyType,omitempty"`
	Destructive  bool    `yaml:"destructive,omitempty"`
	DryRun       bool    `yaml:"dryRun,omitempty"`
	Streaming    bool    `yaml:"streaming,omitempty"`
	CLICommand   string  `yaml:"cli,omitempty"`
	MCPTool      string  `yaml:"mcp,omitempty"`
	Excluded     string  `yaml:"excluded,omitempty"`
}

type rawDoc struct {
	Paths      map[string]map[string]any `yaml:"paths"`
	Components struct {
		Parameters map[string]rawParam `yaml:"parameters"`
	} `yaml:"components"`
}

type rawParam struct {
	Ref         string `yaml:"$ref"`
	Name        string `yaml:"name"`
	In          string `yaml:"in"`
	Required    bool   `yaml:"required"`
	Description string `yaml:"description"`
	Schema      struct {
		Type    string `yaml:"type"`
		Default any    `yaml:"default"`
	} `yaml:"schema"`
}

var httpMethods = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// Load parses api/openapi.yaml into deterministic operations without decisions.
func Load(spec []byte) ([]Operation, error) {
	var doc rawDoc
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		return nil, fmt.Errorf("parse openapi: %w", err)
	}
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var ops []Operation
	for _, path := range paths {
		item := doc.Paths[path]
		pathLevel := resolveParams(item["parameters"], doc.Components.Parameters)
		for _, method := range httpMethods {
			node, ok := item[method]
			if !ok {
				continue
			}
			opMap, ok := node.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s %s: operation is not an object", method, path)
			}
			op := Operation{
				Method:      strings.ToUpper(method),
				Path:        path,
				OperationID: str(opMap["operationId"]),
				Summary:     str(opMap["summary"]),
			}
			if tags, ok := opMap["tags"].([]any); ok && len(tags) > 0 {
				op.Tag = str(tags[0])
			}
			params := append([]rawParam{}, pathLevel...)
			params = append(params, resolveParams(opMap["parameters"], doc.Components.Parameters)...)
			seen := map[string]bool{}
			for _, p := range params {
				if p.Name == "" || p.In == "" {
					continue
				}
				key := p.In + ":" + p.Name
				if seen[key] {
					continue
				}
				seen[key] = true
				// Project selection is a global CLI flag and is not a per-command query flag.
				if p.Name == "project" || p.Name == "X-Crowsnest-Project" {
					continue
				}
				param := Param{Name: p.Name, In: p.In, Required: p.Required, Type: p.Schema.Type}
				if param.Type == "" {
					param.Type = "string"
				}
				switch p.In {
				case "path":
					op.PathParams = append(op.PathParams, param)
				case "query":
					op.QueryParams = append(op.QueryParams, param)
				case "header":
					op.HeaderParams = append(op.HeaderParams, param)
				}
			}
			if rb, ok := opMap["requestBody"].(map[string]any); ok {
				op.HasBody = true
				op.BodyRequired, _ = rb["required"].(bool)
				if content, ok := rb["content"].(map[string]any); ok {
					if _, ok := content["application/json"]; ok {
						op.BodyType = "application/json"
					} else {
						for ct := range content {
							op.BodyType = ct
							break
						}
					}
				}
			}
			ops = append(ops, op)
		}
	}
	return ops, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func resolveParams(raw any, components map[string]rawParam) []rawParam {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]rawParam, 0, len(list))
	for _, entry := range list {
		switch v := entry.(type) {
		case map[string]any:
			var p rawParam
			if ref := str(v["$ref"]); ref != "" {
				if name, ok := strings.CutPrefix(ref, "#/components/parameters/"); ok {
					p = components[name]
				}
			}
			if name := str(v["name"]); name != "" {
				p.Name = name
				p.In = str(v["in"])
			}
			if in := str(v["in"]); in != "" {
				p.In = in
			}
			if req, ok := v["required"].(bool); ok {
				p.Required = req
			}
			if schema, ok := v["schema"].(map[string]any); ok {
				p.Schema.Type = str(schema["type"])
			}
			if p.Name == "" && p.Ref != "" {
				// Unresolved component: keep its name hint instead of failing silently.
				p.Name = p.Ref[strings.LastIndex(p.Ref, "/")+1:]
			}
			out = append(out, p)
		case rawParam:
			out = append(out, v)
		}
	}
	return out
}
