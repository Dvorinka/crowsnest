package oncall

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type pagerDutyUserRef struct {
	Summary string `json:"summary"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	User    *struct {
		Summary string `json:"summary"`
		Name    string `json:"name"`
		Email   string `json:"email"`
	} `json:"user"`
}

type pagerDutyLayer struct {
	Name                   string             `json:"name"`
	Start                  string             `json:"start"`
	RotationTurnLengthSecs int                `json:"rotation_turn_length_seconds"`
	Users                  []pagerDutyUserRef `json:"users"`
}

type pagerDutySchedule struct {
	Name           string           `json:"name"`
	TimeZone       string           `json:"time_zone"`
	Description    string           `json:"description"`
	ScheduleLayers []pagerDutyLayer `json:"schedule_layers"`
}

type opsgenieParticipant struct {
	Name     string `json:"name"`
	Username string `json:"username"`
	ID       string `json:"id"`
}

type opsgenieRotation struct {
	Name         string                `json:"name"`
	StartDate    string                `json:"startDate"`
	Type         string                `json:"type"`
	Length       int                   `json:"length"`
	Participants []opsgenieParticipant `json:"participants"`
}

type opsgenieSchedule struct {
	Name        string             `json:"name"`
	Timezone    string             `json:"timezone"`
	Description string             `json:"description"`
	Rotations   []opsgenieRotation `json:"rotations"`
}

// ImportScheduleJSON parses a PagerDuty or Opsgenie schedule JSON document
// (either wrapped in "schedule"/"data" or flat at top level) into a Schedule
// and its rotation layers.
func ImportScheduleJSON(provider string, raw []byte) (Schedule, []Layer, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return Schedule{}, nil, errors.New("schedule JSON payload is empty")
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" || p == "auto" {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(raw, &probe); err != nil {
			return Schedule{}, nil, fmt.Errorf("invalid schedule JSON: %w", err)
		}
		switch {
		case hasAnyKey(probe, "schedule", "schedule_layers"):
			p = "pagerduty"
		case hasAnyKey(probe, "data", "rotations"):
			p = "opsgenie"
		default:
			return Schedule{}, nil, errors.New("could not detect schedule provider; specify pagerduty or opsgenie")
		}
	}
	switch p {
	case "pagerduty":
		return importPagerDuty(raw)
	case "opsgenie":
		return importOpsgenie(raw)
	default:
		return Schedule{}, nil, fmt.Errorf("unsupported schedule provider %q; use auto, pagerduty or opsgenie", provider)
	}
}

func hasAnyKey(m map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func normalizeTimezone(tz string) string {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return "UTC"
	}
	return tz
}

func importPagerDuty(raw []byte) (Schedule, []Layer, error) {
	var wrapper struct {
		Schedule *pagerDutySchedule `json:"schedule"`
	}
	var pd pagerDutySchedule
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return Schedule{}, nil, fmt.Errorf("invalid PagerDuty JSON: %w", err)
	}
	if wrapper.Schedule != nil {
		pd = *wrapper.Schedule
	} else if err := json.Unmarshal(raw, &pd); err != nil {
		return Schedule{}, nil, fmt.Errorf("invalid PagerDuty schedule JSON: %w", err)
	}
	name := strings.TrimSpace(pd.Name)
	if name == "" {
		return Schedule{}, nil, errors.New("PagerDuty schedule name is required")
	}
	layers := make([]Layer, 0, len(pd.ScheduleLayers))
	for i, pl := range pd.ScheduleLayers {
		members := make([]Member, 0, len(pl.Users))
		for _, u := range pl.Users {
			uName := strings.TrimSpace(u.Summary)
			if uName == "" {
				uName = strings.TrimSpace(u.Name)
			}
			uEmail := strings.TrimSpace(u.Email)
			if u.User != nil {
				if uName == "" {
					uName = strings.TrimSpace(u.User.Summary)
				}
				if uName == "" {
					uName = strings.TrimSpace(u.User.Name)
				}
				if uEmail == "" {
					uEmail = strings.TrimSpace(u.User.Email)
				}
			}
			if uName == "" && uEmail == "" {
				continue
			}
			if uName == "" {
				uName = uEmail
			}
			members = append(members, Member{Name: uName, Email: uEmail})
		}
		if len(members) == 0 {
			continue
		}
		rotType := "weekly"
		shiftHours := 0
		secs := pl.RotationTurnLengthSecs
		switch {
		case secs == 604800 || secs == 0:
			rotType = "weekly"
		case secs > 0 && secs <= 86400:
			rotType = "daily"
		default:
			rotType = "custom"
			shiftHours = max(1, secs/3600)
		}
		layerName := strings.TrimSpace(pl.Name)
		if layerName == "" {
			layerName = fmt.Sprintf("Layer %d", i+1)
		}
		var startsAt time.Time
		if ts := strings.TrimSpace(pl.Start); ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				startsAt = parsed.UTC()
			}
		}
		layers = append(layers, Layer{
			Name:         layerName,
			Position:     i,
			RotationType: rotType,
			ShiftHours:   shiftHours,
			Members:      members,
			StartsAt:     startsAt,
		})
	}
	if len(layers) == 0 {
		return Schedule{}, nil, errors.New("PagerDuty schedule must include at least one layer with a member")
	}
	return Schedule{Name: name, Timezone: normalizeTimezone(pd.TimeZone)}, layers, nil
}

func importOpsgenie(raw []byte) (Schedule, []Layer, error) {
	var wrapper struct {
		Data *opsgenieSchedule `json:"data"`
	}
	var og opsgenieSchedule
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return Schedule{}, nil, fmt.Errorf("invalid Opsgenie JSON: %w", err)
	}
	if wrapper.Data != nil {
		og = *wrapper.Data
	} else if err := json.Unmarshal(raw, &og); err != nil {
		return Schedule{}, nil, fmt.Errorf("invalid Opsgenie schedule JSON: %w", err)
	}
	name := strings.TrimSpace(og.Name)
	if name == "" {
		return Schedule{}, nil, errors.New("Opsgenie schedule name is required")
	}
	layers := make([]Layer, 0, len(og.Rotations))
	for i, rot := range og.Rotations {
		members := make([]Member, 0, len(rot.Participants))
		for _, part := range rot.Participants {
			pName := strings.TrimSpace(part.Name)
			pEmail := ""
			if strings.Contains(part.Username, "@") {
				pEmail = strings.TrimSpace(part.Username)
			}
			if pName == "" {
				pName = strings.TrimSpace(part.Username)
			}
			if pName == "" {
				pName = strings.TrimSpace(part.ID)
			}
			if pName == "" {
				continue
			}
			members = append(members, Member{Name: pName, Email: pEmail})
		}
		if len(members) == 0 {
			continue
		}
		rotType := "weekly"
		shiftHours := 0
		switch strings.ToLower(strings.TrimSpace(rot.Type)) {
		case "daily":
			rotType = "daily"
		case "weekly", "":
			rotType = "weekly"
		case "hourly":
			rotType = "custom"
			shiftHours = max(1, rot.Length)
		default:
			rotType = "custom"
			shiftHours = max(1, rot.Length)
		}
		layerName := strings.TrimSpace(rot.Name)
		if layerName == "" {
			layerName = fmt.Sprintf("Rotation %d", i+1)
		}
		var startsAt time.Time
		if ts := strings.TrimSpace(rot.StartDate); ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				startsAt = parsed.UTC()
			}
		}
		layers = append(layers, Layer{
			Name:         layerName,
			Position:     i,
			RotationType: rotType,
			ShiftHours:   shiftHours,
			Members:      members,
			StartsAt:     startsAt,
		})
	}
	if len(layers) == 0 {
		return Schedule{}, nil, errors.New("Opsgenie schedule must include at least one rotation with a participant")
	}
	return Schedule{Name: name, Timezone: normalizeTimezone(og.Timezone)}, layers, nil
}
