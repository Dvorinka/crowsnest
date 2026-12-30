package surface

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// BreakingChange is one backward-incompatible OpenAPI contract change.
type BreakingChange struct {
	Kind     string `json:"kind"`
	Location string `json:"location"`
	Detail   string `json:"detail"`
}

func (b BreakingChange) String() string {
	if b.Detail != "" {
		return fmt.Sprintf("%s: %s (%s)", b.Location, b.Kind, b.Detail)
	}
	return fmt.Sprintf("%s: %s", b.Location, b.Kind)
}

type specDoc map[string]any

func parseSpec(raw []byte) (specDoc, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse openapi: %w", err)
	}
	if doc == nil {
		return nil, fmt.Errorf("empty openapi document")
	}
	return specDoc(doc), nil
}

func mapAt(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func stringAt(v any) string {
	s, _ := v.(string)
	return s
}

func sliceAt(v any) []any {
	s, _ := v.([]any)
	return s
}

// resolveRef resolves local #/components/<kind>/<name> references.
func (d specDoc) resolveRef(node map[string]any, kind string) map[string]any {
	seen := map[string]bool{}
	for node != nil {
		ref := stringAt(node["$ref"])
		if ref == "" {
			return node
		}
		if seen[ref] {
			return node
		}
		seen[ref] = true
		prefix := "#/components/" + kind + "/"
		if !strings.HasPrefix(ref, prefix) {
			return node
		}
		name := strings.TrimPrefix(ref, prefix)
		components := mapAt(d["components"])
		if components == nil {
			return node
		}
		group := mapAt(components[kind])
		if group == nil {
			return node
		}
		next := mapAt(group[name])
		if next == nil {
			return nil
		}
		node = next
	}
	return node
}

func (d specDoc) paramList(raw any) []map[string]any {
	out := []map[string]any{}
	for _, item := range sliceAt(raw) {
		if m := mapAt(item); m != nil {
			if resolved := d.resolveRef(m, "parameters"); resolved != nil {
				out = append(out, resolved)
			}
		}
	}
	return out
}

func paramKey(p map[string]any) string {
	return strings.ToLower(stringAt(p["in"])) + ":" + stringAt(p["name"])
}

func (d specDoc) operations() map[string]map[string]any {
	out := map[string]map[string]any{}
	paths := mapAt(d["paths"])
	for path, rawItem := range paths {
		item := mapAt(rawItem)
		if item == nil {
			continue
		}
		pathParams := d.paramList(item["parameters"])
		for _, method := range httpMethods {
			opRaw, ok := item[method]
			if !ok {
				continue
			}
			op := mapAt(opRaw)
			if op == nil {
				continue
			}
			copyOp := make(map[string]any, len(op)+1)
			for k, v := range op {
				copyOp[k] = v
			}
			merged := append([]map[string]any{}, pathParams...)
			merged = append(merged, d.paramList(op["parameters"])...)
			copyOp["__params"] = merged
			out[strings.ToUpper(method)+" "+path] = copyOp
		}
	}
	return out
}

func (d specDoc) opParams(op map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, p := range op["__params"].([]map[string]any) {
		out[paramKey(p)] = p
	}
	return out
}

func compareEnums(base, head []any) []string {
	headSet := map[string]bool{}
	for _, v := range head {
		headSet[fmt.Sprint(v)] = true
	}
	removed := []string{}
	for _, v := range base {
		if !headSet[fmt.Sprint(v)] {
			removed = append(removed, fmt.Sprint(v))
		}
	}
	return removed
}

func typeString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, "|")
	default:
		return ""
	}
}

type schemaCompare struct {
	baseDoc specDoc
	headDoc specDoc
	out     *[]BreakingChange
	seen    map[string]bool
}

func (c *schemaCompare) add(kind, location, detail string) {
	*c.out = append(*c.out, BreakingChange{Kind: kind, Location: location, Detail: detail})
}

