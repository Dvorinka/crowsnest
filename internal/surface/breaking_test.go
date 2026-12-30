package surface

import (
	"strings"
	"testing"
)

const breakingBaseSpec = `
openapi: 3.0.3
paths:
  /widgets:
    get:
      operationId: listWidgets
      parameters:
        - { name: limit, in: query, required: false, schema: { type: integer } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/WidgetList' } } } }
        '400': { description: bad }
    post:
      operationId: createWidget
      requestBody:
        required: false
        content:
          application/json:
            schema: { $ref: '#/components/schemas/WidgetInput' }
      responses:
        '201': { description: created, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
  /widgets/{id}:
    get:
      operationId: getWidget
      parameters:
        - { name: id, in: path, required: true, schema: { type: string } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
  /legacy:
    delete:
      operationId: deleteLegacy
      responses:
        '204': { description: gone }
components:
  schemas:
    WidgetList:
      type: object
      required: [widgets]
      properties:
        widgets: { type: array, items: { $ref: '#/components/schemas/Widget' } }
        total: { type: integer }
    Widget:
      type: object
      required: [id]
      properties:
        id: { type: string }
        count: { type: integer }
        status: { type: string, enum: [active, paused, archived] }
    WidgetInput:
      type: object
      required: [name]
      properties:
        name: { type: string, maxLength: 120 }
        limit: { type: number, minimum: 0 }
`

func kindsOf(changes []BreakingChange) map[string]bool {
	out := map[string]bool{}
	for _, c := range changes {
		out[c.Kind] = true
	}
	return out
}

func TestBreakingChangesDetectsAllCategories(t *testing.T) {
	head := `
openapi: 3.0.3
paths:
  /widgets:
    get:
      operationId: listWidgetsRenamed
      parameters:
        - { name: limit, in: query, required: true, schema: { type: integer } }
        - { name: cursor, in: query, required: true, schema: { type: string } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/WidgetList' } } } }
    post:
      operationId: createWidget
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/WidgetInput' }
      responses:
        '201': { description: created, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
  /widgets/{id}:
    get:
      operationId: getWidget
      parameters:
        - { name: id, in: path, required: true, schema: { type: string } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
components:
  schemas:
    WidgetList:
      type: object
      required: [widgets]
      properties:
        widgets: { type: array, items: { $ref: '#/components/schemas/Widget' } }
    Widget:
      type: object
      required: [id]
      properties:
        id: { type: string }
        count: { type: string }
        status: { type: string, enum: [active, paused] }
    WidgetInput:
      type: object
      required: [name, slug]
      properties:
        name: { type: string, maxLength: 60 }
        slug: { type: string }
        limit: { type: number, minimum: 1 }
`
	changes, err := BreakingChanges([]byte(breakingBaseSpec), []byte(head))
	if err != nil {
		t.Fatal(err)
	}
	kinds := kindsOf(changes)
	want := []string{
		"operation_removed",        // DELETE /legacy
		"operation_renamed",        // listWidgets -> listWidgetsRenamed
		"response_removed",         // 400 on GET /widgets
		"parameter_newly_required", // limit optional -> required
		"required_field_added",     // WidgetInput slug
		"request_body_newly_required",
		"type_changed",        // Widget.count integer -> string
		"enum_narrowed",       // archived removed
		"field_removed",       // WidgetList.total
		"constraint_narrowed", // maxLength 120 -> 60, minimum 0 -> 1
	}
	for _, k := range want {
		if !kinds[k] {
			t.Errorf("missing breaking kind %q in %v", k, changes)
		}
	}
	// New required query param is reported too.
	found := false
	for _, c := range changes {
		if c.Kind == "parameter_newly_required" && strings.Contains(c.Detail, "new required parameter") && strings.Contains(c.Location, "query:cursor") {
			found = true
		}
	}
	if !found {
		t.Errorf("missing new required query param in %v", changes)
	}
}

func TestBreakingChangesAllowsAdditiveChanges(t *testing.T) {
	head := `
openapi: 3.0.3
paths:
  /widgets:
    get:
      operationId: listWidgets
      parameters:
        - { name: limit, in: query, required: false, schema: { type: integer } }
        - { name: filter, in: query, required: false, schema: { type: string } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/WidgetList' } } } }
        '400': { description: bad }
        '409': { description: conflict }
    post:
      operationId: createWidget
      requestBody:
        required: false
        content:
          application/json:
            schema: { $ref: '#/components/schemas/WidgetInput' }
      responses:
        '201': { description: created, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
  /widgets/{id}:
    get:
      operationId: getWidget
      parameters:
        - { name: id, in: path, required: true, schema: { type: string } }
      responses:
        '200': { description: ok, content: { application/json: { schema: { $ref: '#/components/schemas/Widget' } } } }
  /legacy:
    delete:
      operationId: deleteLegacy
      responses:
        '204': { description: gone }
  /new-endpoint:
    get:
      operationId: newEndpoint
      responses:
        '200': { description: ok }
components:
  schemas:
    WidgetList:
      type: object
      required: [widgets]
      properties:
        widgets: { type: array, items: { $ref: '#/components/schemas/Widget' } }
        total: { type: integer }
        extra: { type: string }
    Widget:
      type: object
      required: [id]
      properties:
        id: { type: string }
        count: { type: integer }
        status: { type: string, enum: [active, paused, archived, deleted] }
        note: { type: string }
    WidgetInput:
      type: object
      required: [name]
      properties:
        name: { type: string, maxLength: 200 }
        limit: { type: number, minimum: 0 }
        optionalNew: { type: boolean }
`
	changes, err := BreakingChanges([]byte(breakingBaseSpec), []byte(head))
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("additive changes reported as breaking: %v", changes)
	}
}

func TestBreakingChangesSpecAgainstItself(t *testing.T) {
	spec := []byte(breakingBaseSpec)
	changes, err := BreakingChanges(spec, spec)
	if err != nil || len(changes) != 0 {
		t.Fatalf("self-compare = %v err=%v", changes, err)
	}
}
