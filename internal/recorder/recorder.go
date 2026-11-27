package recorder

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"intrusionguard/internal/config"
	"intrusionguard/internal/model"
	"intrusionguard/internal/source"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Segment struct {
	Path       string
	Start, End time.Time
}
type notice struct {
	ID    int64
	Start time.Time
	End   *time.Time
}
type group struct {
	IDs        map[int64]bool
	Active     map[int64]bool
	Start, End time.Time
	Files      map[string]Segment
	Dir        string
}
type Recorder struct {
	C        config.Config
	Cam      model.Camera
	mu       sync.Mutex
	lists    map[string]time.Time
	ch       chan notice
	Complete func([]int64, string, string)
	Health   func(bool, string)
	g        *group
	closed   []Segment
}

func New(c config.Config, cam model.Camera) *Recorder {
	return &Recorder{C: c, Cam: cam, lists: map[string]time.Time{}, ch: make(chan notice, 256)}
}
func (r *Recorder) Notify(ctx context.Context, id int64, start time.Time, end *time.Time) {
	select {
	case r.ch <- notice{id, start, end}:
	case <-ctx.Done():
	}
}
func (r *Recorder) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); r.capture(ctx) }()
	defer wg.Wait()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if r.g != nil {
				r.finish(context.Background(), "camera stopped before post-roll completed")
			}
			return
		case n := <-r.ch:
			r.notice(n)
		case <-ticker.C:
			r.scan()
			r.collect()
			if r.g != nil && len(r.g.Active) == 0 && time.Since(r.g.End) > time.Duration((r.Cam.Settings.PostRoll+float64(r.C.SegmentSeconds)*2)*float64(time.Second)) {
				r.finish(ctx, "")
			}
			r.clean()
		}
	}
}
func (r *Recorder) capture(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		dir := filepath.Join(r.C.DataDir, "segments", strconv.FormatInt(r.Cam.ID, 10), strconv.FormatInt(time.Now().UnixNano(), 10))
		if e := os.MkdirAll(dir, 0700); e != nil {
			r.Health(false, "cannot create segment directory (disk/permissions)")
			if !sleep(ctx, backoff) {
				return
			}
			continue
		}
		list := filepath.Join(dir, "segments.csv")
		start := time.Now()
		r.mu.Lock()
		r.lists[list] = start
		r.mu.Unlock()
		a := append(source.Args(r.Cam), "-map", "0:v:0", "-an", "-c", "copy", "-f", "segment", "-segment_time", strconv.Itoa(r.C.SegmentSeconds), "-reset_timestamps", "1", "-segment_list", list, "-segment_list_type", "csv", "-segment_list_size", "1024", filepath.Join(dir, "%09d.mkv"))
		cmd := exec.CommandContext(ctx, r.C.FFmpeg, a...)
		e := cmd.Start()
		if e == nil {
			e = cmd.Wait()
		}
		if ctx.Err() != nil {
			return
		}
		r.Health(false, "recording stopped; reconnecting (stream/disk/codec)")
		if time.Since(start) > 30*time.Second {
			backoff = time.Second
		}
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
func (r *Recorder) notice(n notice) {
	if r.g == nil {
		d := filepath.Join(r.C.DataDir, "spool", fmt.Sprintf("%d-%d", r.Cam.ID, n.ID))
		if e := os.MkdirAll(d, 0700); e != nil {
			r.Complete([]int64{n.ID}, "", "cannot create event spool")
			return
		}
		r.g = &group{IDs: map[int64]bool{}, Active: map[int64]bool{}, Start: n.Start.Add(-time.Duration(r.Cam.Settings.PreRoll * float64(time.Second))), Files: map[string]Segment{}, Dir: d}
	}
	g := r.g
	g.IDs[n.ID] = true
	if n.End == nil {
		g.Active[n.ID] = true
	} else {
		delete(g.Active, n.ID)
		if n.End.After(g.End) {
			g.End = *n.End
		}
	}
	r.scan()
	r.collect()
}
func (r *Recorder) scan() {
	r.mu.Lock()
	lists := make(map[string]time.Time, len(r.lists))
	for k, v := range r.lists {
		lists[k] = v
	}
	r.mu.Unlock()
	all := []Segment{}
	for path, base := range lists {
		f, e := os.Open(path)
		if e != nil {
			continue
		}
		rd := csv.NewReader(f)
		rd.FieldsPerRecord = -1
		for {
			row, e := rd.Read()
			if e != nil {
				break
			}
			if len(row) != 3 {
				continue
			}
			a, e := strconv.ParseFloat(row[1], 64)
			b, e2 := strconv.ParseFloat(row[2], 64)
			if e != nil || e2 != nil {
				continue
			}
			p := filepath.Join(filepath.Dir(path), filepath.Base(row[0]))
			if _, e = os.Stat(p); e != nil {
				continue
			}
			all = append(all, Segment{p, base.Add(time.Duration(a * float64(time.Second))), base.Add(time.Duration(b * float64(time.Second)))})
		}
		f.Close()
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	r.closed = all
	if len(all) > 0 {
		recent := all[len(all)-1]
		ok := time.Since(recent.End) < time.Duration(max(15, r.C.SegmentSeconds*5))*time.Second
		if ok {
			r.Health(true, "")
		} else {
			r.Health(false, "no recently closed segments; check keyframe interval/stream")
		}
	}
}
func (r *Recorder) collect() {
	if r.g == nil {
		return
	}
	g := r.g
	for _, s := range r.closed {
		if s.End.Before(g.Start) {
			continue
		}
		if len(g.Active) == 0 && s.Start.After(g.End.Add(time.Duration(r.Cam.Settings.PostRoll*float64(time.Second)))) {
			continue
		}
		if _, ok := g.Files[s.Path]; ok {
			continue
		}
		target := filepath.Join(g.Dir, fmt.Sprintf("%d.mkv", s.Start.UnixNano()))
		if e := os.Link(s.Path, target); e != nil {
			if e = copyFile(s.Path, target); e != nil {
				r.Health(false, "cannot preserve event segments (disk full/permissions)")
				continue
			}
		}
		g.Files[s.Path] = Segment{target, s.Start, s.End}
	}
}
func copyFile(a, b string) error {
	in, e := os.Open(a)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(b, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, in)
	closeErr := out.Close()
	if e != nil {
		return e
	}
	return closeErr
}
func (r *Recorder) finish(ctx context.Context, warning string) {
	g := r.g
	r.g = nil
	ids := []int64{}
	for id := range g.IDs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	segments := []Segment{}
	for _, s := range g.Files {
		segments = append(segments, s)
	}
	sort.Slice(segments, func(i, j int) bool { return segments[i].Start.Before(segments[j].Start) })
	if len(segments) == 0 {
		r.Complete(ids, "", "no recorded segments available")
		os.RemoveAll(g.Dir)
		return
	}
	var lines strings.Builder
	for _, s := range segments {
		fmt.Fprintf(&lines, "file '%s'\n", filepath.Base(s.Path))
	}
	list := filepath.Join(g.Dir, "concat.txt")
	if e := os.WriteFile(list, []byte(lines.String()), 0600); e != nil {
		r.Complete(ids, "", "cannot write concat list")
		return
	}
	dir := filepath.Join(r.C.DataDir, "clips")
	if e := os.MkdirAll(dir, 0700); e != nil {
		r.Complete(ids, "", "cannot create clips directory")
		return
	}
	name := fmt.Sprintf("%d-%d.mp4", r.Cam.ID, ids[0])
	dest, _ := filepath.Abs(filepath.Join(dir, name))
	tmp := dest + ".partial.mp4"
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.C.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-f", "concat", "-safe", "1", "-i", list, "-c", "copy", "-movflags", "+faststart", tmp)
	e := cmd.Run()
	if e == nil {
		e = os.Rename(tmp, dest)
	}
	if e != nil {
		os.Remove(tmp)
		r.Complete(ids, "", "clip mux failed (codec/disk); pinned segments retained in spool")
		return
	}
	if segments[0].Start.After(g.Start.Add(time.Second)) {
		warning = "pre-roll incomplete (camera startup or retention)"
	}
	r.Complete(ids, filepath.Join("clips", name), warning)
	os.RemoveAll(g.Dir)
}
func (r *Recorder) clean() {
	cut := time.Now().Add(-time.Duration(r.C.SegmentAge) * time.Second)
	for _, s := range r.closed {
		if s.End.Before(cut) {
			os.Remove(s.Path)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for p, base := range r.lists {
		if time.Since(base) < time.Duration(r.C.SegmentAge+60)*time.Second {
			continue
		}
		entries, _ := os.ReadDir(filepath.Dir(p))
		if len(entries) <= 1 {
			os.Remove(p)
			os.Remove(filepath.Dir(p))
			delete(r.lists, p)
		}
	}
}

// Retention never removes live segments or pinned spool files. If live media
// alone exceeds the budget, report pressure instead of silently discarding evidence.
func Retain(c config.Config) error {
	type entry struct {
		p string
		t time.Time
		n int64
	}
	var total int64
	var evict []entry
	for _, sub := range []string{"clips", "thumbs", "segments", "spool"} {
		e := filepath.WalkDir(filepath.Join(c.DataDir, sub), func(p string, d os.DirEntry, e error) error {
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if d.IsDir() {
				return nil
			}
			st, e := d.Info()
			if e != nil {
				return e
			}
			total += st.Size()
			if (sub == "clips" && !strings.Contains(p, ".partial.")) || sub == "thumbs" {
				evict = append(evict, entry{p, st.ModTime(), st.Size()})
			}
			return nil
		})
		if e != nil {
			return e
		}
	}
	sort.Slice(evict, func(i, j int) bool { return evict[i].t.Before(evict[j].t) })
	for _, e := range evict {
		if time.Since(e.t) > time.Duration(c.ClipAge)*time.Hour || total > c.MaxBytes {
			if err := os.Remove(e.p); err != nil {
				return err
			}
			total -= e.n
		}
	}
	if total > c.MaxBytes {
		return errors.New("media budget exceeded by active segments/spool; free disk or increase budget")
	}
	return nil
}
