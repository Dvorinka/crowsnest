// Package alerting is crowsnest's unified alert rule engine: rule validation,
// evaluation across every signal kind, state transitions, and the bounded
// 24-hour would-have-fired preview.
package alerting

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/metrics"
)

const (
	KindPromQL  = "promql"
	KindQuery   = "query"
	KindErrors  = "errors"
	KindUptime  = "uptime"
	KindDomain  = "domain"
	KindProduct = "product"

	SeverityInfo     = "info"
	SeverityWarn     = "warn"
	SeverityCritical = "critical"

	StateInactive = "inactive"
	StatePending  = "pending"
	StateFiring   = "firing"

	DefaultWindowSeconds = 300
	MinWindowSeconds     = 60
	MaxWindowSeconds     = 604800
	MaxForSeconds        = 86400
)

// AlertRule is one project-scoped unified alert rule. It is also the storage
// model used by internal/store.
type AlertRule struct {
	ID            string         `json:"id"`
	ProjectID     string         `json:"projectId"`
	WorkspaceID   string         `json:"-"`
	Name          string         `json:"name"`
	Kind          string         `json:"kind"`
	Expr          string         `json:"expr"`
	Condition     string         `json:"condition"`
	Threshold     float64        `json:"threshold"`
	ForSeconds    int            `json:"forSeconds"`
	WindowSeconds int            `json:"windowSeconds"`
	Severity      string         `json:"severity"`
	Enabled       bool           `json:"enabled"`
	ChannelID     *string        `json:"channelId"`
	Labels        map[string]any `json:"labels"`
	Annotations   map[string]any `json:"annotations"`
	State         string         `json:"state"`
	PendingSince  *time.Time     `json:"pendingSince,omitempty"`
	FiringSince   *time.Time     `json:"firingSince,omitempty"`
	LastEvalAt    *time.Time     `json:"lastEvalAt,omitempty"`
	LastValue     *float64       `json:"lastValue,omitempty"`
	LastError     string         `json:"lastError"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// Alert is one firing or resolved alert row owned by a rule.
type Alert struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"projectId"`
	RuleID      string         `json:"ruleId"`
	RuleName    string         `json:"ruleName,omitempty"`
	Fingerprint string         `json:"fingerprint"`
	State       string         `json:"state"`
	Severity    string         `json:"severity"`
	Title       string         `json:"title"`
	Summary     string         `json:"summary"`
	Value       *float64       `json:"value,omitempty"`
	Labels      map[string]any `json:"labels"`
	IncidentID  *string        `json:"incidentId"`
	FiredAt     time.Time      `json:"firedAt"`
	ResolvedAt  *time.Time     `json:"resolvedAt,omitempty"`
}

// RuleError describes one validation failure with a stable API code.
type RuleError struct {
	Code    string
	Message string
}

func (e *RuleError) Error() string { return e.Message }

func ruleErr(code, message string) error {
	return &RuleError{Code: code, Message: message}
}

// ValidKinds reports whether kind is one of the six supported rule kinds.
func ValidKind(kind string) bool {
	switch kind {
	case KindPromQL, KindQuery, KindErrors, KindUptime, KindDomain, KindProduct:
		return true
	}
	return false
}

// DefaultCondition returns the per-kind condition used when a rule omits one.
func DefaultCondition(kind string) string {
	switch kind {
	case KindPromQL:
		return ">"
	case KindQuery, KindErrors, KindUptime:
		return "count_above"
	case KindDomain:
		return "expiry_days"
	case KindProduct:
		return "traffic_drop"
	}
	return ""
}

// NormalizeSeverity maps legacy warning to warn and rejects unknown levels.
func NormalizeSeverity(severity string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "", SeverityWarn, "warning":
		return SeverityWarn, true
	case SeverityInfo:
		return SeverityInfo, true
	case SeverityCritical:
		return SeverityCritical, true
	}
	return "", false
}

