package camera

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"intrusionguard/internal/config"
	"intrusionguard/internal/detector"
	"intrusionguard/internal/model"
	"intrusionguard/internal/recorder"
	"intrusionguard/internal/source"
	"intrusionguard/internal/store"
	"intrusionguard/internal/zones"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Manager struct {
	C       config.Config
	S       *store.Store
	Publish func(string, any)
	mu      sync.Mutex
	workers map[int64]*worker
	ctx     context.Context
}
type worker struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	status model.Status
	jpeg   []byte
}
type episode struct {
	machine zones.Machine
	event   model.Event
	zone    model.Zone
}

func New(ctx context.Context, c config.Config, s *store.Store, pub func(string, any)) *Manager {
	return &Manager{C: c, S: s, Publish: pub, workers: map[int64]*worker{}, ctx: ctx}
}
func (m *Manager) Stop(id int64) {
	m.mu.Lock()
	w := m.workers[id]
	delete(m.workers, id)
	m.mu.Unlock()
	if w != nil {
		w.cancel()
		<-w.done
	}
}
func (m *Manager) Close() {
	m.mu.Lock()
	ids := []int64{}
	for id := range m.workers {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Stop(id)
	}
}
func (m *Manager) Apply(c model.Camera) {
	m.Stop(c.ID)
	if !c.Enabled {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	w := &worker{cancel: cancel, done: make(chan struct{}), status: model.Status{CameraID: c.ID}}
	m.mu.Lock()
	m.workers[c.ID] = w
	m.mu.Unlock()
	go func() { defer close(w.done); m.run(ctx, w, c) }()
}
func (m *Manager) Snapshot(id int64) []byte {
	m.mu.Lock()
	w := m.workers[id]
	m.mu.Unlock()
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.jpeg...)
}
func (m *Manager) Statuses() []model.Status {
	cs, _ := m.S.Cameras()

	out := []model.Status{}
	for _, c := range cs {
		s := model.Status{CameraID: c.ID}
		m.mu.Lock()
		w := m.workers[c.ID]
		m.mu.Unlock()
		if w != nil {
			w.mu.Lock()
			s = w.status
			w.mu.Unlock()
			s.Online = time.Since(s.LastFrame) < 10*time.Second
		}
		s.Active = m.S.Active(c.ID)
		out = append(out, s)
	}
	return out
}
func (m *Manager) run(ctx context.Context, w *worker, c model.Camera) {
	defer func() { w.mu.Lock(); w.status.Online = false; w.status.Recording = false; w.mu.Unlock() }()
	if e := source.Validate(c.URL, m.C.AllowFiles, m.C.AllowPrivate); e != nil {
		w.mu.Lock()
		w.status.Error = "source rejected by policy"
		w.mu.Unlock()
		return
	}
	var d detector.Detector = detector.NewHTTP(m.C.DetectorURL)
	if m.C.Detector == "mock" {
		d = &detector.Mock{}
	}
	rec := recorder.New(m.C, c)
	rec.Health = func(ok bool, msg string) {
		w.mu.Lock()
		changed := w.status.Recording != ok || w.status.RecorderError != msg
		w.status.Recording = ok
		w.status.RecorderError = msg
		w.mu.Unlock()
		if changed {
			m.Publish("status", map[string]any{"camera_id": c.ID})
		}
	}
	rec.Complete = func(ids []int64, path, msg string) {
		for _, id := range ids {
			_, e := m.S.DB.Exec("UPDATE events SET clip_path=?,clip_error=? WHERE id=?", path, msg, id)
			if e != nil {
				m.Publish("error", "cannot save clip metadata")
			}
		}
		m.Publish("event", map[string]any{"ids": ids})
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); rec.Run(ctx) }()
	frames := make(chan []byte, 1)
	go func() {
		defer wg.Done()
		back := time.Second
		for ctx.Err() == nil {
			started := time.Now()
			_ = source.Capture(ctx, m.C.FFmpeg, c, func(j []byte) {
				w.mu.Lock()
				w.jpeg = j
				w.status.LastFrame = time.Now()
				w.status.Online = true
				w.mu.Unlock()
				select {
				case frames <- j:
				default:
					select {
					case <-frames:
					default:
					}
					select {
					case frames <- j:
					default:
					}
				}
			})
			if ctx.Err() != nil {
				return
			}
			w.mu.Lock()
			w.status.Online = false
			w.status.Error = "capture stopped; reconnecting"
			w.mu.Unlock()
			m.Publish("status", map[string]any{"camera_id": c.ID})
			if time.Since(started) > 30*time.Second {
				back = time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(back):
			}
			back = min(back*2, 30*time.Second)
		}
	}()
	defer wg.Wait()
	tracker := Tracker{IOU: c.Settings.TrackIOU, Distance: c.Settings.TrackDistance, Lifetime: time.Duration(max(c.Settings.Dropout, c.Settings.TrackRetention) * float64(time.Second))}
	episodes := map[string]*episode{}
	ticker := time.NewTicker(time.Duration(float64(time.Second) / c.FPS))
	defer ticker.Stop()
	lastDetect := time.Time{}
	defer func() {
		now := time.Now()
		for _, ep := range episodes {
			if ep.event.ID > 0 && ep.event.End == nil {
				ep.event.End = &now
				ep.event.ClipError = "camera stopped before clip completion"
				if e := m.S.SaveEvent(&ep.event); e != nil {
					m.Publish("error", "cannot close event")
				}
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			var frame []byte
			select {
			case frame = <-frames:
			default:
			}
			var bs []model.Box
			var detErr error
			if frame != nil {
				bs, detErr = d.Detect(ctx, frame)
			}
			w.mu.Lock()
			if frame != nil && detErr == nil {
				w.status.LastDetection = now
				w.status.Error = ""
				if !lastDetect.IsZero() {
					w.status.FPS = 1 / now.Sub(lastDetect).Seconds()
				}
				lastDetect = now
				w.status.Boxes = bs
			} else if detErr != nil {
				w.status.Error = "detector unavailable; recording continues"
			}
			w.mu.Unlock()
			all, e := m.S.Zones(c.ID)
			if e != nil {
				m.Publish("error", "cannot load zones")
				continue
			}
			aspect := 16. / 9.
			if frame != nil {
				if cfg, e := jpeg.DecodeConfig(bytes.NewReader(frame)); e == nil {
					aspect = float64(cfg.Width) / float64(cfg.Height)
				}
			}
			tracks := tracker.Update(now, bs)
			seen := map[string]bool{}
			current := map[int64]model.Zone{}
			for _, z := range all {
				current[z.ID] = z
				if z.Type != "intrusion" {
					continue
				}
				for _, tr := range tracks {
					if !zones.Eligible(z, tr.Box, all, now, aspect) {
						continue
					}
					key := fmt.Sprintf("%d:%d", z.ID, tr.ID)
					seen[key] = true
					ep := episodes[key]
					if ep == nil {
						ep = &episode{zone: z, event: model.Event{CameraID: c.ID, ZoneID: z.ID, TrackID: tr.ID, State: "candidate", Start: now}}
						episodes[key] = ep
					}
					ep.zone = z
					ep.event.MaxConfidence = max(ep.event.MaxConfidence, tr.Box.Score)
				}
			}
			for key, ep := range episodes {
				z, exists := current[ep.zone.ID]
				if exists {
					ep.zone = z
				}
				present := seen[key] && exists
				created, confirmed, ended := ep.machine.Step(now, present, ep.zone, time.Duration(c.Settings.Dropout*float64(time.Second)))
				if created {
					ep.event = model.Event{CameraID: c.ID, ZoneID: ep.zone.ID, TrackID: ep.event.TrackID, State: "candidate", Start: now, MaxConfidence: ep.event.MaxConfidence}
					if e = m.S.SaveEvent(&ep.event); e != nil {
						delete(episodes, key)
						m.Publish("error", "event persistence failed (disk/DB)")
						continue
					}
					thumb := filepath.Join("thumbs", fmt.Sprintf("%d.jpg", ep.event.ID))
					if e = os.MkdirAll(filepath.Join(m.C.DataDir, "thumbs"), 0700); e == nil && len(frame) > 0 {
						if e = os.WriteFile(filepath.Join(m.C.DataDir, thumb), frame, 0600); e == nil {
							ep.event.Thumbnail = thumb
						}
					}
					rec.Notify(ctx, ep.event.ID, ep.event.Start, nil)
				}
				if confirmed {
					ep.event.State = "confirmed"
				}
				if ended {
					end := ep.machine.Last
					ep.event.End = &end
					rec.Notify(ctx, ep.event.ID, ep.event.Start, &end)
				}
				if created || confirmed || ended || (present && ep.event.End == nil) {
					if e = m.S.SaveEvent(&ep.event); e != nil {
						m.Publish("error", "event persistence failed")
					}
				}
				if created || confirmed || ended {
					m.Publish("event", ep.event)
				}
				if ep.machine.State == "idle" || (!present && ep.machine.State == "cooldown" && now.After(ep.machine.Until)) {
					delete(episodes, key)
				}
			}
		}
	}
}
