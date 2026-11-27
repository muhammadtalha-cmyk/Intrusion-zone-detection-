package zones

import (
	"errors"
	"intrusionguard/internal/model"
	"math"
	"time"
)

func cross(a, b, c model.Point) float64 { return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X) }
func on(a, b, p model.Point) bool {
	return math.Abs(cross(a, b, p)) < 1e-9 && p.X >= math.Min(a.X, b.X)-1e-9 && p.X <= math.Max(a.X, b.X)+1e-9 && p.Y >= math.Min(a.Y, b.Y)-1e-9 && p.Y <= math.Max(a.Y, b.Y)+1e-9
}
func Inside(p model.Point, poly []model.Point) bool {
	if len(poly) < 3 {
		return false
	}
	inside := false
	j := len(poly) - 1
	for i, a := range poly {
		b := poly[j]
		if on(a, b, p) {
			return true
		}
		if (a.Y > p.Y) != (b.Y > p.Y) && p.X < (b.X-a.X)*(p.Y-a.Y)/(b.Y-a.Y)+a.X {
			inside = !inside
		}
		j = i
	}
	return inside
}
func intersect(a, b, c, d model.Point) bool {
	if on(a, b, c) || on(a, b, d) || on(c, d, a) || on(c, d, b) {
		return true
	}
	return cross(a, b, c)*cross(a, b, d) < 0 && cross(c, d, a)*cross(c, d, b) < 0
}
func Matches(z model.Zone, b model.Box) bool {
	p := model.Point{X: b.X + b.W/2, Y: b.Y + b.H}
	if z.Reference == "center" {
		p.Y = b.Y + b.H/2
	}
	if z.Reference != "any-overlap" {
		return Inside(p, z.Points)
	}
	rect := []model.Point{{X: b.X, Y: b.Y}, {X: b.X + b.W, Y: b.Y}, {X: b.X + b.W, Y: b.Y + b.H}, {X: b.X, Y: b.Y + b.H}}
	for _, p := range rect {
		if Inside(p, z.Points) {
			return true
		}
	}
	for _, p := range z.Points {
		if Inside(p, rect) {
			return true
		}
	}
	for i, a := range z.Points {
		for j, c := range rect {
			if intersect(a, z.Points[(i+1)%len(z.Points)], c, rect[(j+1)%4]) {
				return true
			}
		}
	}
	return false
}
func minute(s string) (int, error) {
	t, e := time.Parse("15:04", s)
	if e != nil {
		return 0, e
	}
	return t.Hour()*60 + t.Minute(), nil
}
func Active(s model.Schedule, t time.Time) bool {
	if len(s.Days) == 0 && len(s.Ranges) == 0 {
		return true
	}
	loc := time.Local
	if s.Timezone != "" {
		var e error
		loc, e = time.LoadLocation(s.Timezone)
		if e != nil {
			return false
		}
	}
	t = t.In(loc)
	day := int(t.Weekday())
	m := t.Hour()*60 + t.Minute()
	hasDay := func(d int) bool {
		if len(s.Days) == 0 {
			return true
		}
		for _, v := range s.Days {
			if v == d {
				return true
			}
		}
		return false
	}
	if len(s.Ranges) == 0 {
		return hasDay(day)
	}
	for _, r := range s.Ranges {
		a, e := minute(r.Start)
		b, f := minute(r.End)
		if e != nil || f != nil {
			continue
		}
		if a < b && hasDay(day) && m >= a && m < b {
			return true
		}
		if a > b && ((m >= a && hasDay(day)) || (m < b && hasDay((day+6)%7))) {
			return true
		}
	}
	return false
}
func Eligible(z model.Zone, b model.Box, all []model.Zone, t time.Time, aspect float64) bool {
	if !z.Enabled || !Active(z.Schedule, t) || b.Score < z.MinConfidence || b.W*b.H < z.MinArea || b.H <= 0 {
		return false
	}
	ratio := b.W / b.H * aspect
	if ratio < z.MinAspect || ratio > z.MaxAspect {
		return false
	}
	for _, ig := range all {
		if ig.Type == "ignore" && ig.Enabled && Active(ig.Schedule, t) && Matches(ig, b) {
			return false
		}
	}
	return Matches(z, b)
}
func Validate(z model.Zone) error {
	if z.Type != "intrusion" && z.Type != "ignore" {
		return errors.New("supported zone types: intrusion, ignore; tripwire is an extension")
	}
	if len(z.Points) < 3 || len(z.Points) > 100 {
		return errors.New("polygon requires 3–100 points")
	}
	area := 0.
	for i, p := range z.Points {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
			return errors.New("points must be normalized 0–1")
		}
		q := z.Points[(i+1)%len(z.Points)]
		area += p.X*q.Y - q.X*p.Y
	}
	if math.Abs(area) < 1e-8 {
		return errors.New("polygon has zero area")
	}
	for i := range z.Points {
		for j := i + 1; j < len(z.Points); j++ {
			if j == i+1 || (i == 0 && j == len(z.Points)-1) {
				continue
			}
			if intersect(z.Points[i], z.Points[(i+1)%len(z.Points)], z.Points[j], z.Points[(j+1)%len(z.Points)]) {
				return errors.New("polygon edges must not cross")
			}
		}
	}
	if z.Reference != "foot" && z.Reference != "center" && z.Reference != "any-overlap" {
		return errors.New("invalid reference point")
	}
	if z.Dwell < 0 || z.Frames < 0 || (z.Dwell == 0 && z.Frames == 0) || z.Cooldown < 0 || z.Cooldown > 86400 || z.MinConfidence < 0 || z.MinConfidence > 1 || z.MinArea < 0 || z.MinArea > 1 || z.MinAspect <= 0 || z.MaxAspect < z.MinAspect {
		return errors.New("invalid zone thresholds")
	}
	if z.Schedule.Timezone != "" {
		if _, e := time.LoadLocation(z.Schedule.Timezone); e != nil {
			return errors.New("invalid timezone")
		}
	}
	for _, d := range z.Schedule.Days {
		if d < 0 || d > 6 {
			return errors.New("days must be 0 (Sunday) to 6")
		}
	}
	for _, r := range z.Schedule.Ranges {
		a, e := minute(r.Start)
		b, f := minute(r.End)
		if e != nil || f != nil || a == b {
			return errors.New("invalid schedule range")
		}
	}
	return nil
}

