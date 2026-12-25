// Package oncall resolves multi-layer rotations, overrides, DST-aware shift
// timelines and RFC 5545 iCal feeds without external dependencies.
package oncall

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type Member struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Schedule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

type Layer struct {
	ID           string    `json:"id"`
	ScheduleID   string    `json:"scheduleId"`
	Name         string    `json:"name"`
	Position     int       `json:"position"`
	RotationType string    `json:"rotationType"` // "daily", "weekly", "custom"
	ShiftHours   int       `json:"shiftHours"`
	Members      []Member  `json:"members"`
	StartsAt     time.Time `json:"startsAt"`
}

type Override struct {
	ID         string    `json:"id"`
	ScheduleID string    `json:"scheduleId"`
	UserName   string    `json:"userName"`
	UserEmail  string    `json:"userEmail"`
	StartsAt   time.Time `json:"startsAt"`
	EndsAt     time.Time `json:"endsAt"`
	Reason     string    `json:"reason,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Shift struct {
	LayerID    string    `json:"layerId"`
	LayerName  string    `json:"layerName"`
	UserName   string    `json:"userName"`
	UserEmail  string    `json:"userEmail"`
	StartsAt   time.Time `json:"startsAt"`
	EndsAt     time.Time `json:"endsAt"`
	IsOverride bool      `json:"isOverride"`
	Reason     string    `json:"reason,omitempty"`
}

type Resolution struct {
	ScheduleID   string  `json:"scheduleId"`
	ScheduleName string  `json:"scheduleName"`
	Timezone     string  `json:"timezone"`
	Primary      *Shift  `json:"primary,omitempty"`
	Secondary    *Shift  `json:"secondary,omitempty"`
	Shifts       []Shift `json:"shifts"`
}

func loadLocation(tz string) *time.Location {
	if strings.TrimSpace(tz) == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil {
		return time.UTC
	}
	return loc
}

func layerDuration(l Layer) time.Duration {
	if l.ShiftHours > 0 {
		return time.Duration(l.ShiftHours) * time.Hour
	}
	switch l.RotationType {
	case "daily":
		return 24 * time.Hour
	case "weekly", "":
		return 7 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// shiftForLayer advances in wall-clock time for daily/weekly rotations so
// handoffs stay pinned to local hour across DST transitions.
func shiftBounds(l Layer, loc *time.Location, at time.Time) (Member, time.Time, time.Time, bool) {
	if len(l.Members) == 0 {
		return Member{}, time.Time{}, time.Time{}, false
	}
	start := l.StartsAt.In(loc)
	if start.IsZero() {
		start = time.Date(2026, 1, 1, 9, 0, 0, 0, loc)
	}
	cur := at.In(loc)
	if cur.Before(start) {
		end := advanceWall(start, l, loc, 1)
		return l.Members[0], start.UTC(), end.UTC(), true
	}

	if l.RotationType == "daily" || l.RotationType == "weekly" || l.RotationType == "" {
		stepDays := 1
		if l.RotationType != "daily" {
			stepDays = 7
		}
		// Compute local calendar day delta ignoring DST length skew.
		startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
		curDay := time.Date(cur.Year(), cur.Month(), cur.Day(), 0, 0, 0, 0, time.UTC)
		days := int(curDay.Sub(startDay) / (24 * time.Hour))
		idx := days / stepDays
		if idx < 0 {
			idx = 0
		}
		s := start.AddDate(0, 0, idx*stepDays)
		e := start.AddDate(0, 0, (idx+1)*stepDays)
		if cur.Before(s) {
			idx--
			s = start.AddDate(0, 0, idx*stepDays)
			e = start.AddDate(0, 0, (idx+1)*stepDays)
		} else if !cur.Before(e) {
			idx++
			s = start.AddDate(0, 0, idx*stepDays)
			e = start.AddDate(0, 0, (idx+1)*stepDays)
		}
		if idx < 0 {
			idx = 0
		}
		return l.Members[idx%len(l.Members)], s.UTC(), e.UTC(), true
	}

	dur := layerDuration(l)
	elapsed := cur.Sub(start)
	idx := int(elapsed / dur)
	if idx < 0 {
		idx = 0
	}
	s := start.Add(time.Duration(idx) * dur)
	e := s.Add(dur)
	return l.Members[idx%len(l.Members)], s.UTC(), e.UTC(), true
}

func advanceWall(base time.Time, l Layer, loc *time.Location, steps int) time.Time {
	if l.RotationType == "daily" {
		return base.In(loc).AddDate(0, 0, steps)
	}
	if l.RotationType == "weekly" || l.RotationType == "" {
		return base.In(loc).AddDate(0, 0, steps*7)
	}
	return base.In(loc).Add(time.Duration(steps) * layerDuration(l))
}

func latestOverride(overrides []Override, at time.Time) (Override, bool) {
	var best Override
	found := false
	for _, ov := range overrides {
		if !at.Before(ov.StartsAt) && at.Before(ov.EndsAt) {
			if !found || ov.CreatedAt.After(best.CreatedAt) || (ov.CreatedAt.Equal(best.CreatedAt) && ov.ID > best.ID) {
				best = ov
				found = true
			}
		}
	}
	return best, found
}

func sameResponder(aName, aEmail, bName, bEmail string) bool {
	ae := strings.ToLower(strings.TrimSpace(aEmail))
	be := strings.ToLower(strings.TrimSpace(bEmail))
	if ae != "" && be != "" {
		return ae == be
	}
	return strings.EqualFold(strings.TrimSpace(aName), strings.TrimSpace(bName))
}

// Resolve computes who is on call for a schedule at a given instant.
// Overlapping overrides resolve deterministically: most recently created wins.
func Resolve(sched Schedule, layers []Layer, overrides []Override, at time.Time) Resolution {
	loc := loadLocation(sched.Timezone)
	sorted := append([]Layer(nil), layers...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Position != sorted[j].Position {
			return sorted[i].Position < sorted[j].Position
		}
		return sorted[i].Name < sorted[j].Name
	})

	var shifts []Shift
	for _, l := range sorted {
		m, s, e, ok := shiftBounds(l, loc, at)
		if !ok {
			continue
		}
		shifts = append(shifts, Shift{
			LayerID: l.ID, LayerName: l.Name, UserName: m.Name, UserEmail: m.Email,
			StartsAt: s, EndsAt: e,
		})
	}
	res := Resolution{
		ScheduleID:   sched.ID,
		ScheduleName: sched.Name,
		Timezone:     sched.Timezone,
		Shifts:       shifts,
	}
	if ov, ok := latestOverride(overrides, at); ok {
		ovShift := Shift{
			LayerID: "override", LayerName: "Override", UserName: ov.UserName, UserEmail: ov.UserEmail,
			StartsAt: ov.StartsAt.UTC(), EndsAt: ov.EndsAt.UTC(), IsOverride: true, Reason: ov.Reason,
		}
		res.Primary = &ovShift
		for i := range shifts {
			if !sameResponder(ov.UserName, ov.UserEmail, shifts[i].UserName, shifts[i].UserEmail) {
				sec := shifts[i]
				res.Secondary = &sec
				break
			}
		}
		return res
	}
	if len(shifts) > 0 {
		p := shifts[0]
		res.Primary = &p
	}
	if len(shifts) > 1 {
		s := shifts[1]
		res.Secondary = &s
	}
	return res
}

// Timeline expands every non-empty layer and active override across [from, to].
func Timeline(sched Schedule, layers []Layer, overrides []Override, from, to time.Time) []Shift {
	if !to.After(from) {
		return nil
	}
	loc := loadLocation(sched.Timezone)
	sorted := append([]Layer(nil), layers...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Position < sorted[j].Position })

	var out []Shift
	for _, l := range sorted {
		if len(l.Members) == 0 {
			continue
		}
		cursor := from
		for guard := 0; guard < 128 && cursor.Before(to); guard++ {
			m, s, e, ok := shiftBounds(l, loc, cursor)
			if !ok || !e.After(cursor) {
				break
			}
			clampedS := s
			if clampedS.Before(from) {
				clampedS = from
			}
			clampedE := e
			if clampedE.After(to) {
				clampedE = to
			}
			out = append(out, Shift{
				LayerID: l.ID, LayerName: l.Name, UserName: m.Name, UserEmail: m.Email,
				StartsAt: clampedS.UTC(), EndsAt: clampedE.UTC(),
			})
			cursor = e
		}
	}
	for _, ov := range overrides {
		if !ov.EndsAt.After(from) || !ov.StartsAt.Before(to) {
			continue
		}
		s := ov.StartsAt
		if s.Before(from) {
			s = from
		}
		e := ov.EndsAt
		if e.After(to) {
			e = to
		}
		out = append(out, Shift{
			LayerID: "override", LayerName: "Override", UserName: ov.UserName, UserEmail: ov.UserEmail,
			StartsAt: s.UTC(), EndsAt: e.UTC(), IsOverride: true, Reason: ov.Reason,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartsAt.Equal(out[j].StartsAt) {
			return out[i].StartsAt.Before(out[j].StartsAt)
		}
		return out[i].LayerName < out[j].LayerName
	})
	return out
}

func escapeICal(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, ";", "\\;")
	s = strings.ReplaceAll(s, ",", "\\,")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return strings.ReplaceAll(s, "\r", "")
}

// RenderICal emits an RFC 5545 calendar for the given schedule shifts.
// When filterEmail is non-empty, only shifts matching that email are emitted.
func RenderICal(sched Schedule, shifts []Shift, filterEmail string) string {
	filter := strings.ToLower(strings.TrimSpace(filterEmail))
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//crowsnest//oncall//EN\r\nCALSCALE:GREGORIAN\r\n")
	fmt.Fprintf(&b, "X-WR-CALNAME:%s\r\n", escapeICal("On-call: "+sched.Name))
	for i, sh := range shifts {
		if filter != "" && strings.ToLower(strings.TrimSpace(sh.UserEmail)) != filter {
			continue
		}
		b.WriteString("BEGIN:VEVENT\r\n")
		fmt.Fprintf(&b, "UID:%s-%s-%d@crowsnest\r\n", escapeICal(sched.ID), escapeICal(sh.LayerID), i)
		fmt.Fprintf(&b, "DTSTART:%s\r\n", sh.StartsAt.UTC().Format("20060102T150405Z"))
		fmt.Fprintf(&b, "DTEND:%s\r\n", sh.EndsAt.UTC().Format("20060102T150405Z"))
		summary := fmt.Sprintf("%s (%s) - %s", sh.UserName, sh.LayerName, sched.Name)
		if sh.IsOverride && sh.Reason != "" {
			summary += " [" + sh.Reason + "]"
		}
		fmt.Fprintf(&b, "SUMMARY:%s\r\n", escapeICal(summary))
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}
