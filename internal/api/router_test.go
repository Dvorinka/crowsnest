package api

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	openapi "github.com/Dvorinka/crowsnest/api"
)

type specDoc struct {
	Paths map[string]map[string]any `yaml:"paths"`
}

func ginPathToSpec(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") {
			parts[i] = "{" + strings.TrimPrefix(part, ":") + "}"
		}
	}
	return strings.Join(parts, "/")
}

func TestRoutesAreInTheSpec(t *testing.T) {
	var doc specDoc
	if err := yaml.Unmarshal(openapi.YAML, &doc); err != nil {
		t.Fatalf("openapi.yaml does not parse: %v", err)
	}
	engine := New(Deps{})
	registered := map[string]bool{}
	for _, route := range engine.Routes() {
		if !strings.HasPrefix(route.Path, "/api/v1/") {
			continue
		}
		path := ginPathToSpec(strings.TrimPrefix(route.Path, "/api/v1"))
		key := strings.ToUpper(route.Method) + " " + path
		registered[key] = true
		ops, ok := doc.Paths[path]
		if !ok {
			t.Errorf("registered route %s is missing from api/openapi.yaml", key)
			continue
		}
		if _, ok := ops[strings.ToLower(route.Method)]; !ok {
			t.Errorf("registered route %s has no %s operation in api/openapi.yaml", key, route.Method)
		}
	}
	for path, ops := range doc.Paths {
		for method := range ops {
			if !isHTTPMethod(method) {
				continue
			}
			key := strings.ToUpper(method) + " " + path
			if !registered[key] {
				t.Errorf("spec operation %s is not registered", key)
			}
		}
	}
}

func isHTTPMethod(s string) bool {
	switch strings.ToUpper(s) {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "TRACE":
		return true
	}
	return false
}
