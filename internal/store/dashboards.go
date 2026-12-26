package store

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// Dashboard is a project-scoped board of panels and variables.
type Dashboard struct {
	ID          string              `json:"id"`
	ProjectID   string              `json:"projectId"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Tags        []string            `json:"tags"`
	Variables   []DashboardVariable `json:"variables"`
	Panels      []Panel             `json:"panels"`
	CreatedAt   time.Time           `json:"createdAt"`
	UpdatedAt   time.Time           `json:"updatedAt"`
}

// DashboardVariable defines a board variable. Type is query (label_values),
// custom, interval, constant or entity.
type DashboardVariable struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Label   string   `json:"label,omitempty"`
	Query   string   `json:"query,omitempty"`
	Options []string `json:"options,omitempty"`
	Default string   `json:"default,omitempty"`
	Entity  string   `json:"entity,omitempty"`
}

// Panel is one panel on a dashboard's 12-column grid.
type Panel struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"projectId"`
	DashboardID string          `json:"dashboardId"`
	Title       string          `json:"title"`
	Kind        string          `json:"kind"`
	Query       string          `json:"query"`
	Unit        string          `json:"unit"`
	Description string          `json:"description"`
	X           int             `json:"x"`
	Y           int             `json:"y"`
	W           int             `json:"w"`
	H           int             `json:"h"`
	Options     json.RawMessage `json:"options"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

// PanelInput is one panel supplied when creating a dashboard.
type PanelInput struct {
	Title       string          `json:"title"`
	Kind        string          `json:"kind"`
	Query       string          `json:"query"`
	Unit        string          `json:"unit"`
	Description string          `json:"description"`
	X           int             `json:"x"`
	Y           int             `json:"y"`
	W           int             `json:"w"`
	H           int             `json:"h"`
	Options     json.RawMessage `json:"options"`
}

// DashboardInput creates a dashboard with optional initial panels.
type DashboardInput struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Tags        []string            `json:"tags"`
	Variables   []DashboardVariable `json:"variables"`
	Panels      []PanelInput        `json:"panels"`
}

// DashboardPatch partially updates a dashboard. ExpectedUpdatedAt guards
// against stale writers and returns ErrConflict on mismatch.
type DashboardPatch struct {
	Name              *string
	Description       *string
	Tags              *[]string
	Variables         *[]DashboardVariable
	ExpectedUpdatedAt *time.Time
}

// PanelPatch partially updates a panel.
type PanelPatch struct {
	Title             *string
	Kind              *string
	Query             *string
	Unit              *string
	Description       *string
	X                 *int
	Y                 *int
	W                 *int
	H                 *int
	Options           *json.RawMessage
	ExpectedUpdatedAt *time.Time
}

var dashboardVariableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var dashboardVariableTypes = map[string]bool{
	"query": true, "custom": true, "interval": true, "constant": true, "entity": true,
}

var dashboardVariableEntities = map[string]bool{
	"host": true, "domain": true, "monitor": true, "service": true,
}

var dashboardPanelKinds = map[string]bool{
	"line": true, "area": true, "bars": true, "stat": true, "gauge": true,
	"table": true, "heatmap": true, "text": true, "note": true, "section": true,
}

func normalizeDashboardTags(tags []string) ([]string, error) {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > 50 {
			return nil, ErrInvalid
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
		if len(out) > 20 {
			return nil, ErrInvalid
		}
	}
	return out, nil
}

func validateDashboardName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", ErrInvalid
	}
	return name, nil
}

func validateDashboardDescription(desc string) (string, error) {
	desc = strings.TrimSpace(desc)
	if utf8.RuneCountInString(desc) > 500 {
		return "", ErrInvalid
	}
	return desc, nil
}

func validateDashboardVariables(vars []DashboardVariable) ([]DashboardVariable, error) {
	if len(vars) > 20 {
		return nil, ErrInvalid
	}
	out := make([]DashboardVariable, 0, len(vars))
	seen := map[string]bool{}
	for _, v := range vars {
		v.Name = strings.TrimSpace(v.Name)
		v.Type = strings.ToLower(strings.TrimSpace(v.Type))
		v.Label = strings.TrimSpace(v.Label)
		v.Query = strings.TrimSpace(v.Query)
		v.Default = strings.TrimSpace(v.Default)
		v.Entity = strings.ToLower(strings.TrimSpace(v.Entity))
		if !dashboardVariableName.MatchString(v.Name) || len(v.Name) > 64 || seen[v.Name] {
			return nil, ErrInvalid
		}
		if !dashboardVariableTypes[v.Type] || utf8.RuneCountInString(v.Label) > 100 {
			return nil, ErrInvalid
		}
		seen[v.Name] = true
		switch v.Type {
		case "query":
			if v.Query == "" || len(v.Query) > 500 || len(v.Default) > 200 {
				return nil, ErrInvalid
			}
			v.Options = nil
			v.Entity = ""
		case "custom", "interval":
			if len(v.Options) == 0 || len(v.Options) > 100 {
				return nil, ErrInvalid
			}
			clean := make([]string, 0, len(v.Options))
			seenOpt := map[string]bool{}
			for _, opt := range v.Options {
				opt = strings.TrimSpace(opt)
				if opt == "" || utf8.RuneCountInString(opt) > 100 {
					return nil, ErrInvalid
				}
				if !seenOpt[opt] {
					seenOpt[opt] = true
					clean = append(clean, opt)
				}
			}
			v.Options = clean
			v.Query = ""
			v.Entity = ""
			if v.Default == "" {
				v.Default = clean[0]
			} else if !seenOpt[v.Default] {
				return nil, ErrInvalid
			}
		case "constant":
			if v.Default == "" || utf8.RuneCountInString(v.Default) > 200 {
				return nil, ErrInvalid
			}
			v.Options = nil
			v.Query = ""
			v.Entity = ""
		case "entity":
			if !dashboardVariableEntities[v.Entity] {
				return nil, ErrInvalid
			}
			v.Options = nil
			v.Query = ""
			if utf8.RuneCountInString(v.Default) > 200 {
				return nil, ErrInvalid
			}
		}
		out = append(out, v)
	}
	// Fixed order is kept as supplied so variable defaults can refer backwards.
	return out, nil
}

// promqlValidationQuery replaces $variable references with syntactically safe
// placeholders so queries can be validated before runtime values are known.
func promqlValidationQuery(query string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(query); {
		c := query[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			b.WriteByte(c)
			i++
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			b.WriteByte(c)
			i++
			continue
		}
		if c == '$' {
			j := i + 1
			braced := false
			if j < len(query) && query[j] == '{' {
				braced = true
				j++
			}
			start := j
			for j < len(query) {
				ch := query[j]
				if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || (j > start && ch >= '0' && ch <= '9') {
					j++
					continue
				}
				break
			}
			if j > start && (!braced || (j < len(query) && query[j] == '}')) {
				name := query[start:j]
				if braced {
					j++
				}
				lower := strings.ToLower(name)
				repl := "up"
				if strings.Contains(lower, "interval") || strings.Contains(lower, "range") || strings.Contains(lower, "step") || strings.Contains(lower, "window") {
					repl = "5m"
				}
				b.WriteString(repl)
				i = j
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func validatePanelFields(p *Panel) error {
	p.Title = strings.TrimSpace(p.Title)
	p.Kind = strings.ToLower(strings.TrimSpace(p.Kind))
	p.Query = strings.TrimSpace(p.Query)
	p.Unit = strings.TrimSpace(p.Unit)
	p.Description = strings.TrimSpace(p.Description)
	if p.Title == "" || utf8.RuneCountInString(p.Title) > 200 {
		return ErrInvalid
	}
	if !dashboardPanelKinds[p.Kind] {
		return ErrInvalid
	}
	if utf8.RuneCountInString(p.Unit) > 40 || utf8.RuneCountInString(p.Description) > 500 {
		return ErrInvalid
	}
	if p.X < 0 || p.X >= 12 || p.Y < 0 || p.W < 1 || p.W > 12 || p.H < 1 || p.H > 48 || p.X+p.W > 12 {
		return ErrInvalid
	}
	if p.Y > 10000 {
		return ErrInvalid
	}
	if len(p.Options) == 0 || string(p.Options) == "null" {
		p.Options = json.RawMessage(`{}`)
	}
	if len(p.Options) > 32<<10 || !json.Valid(p.Options) {
		return ErrInvalid
	}
	var obj map[string]any
	if err := json.Unmarshal(p.Options, &obj); err != nil || obj == nil {
		return ErrInvalid
	}
	switch p.Kind {
	case "text", "note", "section":
		if len(p.Query) > 500 {
			return ErrInvalid
		}
	default:
		if p.Query == "" || len(p.Query) > 4000 {
			return ErrInvalid
		}
		if _, err := parser.NewParser(parser.Options{}).ParseExpr(promqlValidationQuery(p.Query)); err != nil {
			return ErrInvalid
		}
	}
	return nil
}

const dashboardColumns = `id, project_id, name, description, tags, variables, created_at, updated_at`

const panelColumns = `id, project_id, dashboard_id, title, kind, query, unit, description,
	x, y, w, h, options, created_at, updated_at`

func scanDashboard(row interface{ Scan(...any) error }) (Dashboard, error) {
	var d Dashboard
	var tagsRaw, varsRaw []byte
	err := row.Scan(&d.ID, &d.ProjectID, &d.Name, &d.Description, &tagsRaw, &varsRaw, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Dashboard{}, ErrNotFound
	}
	if err != nil {
		return Dashboard{}, err
	}
	d.Tags = []string{}
	if len(tagsRaw) > 0 {
		_ = json.Unmarshal(tagsRaw, &d.Tags)
	}
	d.Variables = []DashboardVariable{}
	if len(varsRaw) > 0 {
		_ = json.Unmarshal(varsRaw, &d.Variables)
	}
	d.Panels = []Panel{}
	return d, nil
}

func scanPanel(row interface{ Scan(...any) error }) (Panel, error) {
	var p Panel
	err := row.Scan(&p.ID, &p.ProjectID, &p.DashboardID, &p.Title, &p.Kind, &p.Query, &p.Unit,
		&p.Description, &p.X, &p.Y, &p.W, &p.H, &p.Options, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Panel{}, ErrNotFound
	}
	return p, err
}

// ListDashboards returns every dashboard in the current project with panels.
func (s *Store) ListDashboards(ctx context.Context) ([]Dashboard, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+dashboardColumns+` FROM dashboards WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	out := []Dashboard{}
	index := map[string]int{}
	for rows.Next() {
		d, err := scanDashboard(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		index[d.ID] = len(out)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	panels, err := s.listPanels(ctx, projectID, "")
	if err != nil {
		return nil, err
	}
	for _, p := range panels {
		if i, ok := index[p.DashboardID]; ok {
			out[i].Panels = append(out[i].Panels, p)
		}
	}
	return out, nil
}

func (s *Store) listPanels(ctx context.Context, projectID, dashboardID string) ([]Panel, error) {
	rows, err := s.db.Query(ctx, `SELECT `+panelColumns+` FROM panels
		WHERE project_id = $1 AND ($2 = '' OR dashboard_id = $2)
		ORDER BY dashboard_id, y, x, created_at, id`, projectID, dashboardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Panel{}
	for rows.Next() {
		p, err := scanPanel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetDashboard loads one dashboard and its panels in the current project.
func (s *Store) GetDashboard(ctx context.Context, dashboardID string) (Dashboard, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	d, err := scanDashboard(s.db.QueryRow(ctx, `SELECT `+dashboardColumns+` FROM dashboards WHERE id = $1 AND project_id = $2`, dashboardID, projectID))
	if err != nil {
		return Dashboard{}, err
	}
	panels, err := s.listPanels(ctx, projectID, dashboardID)
	if err != nil {
		return Dashboard{}, err
	}
	d.Panels = panels
	return d, nil
}

// ValidateDashboardInput validates and normalizes a dashboard input, including
// its variables, layout bounds and PromQL queries. Config-as-code and the API
// share this validation so both reject the same shapes.
func ValidateDashboardInput(in DashboardInput) (DashboardInput, error) {
	name, err := validateDashboardName(in.Name)
	if err != nil {
		return DashboardInput{}, err
	}
	desc, err := validateDashboardDescription(in.Description)
	if err != nil {
		return DashboardInput{}, err
	}
	tags, err := normalizeDashboardTags(in.Tags)
	if err != nil {
		return DashboardInput{}, err
	}
	vars, err := validateDashboardVariables(in.Variables)
	if err != nil {
		return DashboardInput{}, err
	}
	if len(in.Panels) > 200 {
		return DashboardInput{}, ErrInvalid
	}
	panels := make([]PanelInput, 0, len(in.Panels))
	for _, pi := range in.Panels {
		p := Panel{
			Title: pi.Title, Kind: pi.Kind, Query: pi.Query, Unit: pi.Unit,
			Description: pi.Description, X: pi.X, Y: pi.Y, W: pi.W, H: pi.H, Options: pi.Options,
		}
		if err := validatePanelFields(&p); err != nil {
			return DashboardInput{}, err
		}
		panels = append(panels, PanelInput{
			Title: p.Title, Kind: p.Kind, Query: p.Query, Unit: p.Unit,
			Description: p.Description, X: p.X, Y: p.Y, W: p.W, H: p.H, Options: p.Options,
		})
	}
	out := in
	out.Name = name
	out.Description = desc
	out.Tags = tags
	out.Variables = vars
	out.Panels = panels
	return out, nil
}

// CreateDashboard inserts one dashboard and its initial panels atomically.
func (s *Store) CreateDashboard(ctx context.Context, in DashboardInput) (Dashboard, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	normalized, err := ValidateDashboardInput(in)
	if err != nil {
		return Dashboard{}, err
	}
	in = normalized
	panels := make([]Panel, 0, len(in.Panels))
	for _, pi := range in.Panels {
		panels = append(panels, Panel{
			ID: id.New("pan"), ProjectID: projectID, Title: pi.Title, Kind: pi.Kind,
			Query: pi.Query, Unit: pi.Unit, Description: pi.Description,
			X: pi.X, Y: pi.Y, W: pi.W, H: pi.H, Options: pi.Options,
		})
	}
	tagsJSON, _ := json.Marshal(in.Tags)
	varsJSON, _ := json.Marshal(in.Variables)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	defer tx.Rollback(ctx)
	d, err := scanDashboard(tx.QueryRow(ctx, `
		INSERT INTO dashboards (id, project_id, name, description, tags, variables)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb)
		RETURNING `+dashboardColumns,
		id.New("dsh"), projectID, in.Name, in.Description, string(tagsJSON), string(varsJSON)))
	if err != nil {
		if isUniqueViolation(err) {
			return Dashboard{}, ErrExists
		}
		return Dashboard{}, err
	}
	for i := range panels {
		panels[i].DashboardID = d.ID
		inserted, err := scanPanel(tx.QueryRow(ctx, `
			INSERT INTO panels (id, project_id, dashboard_id, title, kind, query, unit, description, x, y, w, h, options)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb)
			RETURNING `+panelColumns,
			panels[i].ID, projectID, d.ID, panels[i].Title, panels[i].Kind, panels[i].Query,
			panels[i].Unit, panels[i].Description, panels[i].X, panels[i].Y, panels[i].W, panels[i].H,
			string(panels[i].Options)))
		if err != nil {
			return Dashboard{}, err
		}
		panels[i] = inserted
	}
	if err := tx.Commit(ctx); err != nil {
		return Dashboard{}, err
	}
	d.Panels = panels
	return d, nil
}

// UpdateDashboard applies a partial dashboard update with optional
// updated_at precondition.
func (s *Store) UpdateDashboard(ctx context.Context, dashboardID string, patch DashboardPatch) (Dashboard, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanDashboard(tx.QueryRow(ctx, `SELECT `+dashboardColumns+` FROM dashboards
		WHERE id = $1 AND project_id = $2 FOR UPDATE`, dashboardID, projectID))
	if err != nil {
		return Dashboard{}, err
	}
	if patch.ExpectedUpdatedAt != nil && !patch.ExpectedUpdatedAt.UTC().Equal(current.UpdatedAt.UTC()) {
		return Dashboard{}, ErrConflict
	}
	next := current
	if patch.Name != nil {
		name, err := validateDashboardName(*patch.Name)
		if err != nil {
			return Dashboard{}, err
		}
		next.Name = name
	}
	if patch.Description != nil {
		desc, err := validateDashboardDescription(*patch.Description)
		if err != nil {
			return Dashboard{}, err
		}
		next.Description = desc
	}
	if patch.Tags != nil {
		tags, err := normalizeDashboardTags(*patch.Tags)
		if err != nil {
			return Dashboard{}, err
		}
		next.Tags = tags
	}
	if patch.Variables != nil {
		vars, err := validateDashboardVariables(*patch.Variables)
		if err != nil {
			return Dashboard{}, err
		}
		next.Variables = vars
	}
	tagsJSON, _ := json.Marshal(next.Tags)
	varsJSON, _ := json.Marshal(next.Variables)
	updated, err := scanDashboard(tx.QueryRow(ctx, `
		UPDATE dashboards SET name = $3, description = $4, tags = $5::jsonb, variables = $6::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+dashboardColumns,
		dashboardID, projectID, next.Name, next.Description, string(tagsJSON), string(varsJSON)))
	if err != nil {
		if isUniqueViolation(err) {
			return Dashboard{}, ErrExists
		}
		return Dashboard{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Dashboard{}, err
	}
	panels, err := s.listPanels(ctx, projectID, dashboardID)
	if err != nil {
		return Dashboard{}, err
	}
	updated.Panels = panels
	return updated, nil
}

// DeleteDashboard removes a dashboard and its panels in the current project.
func (s *Store) DeleteDashboard(ctx context.Context, dashboardID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM dashboards WHERE id = $1 AND project_id = $2`, dashboardID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreatePanel appends one validated panel to a dashboard in the current
// project.
func (s *Store) CreatePanel(ctx context.Context, dashboardID string, in PanelInput) (Panel, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Panel{}, err
	}
	p := Panel{
		ID: id.New("pan"), ProjectID: projectID, DashboardID: dashboardID,
		Title: in.Title, Kind: in.Kind, Query: in.Query, Unit: in.Unit,
		Description: in.Description, X: in.X, Y: in.Y, W: in.W, H: in.H, Options: in.Options,
	}
	if err := validatePanelFields(&p); err != nil {
		return Panel{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Panel{}, err
	}
	defer tx.Rollback(ctx)
	var dashExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM dashboards WHERE id = $1 AND project_id = $2)`, dashboardID, projectID).Scan(&dashExists); err != nil {
		return Panel{}, err
	}
	if !dashExists {
		return Panel{}, ErrNotFound
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM panels WHERE dashboard_id = $1 AND project_id = $2`, dashboardID, projectID).Scan(&count); err != nil {
		return Panel{}, err
	}
	if count >= 200 {
		return Panel{}, ErrInvalid
	}
	created, err := scanPanel(tx.QueryRow(ctx, `
		INSERT INTO panels (id, project_id, dashboard_id, title, kind, query, unit, description, x, y, w, h, options)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb)
		RETURNING `+panelColumns,
		p.ID, projectID, dashboardID, p.Title, p.Kind, p.Query, p.Unit, p.Description,
		p.X, p.Y, p.W, p.H, string(p.Options)))
	if err != nil {
		return Panel{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE dashboards SET updated_at = now() WHERE id = $1 AND project_id = $2`, dashboardID, projectID); err != nil {
		return Panel{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Panel{}, err
	}
	return created, nil
}

// UpdatePanel applies a partial panel update with optional updated_at
// precondition.
func (s *Store) UpdatePanel(ctx context.Context, panelID string, patch PanelPatch) (Panel, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Panel{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Panel{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanPanel(tx.QueryRow(ctx, `SELECT `+panelColumns+` FROM panels
		WHERE id = $1 AND project_id = $2 FOR UPDATE`, panelID, projectID))
	if err != nil {
		return Panel{}, err
	}
	if patch.ExpectedUpdatedAt != nil && !patch.ExpectedUpdatedAt.UTC().Equal(current.UpdatedAt.UTC()) {
		return Panel{}, ErrConflict
	}
	next := current
	if patch.Title != nil {
		next.Title = *patch.Title
	}
	if patch.Kind != nil {
		next.Kind = *patch.Kind
	}
	if patch.Query != nil {
		next.Query = *patch.Query
	}
	if patch.Unit != nil {
		next.Unit = *patch.Unit
	}
	if patch.Description != nil {
		next.Description = *patch.Description
	}
	if patch.X != nil {
		next.X = *patch.X
	}
	if patch.Y != nil {
		next.Y = *patch.Y
	}
	if patch.W != nil {
		next.W = *patch.W
	}
	if patch.H != nil {
		next.H = *patch.H
	}
	if patch.Options != nil {
		next.Options = *patch.Options
	}
	if err := validatePanelFields(&next); err != nil {
		return Panel{}, err
	}
	updated, err := scanPanel(tx.QueryRow(ctx, `
		UPDATE panels SET title = $3, kind = $4, query = $5, unit = $6, description = $7,
			x = $8, y = $9, w = $10, h = $11, options = $12::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+panelColumns,
		panelID, projectID, next.Title, next.Kind, next.Query, next.Unit, next.Description,
		next.X, next.Y, next.W, next.H, string(next.Options)))
	if err != nil {
		return Panel{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE dashboards SET updated_at = now() WHERE id = $1 AND project_id = $2`, next.DashboardID, projectID); err != nil {
		return Panel{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Panel{}, err
	}
	return updated, nil
}

// DeletePanel removes one panel in the current project.
func (s *Store) DeletePanel(ctx context.Context, panelID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	var dashboardID string
	err = s.db.QueryRow(ctx, `DELETE FROM panels WHERE id = $1 AND project_id = $2 RETURNING dashboard_id`, panelID, projectID).Scan(&dashboardID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE dashboards SET updated_at = now() WHERE id = $1 AND project_id = $2`, dashboardID, projectID)
	return err
}

// ReplaceDashboardConfig atomically updates dashboard fields and replaces its
// full panel set, used by Grafana import re-runs and config reconciliation.
func (s *Store) ReplaceDashboardConfig(ctx context.Context, dashboardID string, in DashboardInput) (Dashboard, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	normalized, err := ValidateDashboardInput(in)
	if err != nil {
		return Dashboard{}, err
	}
	if len(normalized.Panels) > 200 {
		return Dashboard{}, ErrInvalid
	}
	tagsJSON, _ := json.Marshal(normalized.Tags)
	varsJSON, _ := json.Marshal(normalized.Variables)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	defer tx.Rollback(ctx)
	d, err := scanDashboard(tx.QueryRow(ctx, `
		UPDATE dashboards SET name = $3, description = $4, tags = $5::jsonb,
			variables = $6::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+dashboardColumns,
		dashboardID, projectID, normalized.Name, normalized.Description, string(tagsJSON), string(varsJSON)))
	if err != nil {
		if isUniqueViolation(err) {
			return Dashboard{}, ErrExists
		}
		return Dashboard{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM panels WHERE dashboard_id = $1 AND project_id = $2`, dashboardID, projectID); err != nil {
		return Dashboard{}, err
	}
	for _, pi := range normalized.Panels {
		inserted, err := scanPanel(tx.QueryRow(ctx, `
			INSERT INTO panels (id, project_id, dashboard_id, title, kind, query, unit, description, x, y, w, h, options)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb)
			RETURNING `+panelColumns,
			id.New("pan"), projectID, dashboardID, pi.Title, pi.Kind, pi.Query, pi.Unit,
			pi.Description, pi.X, pi.Y, pi.W, pi.H, string(pi.Options)))
		if err != nil {
			return Dashboard{}, err
		}
		d.Panels = append(d.Panels, inserted)
	}
	if err := tx.Commit(ctx); err != nil {
		return Dashboard{}, err
	}
	return d, nil
}