// Machine is per (zone, track). Missing observations reset consecutive evidence,
// but retain the episode through the dropout grace period. Cooldown requires a new entry.
type Machine struct {
	State              string
	Start, Last, Until time.Time
	Hits               int
	Continuous         time.Duration
	Previous           bool
}

func (m *Machine) Step(t time.Time, present bool, z model.Zone, drop time.Duration) (created, confirmed, ended bool) {
	if m.State == "" {
		m.State = "idle"
	}
	if m.State == "cooldown" {
		if t.Before(m.Until) || present {
			return
		}
		m.State = "idle"
	}
	if m.State == "idle" {
		if !present {
			return
		}
		m.State = "candidate"
		m.Start = t
		m.Last = t
		m.Hits = 0
		created = true
	}
	if present {
		if m.Previous {
			m.Continuous += t.Sub(m.Last)
		}
		m.Last = t
		m.Hits++
		if m.State == "candidate" && ((z.Frames > 0 && m.Hits >= z.Frames) || (z.Dwell > 0 && m.Continuous.Seconds() >= z.Dwell)) {
			m.State = "confirmed"
			confirmed = true
		}
	} else {
		m.Hits = 0
		if t.Sub(m.Last) > drop {
			ended = true
			m.State = "cooldown"
			m.Until = t.Add(time.Duration(z.Cooldown * float64(time.Second)))
		}
	}
	m.Previous = present
	return
}