func (c *schemaCompare) compare(baseNode, headNode map[string]any, location, context string) {
	if baseNode == nil || headNode == nil {
		return
	}
	baseResolved := c.baseDoc.resolveRef(baseNode, "schemas")
	headResolved := c.headDoc.resolveRef(headNode, "schemas")
	if baseResolved == nil || headResolved == nil {
		return
	}
	// Avoid infinite recursion on self-referential schemas.
	key := location + "|" + stringAt(baseResolved["title"]) + "|" + stringAt(headResolved["title"])
	if c.seen[key] {
		return
	}
	c.seen[key] = true

	baseType := typeString(baseResolved["type"])
	headType := typeString(headResolved["type"])
	if baseType != "" && headType != "" && baseType != headType {
		c.add("type_changed", location, baseType+" -> "+headType)
	}
	if baseEnum := sliceAt(baseResolved["enum"]); len(baseEnum) > 0 {
		if removed := compareEnums(baseEnum, sliceAt(headResolved["enum"])); len(removed) > 0 {
			c.add("enum_narrowed", location, "removed "+strings.Join(removed, ", "))
		}
	}
	if context != "response" {
		headRequired := map[string]bool{}
		for _, r := range sliceAt(headResolved["required"]) {
			headRequired[fmt.Sprint(r)] = true
		}
		baseRequired := map[string]bool{}
		for _, r := range sliceAt(baseResolved["required"]) {
			baseRequired[fmt.Sprint(r)] = true
		}
		added := []string{}
		for name := range headRequired {
			if !baseRequired[name] {
				added = append(added, name)
			}
		}
		sort.Strings(added)
		if len(added) > 0 {
			c.add("required_field_added", location, strings.Join(added, ", "))
		}
	}
	baseProps := mapAt(baseResolved["properties"])
	headProps := mapAt(headResolved["properties"])
	for name, basePropRaw := range baseProps {
		headPropRaw, exists := headProps[name]
		propLoc := location + "." + name
		if !exists {
			c.add("field_removed", propLoc, "property removed")
			continue
		}
		baseProp := mapAt(basePropRaw)
		headProp := mapAt(headPropRaw)
		if baseProp == nil || headProp == nil {
			// Non-object property schemas (for example `id: true`) do not
			// carry comparable fields; presence is enough.
			continue
		}
		c.compare(baseProp, headProp, propLoc, context)
	}
	if baseItems := mapAt(baseResolved["items"]); baseItems != nil {
		if headItems := mapAt(headResolved["items"]); headItems != nil {
			c.compare(baseItems, headItems, location+"[]", context)
		}
	}
	// Common constraint narrowing.
	for _, bound := range []struct {
		key  string
		kind string
	}{
		{"minLength", "min_increased"}, {"minItems", "min_increased"},
		{"minimum", "min_increased"}, {"exclusiveMinimum", "min_increased"},
		{"maxLength", "max_decreased"}, {"maxItems", "max_decreased"},
		{"maximum", "max_decreased"}, {"exclusiveMaximum", "max_decreased"},
	} {
		baseVal, okBase := numberAt(baseResolved[bound.key])
		headVal, okHead := numberAt(headResolved[bound.key])
		if okBase && okHead && baseVal != headVal {
			if bound.kind == "min_increased" && headVal > baseVal {
				c.add("constraint_narrowed", location, fmt.Sprintf("%s %v -> %v", bound.key, baseVal, headVal))
			}
			if bound.kind == "max_decreased" && headVal < baseVal {
				c.add("constraint_narrowed", location, fmt.Sprintf("%s %v -> %v", bound.key, baseVal, headVal))
			}
		}
	}
}

