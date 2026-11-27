package camera

import (
	"intrusionguard/internal/model"
	"math"
	"sort"
	"time"
)

// Adapted from Motiongate V1 tracker.go: greedy global IoU/proximity matching,
// normalized coordinates, time-based expiry, no face fields or motion gating.
type Track struct {
	ID   int
	Box  model.Box
	Last time.Time
}
type Tracker struct {
	Tracks        []Track
	Next          int
	IOU, Distance float64
	Lifetime      time.Duration
}

func iou(a, b model.Box) float64 {
	w := math.Max(0, math.Min(a.X+a.W, b.X+b.W)-math.Max(a.X, b.X))
	h := math.Max(0, math.Min(a.Y+a.H, b.Y+b.H)-math.Max(a.Y, b.Y))
	v := w * h
	d := a.W*a.H + b.W*b.H - v
	if d <= 0 {
		return 0
	}
	return v / d
}
func (t *Tracker) Update(now time.Time, bs []model.Box) []Track {
	alive := t.Tracks[:0]
	for _, tr := range t.Tracks {
		if now.Sub(tr.Last) <= t.Lifetime {
			alive = append(alive, tr)
		}
	}
	t.Tracks = alive
	type pair struct {
		i, j int
		s    float64
	}
	ps := []pair{}
	for i, tr := range t.Tracks {
		for j, b := range bs {
			s := iou(tr.Box, b)
			if s < t.IOU {
				d := math.Hypot(tr.Box.X+tr.Box.W/2-b.X-b.W/2, tr.Box.Y+tr.Box.H/2-b.Y-b.H/2)
				if d < t.Distance {
					s = .1 * (1 - d/t.Distance)
				} else {
					continue
				}
			}
			ps = append(ps, pair{i, j, s})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].s > ps[j].s })
	ut, ub := map[int]bool{}, map[int]bool{}
	out := []Track{}
	for _, p := range ps {
		if ut[p.i] || ub[p.j] {
			continue
		}
		ut[p.i] = true
		ub[p.j] = true
		t.Tracks[p.i].Box = bs[p.j]
		t.Tracks[p.i].Last = now
		out = append(out, t.Tracks[p.i])
	}
	for j, b := range bs {
		if !ub[j] {
			t.Next++
			tr := Track{t.Next, b, now}
			t.Tracks = append(t.Tracks, tr)
			out = append(out, tr)
		}
	}
	return out
}
