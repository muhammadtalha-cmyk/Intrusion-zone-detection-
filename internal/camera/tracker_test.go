package camera

import (
	"intrusionguard/internal/model"
	"testing"
	"time"
)

func TestTrackerIdentityAndExpiry(t *testing.T) {
	tr := Tracker{IOU: .2, Distance: .1, Lifetime: time.Second}
	now := time.Now()
	a := model.Box{X: .2, Y: .2, W: .1, H: .3, Score: .9}
	first := tr.Update(now, []model.Box{a})
	a.X += .02
	second := tr.Update(now.Add(200*time.Millisecond), []model.Box{a})
	if first[0].ID != second[0].ID {
		t.Fatal("lost identity")
	}
	tr.Update(now.Add(400*time.Millisecond), nil)
	third := tr.Update(now.Add(500*time.Millisecond), []model.Box{a})
	if third[0].ID != first[0].ID {
		t.Fatal("dropout identity")
	}
	last := tr.Update(now.Add(2*time.Second), []model.Box{a})
	if last[0].ID == first[0].ID {
		t.Fatal("expired track reused")
	}
}