func numberAt(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

// BreakingChanges compares a base OpenAPI document with a candidate and
// returns every backward-incompatible change found: removed/renamed
// operations, removed response codes, newly required request fields/params,
// type/enum/constraint narrowing and removed fields.
func BreakingChanges(baseSpec, headSpec []byte) ([]BreakingChange, error) {
	baseDoc, err := parseSpec(baseSpec)
	if err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	headDoc, err := parseSpec(headSpec)
	if err != nil {
		return nil, fmt.Errorf("head: %w", err)
	}
	out := []BreakingChange{}
	add := func(kind, location, detail string) {
		out = append(out, BreakingChange{Kind: kind, Location: location, Detail: detail})
	}
	baseOps := baseDoc.operations()
	headOps := headDoc.operations()
	opKeys := make([]string, 0, len(baseOps))
	for k := range baseOps {
		opKeys = append(opKeys, k)
	}
	sort.Strings(opKeys)
	for _, key := range opKeys {
		baseOp := baseOps[key]
		headOp, ok := headOps[key]
		if !ok {
			add("operation_removed", key, "path or method removed")
			continue
		}
		baseID := stringAt(baseOp["operationId"])
		headID := stringAt(headOp["operationId"])
		if baseID != "" && baseID != headID {
			add("operation_renamed", key, baseID+" -> "+headID)
		}
		// Parameters.
		baseParams := baseDoc.opParams(baseOp)
		headParams := headDoc.opParams(headOp)
		paramKeys := make([]string, 0, len(baseParams))
		for k := range baseParams {
			paramKeys = append(paramKeys, k)
		}
		sort.Strings(paramKeys)
		for _, pk := range paramKeys {
			bp := baseParams[pk]
			hp, ok := headParams[pk]
			if !ok {
				add("parameter_removed", key+" "+pk, "parameter removed")
				continue
			}
			bReq, _ := bp["required"].(bool)
			hReq, _ := hp["required"].(bool)
			if !bReq && hReq {
				add("parameter_newly_required", key+" "+pk, "optional parameter became required")
			}
			sc := &schemaCompare{baseDoc: baseDoc, headDoc: headDoc, out: &out, seen: map[string]bool{}}
			sc.compare(mapAt(bp["schema"]), mapAt(hp["schema"]), key+" param "+pk, "request")
		}
		for pk := range headParams {
			if _, ok := baseParams[pk]; !ok {
				hp := headParams[pk]
				if hReq, _ := hp["required"].(bool); hReq {
					add("parameter_newly_required", key+" "+pk, "new required parameter")
				}
			}
		}
		// Request body.
		baseBody := mapAt(baseOp["requestBody"])
		headBody := mapAt(headOp["requestBody"])
		if baseBody != nil {
			if headBody == nil {
				add("request_body_removed", key, "request body removed")
			} else {
				bReq, _ := baseBody["required"].(bool)
				hReq, _ := headBody["required"].(bool)
				if !bReq && hReq {
					add("request_body_newly_required", key, "optional request body became required")
				}
				baseContent := mapAt(baseBody["content"])
				headContent := mapAt(headBody["content"])
				for media, rawBase := range baseContent {
					baseMedia := mapAt(rawBase)
					headMedia := mapAt(headContent[media])
					if headMedia == nil {
						add("request_media_removed", key+" "+media, "request content type removed")
						continue
					}
					sc := &schemaCompare{baseDoc: baseDoc, headDoc: headDoc, out: &out, seen: map[string]bool{}}
					sc.compare(mapAt(baseMedia["schema"]), mapAt(headMedia["schema"]), key+" request "+media, "request")
				}
			}
		} else if headBody != nil {
			if hReq, _ := headBody["required"].(bool); hReq {
				add("request_body_newly_required", key, "request body became required")
			}
		}
		// Responses.
		baseResps := mapAt(baseOp["responses"])
		headResps := mapAt(headOp["responses"])
		respKeys := make([]string, 0, len(baseResps))
		for code := range baseResps {
			respKeys = append(respKeys, code)
		}
		sort.Strings(respKeys)
		for _, code := range respKeys {
			baseResp := mapAt(baseResps[code])
			headResp := mapAt(headResps[code])
			if headResp == nil {
				add("response_removed", key+" "+code, "response code removed")
				continue
			}
			baseContent := mapAt(baseResp["content"])
			headContent := mapAt(headResp["content"])
			for media, rawBase := range baseContent {
				baseMedia := mapAt(rawBase)
				headMedia := mapAt(headContent[media])
				if headMedia == nil {
					add("response_media_removed", key+" "+code+" "+media, "response content type removed")
					continue
				}
				sc := &schemaCompare{baseDoc: baseDoc, headDoc: headDoc, out: &out, seen: map[string]bool{}}
				sc.compare(mapAt(baseMedia["schema"]), mapAt(headMedia["schema"]), key+" "+code+" "+media, "response")
			}
		}
	}
	// Component schemas: removed schema or incompatible shape changes.
	baseSchemas := mapAt(mapAt(baseDoc["components"])["schemas"])
	headSchemas := mapAt(mapAt(headDoc["components"])["schemas"])
	names := make([]string, 0, len(baseSchemas))
	for name := range baseSchemas {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		baseSchema := mapAt(baseSchemas[name])
		headSchema := mapAt(headSchemas[name])
		if headSchema == nil {
			add("schema_removed", "components.schemas."+name, "schema removed")
			continue
		}
		// Component schemas are checked without the request-only "newly
		// required field" rule here; request bodies are compared with request
		// context above (including resolved nested references). Response
		// schemas may add required fields without breaking clients.
		sc := &schemaCompare{baseDoc: baseDoc, headDoc: headDoc, out: &out, seen: map[string]bool{}}
		sc.compare(baseSchema, headSchema, "components.schemas."+name, "response")
	}
	return out, nil
}
