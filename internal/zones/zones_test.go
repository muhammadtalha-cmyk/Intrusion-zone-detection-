package zones

import (
	"intrusionguard/internal/model"
	"testing"
	"time"
)

func polygon() []model.Point {
	return []model.Point{{X: .2, Y: .2}, {X: .8, Y: .2}, {X: .8, Y: .8}, {X: .2, Y: .8}}
}
func TestPointInPolygon(t *testing.T) {
	for _, tt := range []struct {
		p    model.Point
		want bool
	}{{model.Point{X: .5, Y: .5}, true}, {model.Point{X: .2, Y: .2}, true}, {model.Point{X: .9, Y: .5}, false}, {model.Point{X: .1, Y: .1}, false}} {
		if got := Inside(tt.p, polygon()); got != tt.want {
			t.Fatalf("%v: %v", tt.p, got)
		}
	}
	if Inside(model.Point{}, nil) {
		t.Fatal("empty polygon")
	}
}
func TestOverlapAndIgnore(t *testing.T) {
	z := model.DefaultZone()
	z.Points = polygon()
	b := model.Box{X: .1, Y: .3, W: .2, H: .4, Score: .9}
	now := time.Now()
	if !Eligible(z, b, []model.Zone{z}, now, 1) {
		t.Fatal("foot boundary should count")
	}
	ig := z
	ig.Type = "ignore"
	if Eligible(z, b, []model.Zone{z, ig}, now, 1) {
		t.Fatal("ignore must win")
	}
	ig.Enabled = false
	if !Eligible(z, b, []model.Zone{ig}, now, 1) {
		t.Fatal("disabled ignore")
	}
	b = model.Box{X: .1, Y: .4, W: .8, H: .01, Score: .9}
	z.Reference = "any-overlap"
	if !Matches(z, b) {
		t.Fatal("edge crossing overlap")
	}
	z.Points = []model.Point{{X: .4, Y: .4}, {X: .6, Y: .4}, {X: .6, Y: .6}, {X: .4, Y: .6}}
	b = model.Box{X: .1, Y: .1, W: .8, H: .8}
	if !Matches(z, b) {
		t.Fatal("contained polygon")
	}
}
func TestSchedules(t *testing.T) {
	s := model.Schedule{Timezone: "UTC", Days: []int{1}, Ranges: []model.TimeRange{{Start: "22:00", End: "06:00"}}}
	for _, tt := range []struct {
		stamp string
		want  bool
	}{{"2026-11-09T23:00:00Z", true}, {"2026-11-10T05:59:00Z", true}, {"2026-11-10T06:00:00Z", false}, {"2026-11-10T23:00:00Z", false}, {"2026-11-09T05:00:00Z", false}} {
		d, _ := time.Parse(time.RFC3339, tt.stamp)
		if Active(s, d) != tt.want {
			t.Fatal(tt.stamp)
		}
	}
	s = model.Schedule{Timezone: "Asia/Karachi", Days: []int{2}, Ranges: []model.TimeRange{{Start: "09:00", End: "10:00"}}}
	d, _ := time.Parse(time.RFC3339, "2026-11-10T04:30:00Z")
	if !Active(s, d) {
		t.Fatal("timezone")
	}
	if !Active(model.Schedule{}, d) {
		t.Fatal("always active")
	}
}
func TestStateMachine(t *testing.T) {
	z := model.DefaultZone()
	z.Frames = 3
	z.Dwell = 0
	z.Cooldown = 5
	m := Machine{}
	start := time.Unix(100, 0)
	step := func(s float64, p bool) (bool, bool, bool) {
		return m.Step(start.Add(time.Duration(s*float64(time.Second))), p, z, 2*time.Second)
	}
	a, b, c := step(0, true)
	if !a || b || c {
		t.Fatal("candidate")
	}
	step(.2, true)
	_, b, _ = step(.4, true)
	if !b || m.State != "confirmed" {
		t.Fatal("confirmation")
	}
	_, _, c = step(1, false)
	if c {
		t.Fatal("short dropout ended")
	}
	step(1.5, true)
	_, _, c = step(3.6, false)
	if !c || m.State != "cooldown" {
		t.Fatal("must end after grace")
	}
	a, b, _ = step(4, true)
	if a || b {
		t.Fatal("repeat during cooldown")
	}
	step(10, true)
	if m.State != "cooldown" {
		t.Fatal("continuous presence must not re-alarm")
	}
	step(10.1, false)
	a, _, _ = step(10.2, true)
	if !a {
		t.Fatal("new entry after cooldown")
	}
}
func TestConsecutiveAndDwell(t *testing.T) {
	z := model.DefaultZone()
	z.Frames = 3
	z.Dwell = 0
	m := Machine{}
	n := time.Unix(100, 0)
	m.Step(n, true, z, time.Second)
	m.Step(n.Add(200*time.Millisecond), false, z, time.Second)
	m.Step(n.Add(400*time.Millisecond), true, z, time.Second)
	_, b, _ := m.Step(n.Add(600*time.Millisecond), true, z, time.Second)
	if b {
		t.Fatal("missing observation must reset consecutive hits")
	}
	_, b, _ = m.Step(n.Add(800*time.Millisecond), true, z, time.Second)
	if !b {
		t.Fatal("3 consecutive hits")
	}
	z.Frames = 0
	z.Dwell = 1
	m = Machine{}
	m.Step(n, true, z, 2*time.Second)
	m.Step(n.Add(time.Second), false, z, 2*time.Second)
	_, b, _ = m.Step(n.Add(1500*time.Millisecond), true, z, 2*time.Second)
	if b {
		t.Fatal("unobserved gap must not confirm")
	}
	_, b, _ = m.Step(n.Add(2500*time.Millisecond), true, z, 2*time.Second)
	if !b {
		t.Fatal("observed dwell")
	}
}
func TestValidation(t *testing.T) {
	z := model.DefaultZone()
	z.Points = polygon()
	if e := Validate(z); e != nil {
		t.Fatal(e)
	}
	z.Points[0].X = -1
	if Validate(z) == nil {
		t.Fatal("invalid normalized coordinate")
	}
	z.Points = polygon()
	z.Type = "tripwire"
	if Validate(z) == nil {
		t.Fatal("unimplemented tripwire must be rejected")
	}
}