// NormalizeRule trims, defaults and validates a rule in place. It does not
// check channel ownership because that requires the project workspace from
// the store.
func NormalizeRule(r *AlertRule) error {
	if r == nil {
		return ruleErr("invalid_rule", "Rule is required.")
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 120 {
		return ruleErr("invalid_name", "Enter a rule name up to 120 characters.")
	}
	r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
	if !ValidKind(r.Kind) {
		return ruleErr("invalid_kind", "Use promql, query, errors, uptime, domain or product.")
	}
	r.Expr = strings.TrimSpace(r.Expr)
	if r.Expr == "" && (r.Kind == KindPromQL || r.Kind == KindQuery) {
		return ruleErr("invalid_expr", "Enter an expression for this rule kind.")
	}
	if r.Kind == KindPromQL {
		if _, err := metrics.ParseExpr(r.Expr); err != nil {
			return ruleErr("invalid_expr", "Invalid PromQL expression: "+err.Error())
		}
	}

	r.Condition = strings.ToLower(strings.TrimSpace(r.Condition))
	if r.Condition == "" {
		r.Condition = DefaultCondition(r.Kind)
	}
	if err := validateCondition(r.Kind, &r.Condition); err != nil {
		return err
	}

	if math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0) {
		return ruleErr("invalid_threshold", "Threshold must be a finite number.")
	}
	switch r.Kind {
	case KindQuery, KindErrors, KindUptime:
		if r.Threshold < 0 {
			return ruleErr("invalid_threshold", "Threshold must be zero or greater.")
		}
	case KindDomain:
		if r.Threshold < 0 || r.Threshold > 36500 {
			return ruleErr("invalid_threshold", "Domain expiry threshold must be between 0 and 36500 days.")
		}
	case KindProduct:
		if r.Threshold < 0 || r.Threshold > 100 {
			return ruleErr("invalid_threshold", "Product threshold must be between 0 and 100 percent.")
		}
	}

	if r.ForSeconds < 0 || r.ForSeconds > MaxForSeconds {
		return ruleErr("invalid_for", "Use a for duration between 0 and 86400 seconds.")
	}
	if r.WindowSeconds == 0 {
		r.WindowSeconds = DefaultWindowSeconds
	}
	if r.WindowSeconds < MinWindowSeconds || r.WindowSeconds > MaxWindowSeconds {
		return ruleErr("invalid_window", "Use a window between 60 and 604800 seconds.")
	}

	sev, ok := NormalizeSeverity(r.Severity)
	if !ok {
		return ruleErr("invalid_severity", "Use info, warn or critical.")
	}
	r.Severity = sev

	if r.ChannelID != nil {
		trimmed := strings.TrimSpace(*r.ChannelID)
		if trimmed == "" {
			r.ChannelID = nil
		} else {
			if len(trimmed) > 128 {
				return ruleErr("invalid_channel", "That notification channel id is too long.")
			}
			r.ChannelID = &trimmed
		}
	}
	if r.Labels == nil {
		r.Labels = map[string]any{}
	}
	if r.Annotations == nil {
		r.Annotations = map[string]any{}
	}
	if raw, err := json.Marshal(r.Labels); err != nil {
		return ruleErr("invalid_labels", "Labels must be a JSON object.")
	} else if len(raw) > 64*1024 {
		return ruleErr("invalid_labels", "Labels must stay under 64 KiB.")
	}
	if raw, err := json.Marshal(r.Annotations); err != nil {
		return ruleErr("invalid_annotations", "Annotations must be a JSON object.")
	} else if len(raw) > 64*1024 {
		return ruleErr("invalid_annotations", "Annotations must stay under 64 KiB.")
	}
	if r.Kind == KindQuery {
		signal := QuerySignal(*r)
		switch signal {
		case "logs", "traces":
		default:
			return ruleErr("invalid_signal", "Query rules use signal logs or traces in labels.signal.")
		}
		if strings.ToLower(strings.TrimSpace(r.Expr)) == "" {
			return ruleErr("invalid_expr", "Enter a query for this rule kind.")
		}
	}
	return nil
}

func validateCondition(kind string, condition *string) error {
	switch kind {
	case KindPromQL:
		switch *condition {
		case ">", "gt":
			*condition = ">"
		case ">=", "gte":
			*condition = ">="
		case "<", "lt":
			*condition = "<"
		case "<=", "lte":
			*condition = "<="
		case "==", "eq":
			*condition = "=="
		case "!=", "ne":
			*condition = "!="
		default:
			return ruleErr("invalid_condition", "Use one of >, >=, <, <=, == or !=.")
		}
	case KindQuery, KindErrors, KindUptime:
		switch *condition {
		case "count_above", "count_below", "absence":
		default:
			return ruleErr("invalid_condition", "Use count_above, count_below or absence.")
		}
	case KindDomain:
		switch *condition {
		case "expiry_days", "expiry_days_below":
			*condition = "expiry_days"
		default:
			return ruleErr("invalid_condition", "Use expiry_days for domain rules.")
		}
	case KindProduct:
		switch *condition {
		case "traffic_drop", "conversion_drop", "vitals_regression":
		default:
			return ruleErr("invalid_condition", "Use traffic_drop, conversion_drop or vitals_regression for product rules.")
		}
	default:
		return ruleErr("invalid_kind", "Use promql, query, errors, uptime, domain or product.")
	}
	return nil
}

// QuerySignal reads labels.signal (or annotations.signal) for query rules,
// defaulting to logs.
func QuerySignal(r AlertRule) string {
	for _, m := range []map[string]any{r.Labels, r.Annotations} {
		if m == nil {
			continue
		}
		if raw, ok := m["signal"]; ok {
			if s, ok := raw.(string); ok {
				switch strings.ToLower(strings.TrimSpace(s)) {
				case "", "logs", "log":
					return "logs"
				case "traces", "trace":
					return "traces"
				default:
					return strings.ToLower(strings.TrimSpace(s))
				}
			}
		}
	}
	return "logs"
}

// Fingerprint returns the stable alert fingerprint for a set of labels.
func Fingerprint(labels map[string]string) string {
	if len(labels) == 0 {
		return "default"
	}
	filtered := make(map[string]string, len(labels))
	for k, v := range labels {
		if k == "" || k == "__name__" {
			continue
		}
		filtered[k] = v
	}
	if len(filtered) == 0 {
		return "default"
	}
	raw, err := json.Marshal(filtered)
	if err != nil {
		return "default"
	}
	return string(raw)
}

// LabelString returns a trimmed string label value.
func LabelString(labels map[string]any, key string) string {
	if labels == nil {
		return ""
	}
	if raw, ok := labels[key]; ok {
		if s, ok := raw.(string); ok {
			return strings.TrimSpace(s)
		}
		return strings.TrimSpace(fmt.Sprint(raw))
	}
	return ""
}
