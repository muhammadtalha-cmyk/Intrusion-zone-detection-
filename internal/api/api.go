package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"intrusionguard/internal/camera"
	"intrusionguard/internal/config"
	"intrusionguard/internal/model"
	"intrusionguard/internal/source"
	"intrusionguard/internal/store"
	"intrusionguard/internal/zones"
	"intrusionguard/web"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Hub struct {
	mu   sync.Mutex
	Subs map[chan []byte]bool
}

func NewHub() *Hub { return &Hub{Subs: map[chan []byte]bool{}} }

// Adapted from V1's SSE hub: bounded subscribers; slow clients resync via REST.
func (h *Hub) Publish(kind string, v any) {
	b, _ := json.Marshal(map[string]any{"type": kind, "data": v})
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.Subs {
		select {
		case ch <- b:
		default:
		}
	}
}

type session struct {
	User, Role string
	Expires    time.Time
}
type Server struct {
	C        config.Config
	S        *store.Store
	M        *camera.Manager
	H        *Hub
	mu       sync.Mutex
	sessions map[string]session
	attempts []time.Time
	mutate   sync.Mutex
	ctx      context.Context
}

func New(ctx context.Context, c config.Config, s *store.Store, m *camera.Manager, h *Hub) *Server {
	return &Server{C: c, S: s, M: m, H: h, sessions: map[string]session{}, ctx: ctx}
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		fail(w, 400, "invalid JSON request")
		return false
	}
	if e := d.Decode(&struct{}{}); e != io.EOF {
		fail(w, 400, "extra JSON data")
		return false
	}
	return true
}
func mask(c model.Camera) model.Camera  { c.URL = ""; return c }
func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serve) }
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob:; media-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'")
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		web.Handler().ServeHTTP(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		if o := r.Header.Get("Origin"); o != "" {
			u, e := url.Parse(o)
			if e != nil || u.Host != r.Host {
				fail(w, 403, "cross-origin request rejected")
				return
			}
		}
		if r.Header.Get("X-IntrusionGuard") != "1" {
			fail(w, 403, "missing X-IntrusionGuard: 1 header")
			return
		}
	}
	if r.URL.Path == "/api/login" && r.Method == "POST" {
		s.login(w, r)
		return
	}
	s.mu.Lock()
	cookie, e := r.Cookie("ig_session")
	var se session
	if e == nil {
		se = s.sessions[cookie.Value]
	}
	s.mu.Unlock()
	if se.User == "" || time.Now().After(se.Expires) {
		fail(w, 401, "login required")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && se.Role != "admin" && r.URL.Path != "/api/logout" {
		fail(w, 403, "admin required")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		s.mutate.Lock()
		defer s.mutate.Unlock()
	}
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(p) == 2 {
		switch p[1] {
		case "me":
			if r.Method == "GET" {
				reply(w, 200, map[string]string{"username": se.User, "role": se.Role})
				return
			}
		case "logout":
			if r.Method == "POST" {
				s.mu.Lock()
				delete(s.sessions, cookie.Value)
				s.mu.Unlock()
				http.SetCookie(w, &http.Cookie{Name: "ig_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
				reply(w, 200, map[string]bool{"ok": true})
				return
			}
		case "status":
			if r.Method == "GET" {
				reply(w, 200, s.M.Statuses())
				return
			}
		case "cameras":
			s.cameras(w, r, 0)
			return
		case "events":
			if r.Method == "GET" {
				s.events(w, r)
				return
			}
		case "users":
			if r.Method == "POST" {
				var u struct {
					Username string `json:"username"`
					Password string `json:"password"`
					Role     string `json:"role"`
				}
				if !decode(w, r, &u) {
					return
				}
				if u.Username == se.User && u.Role != "admin" {
					fail(w, 400, "cannot demote your active admin account")
					return
				}
				if e := s.S.User(u.Username, u.Password, u.Role); e != nil {
					fail(w, 400, e.Error())
					return
				}
				s.mu.Lock()
				for k, v := range s.sessions {
					if v.User == u.Username {
						delete(s.sessions, k)
					}
				}
				s.mu.Unlock()
				reply(w, 201, map[string]bool{"ok": true})
				return
			}
		}
	}
	if r.URL.Path == "/api/stream/events" && r.Method == "GET" {
		s.stream(w, r, se)
		return
	}
	if len(p) >= 3 {
		id, e := strconv.ParseInt(p[2], 10, 64)
		if e != nil || id < 1 {
			fail(w, 400, "invalid ID")
			return
		}
		switch p[1] {
		case "cameras":
			if len(p) == 3 {
				s.cameras(w, r, id)
				return
			}
			if len(p) == 4 {
				switch p[3] {
				case "zones":
					s.zoneList(w, r, id)
					return
				case "snapshot":
					if r.Method == "GET" {
						b := s.M.Snapshot(id)
						if b == nil {
							fail(w, 503, "no frame available")
							return
						}
						w.Header().Set("Content-Type", "image/jpeg")
						w.Write(b)
						return
					}
				case "test":
					if r.Method == "POST" {
						c, e := s.S.Camera(id)
						if e != nil {
							fail(w, 404, "camera not found")
							return
						}
						if e = source.Validate(c.URL, s.C.AllowFiles, s.C.AllowPrivate); e != nil {
							fail(w, 400, e.Error())
							return
						}
						b, e := source.Snapshot(r.Context(), s.C.FFmpeg, c)
						if e != nil {
							fail(w, 502, e.Error())
							return
						}
						w.Header().Set("Content-Type", "image/jpeg")
						w.Write(b)
						return
					}
				}
			}
		case "zones":
			if len(p) == 3 {
				s.zone(w, r, id)
				return
			}
		case "events":
			if len(p) == 3 && r.Method == "DELETE" {
				clip, thumb, e := s.S.DeleteEvent(id)
				if e != nil {
					fail(w, 404, "event not found")
					return
				}
				for _, rel := range []string{clip, thumb} {
					if path, err := safePath(s.C.DataDir, rel); err == nil {
						_ = os.Remove(path)
					}
				}
				s.H.Publish("event", map[string]any{"id": id, "deleted": true})
				w.WriteHeader(204)
				return
			}
			if len(p) == 4 {
				if p[3] == "ack" && r.Method == "POST" {
					if e := s.S.Ack(id, se.User); e != nil {
						fail(w, 404, "event not found")
						return
					}
					s.H.Publish("event", map[string]any{"id": id})
					reply(w, 200, map[string]bool{"ok": true})
					return
				}
				if (p[3] == "clip" || p[3] == "thumbnail") && (r.Method == "GET" || r.Method == "HEAD") {
					s.media(w, r, id, p[3])
					return
				}
			}
		}
	}
	fail(w, 404, "route not found")
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &v) {
		return
	}
	now := time.Now()
	s.mu.Lock()
	keep := s.attempts[:0]
	for _, t := range s.attempts {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	s.attempts = keep
	if len(keep) >= 20 {
		s.mu.Unlock()
		fail(w, 429, "too many login attempts; retry in one minute")
		return
	}
	s.attempts = append(s.attempts, now)
	s.mu.Unlock()
	role, ok := s.S.Login(v.Username, v.Password)
	if !ok {
		fail(w, 401, "invalid credentials")
		return
	}
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		fail(w, 500, "session creation failed")
		return
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	for k, v := range s.sessions {
		if now.After(v.Expires) {
			delete(s.sessions, k)
		}
	}
	s.sessions[token] = session{v.Username, role, now.Add(8 * time.Hour)}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "ig_session", Value: token, Path: "/", HttpOnly: true, Secure: s.C.SecureCookie, SameSite: http.SameSiteStrictMode, MaxAge: 28800})
	reply(w, 200, map[string]string{"role": role, "username": v.Username})
}
func validateCamera(c model.Camera, cfg config.Config) error {
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 120 {
		return errors.New("name required (max 120 characters)")
	}
	if c.FPS < .1 || c.FPS > 30 || c.Settings.Width < 160 || c.Settings.Width > 1920 || c.Settings.Width%2 != 0 || c.Settings.Dropout < .2 || c.Settings.Dropout > 30 || c.Settings.PreRoll < 0 || c.Settings.PreRoll > float64(cfg.SegmentAge-cfg.SegmentSeconds*2) || c.Settings.PostRoll < 0 || c.Settings.PostRoll > 300 || c.Settings.TrackIOU < 0 || c.Settings.TrackIOU > 1 || c.Settings.TrackDistance <= 0 || c.Settings.TrackDistance > 1 || c.Settings.TrackRetention < 0 || c.Settings.TrackRetention > 3600 {
		return errors.New("invalid camera settings; pre-roll must fit segment retention")
	}
	if c.Settings.Transport != "tcp" && c.Settings.Transport != "udp" {
		return errors.New("transport must be tcp or udp")
	}
	return source.Validate(c.URL, cfg.AllowFiles, cfg.AllowPrivate)
}
func (s *Server) cameras(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method == "GET" {
		if id == 0 {
			cs, e := s.S.Cameras()
			if e != nil {
				fail(w, 500, "database read failed")
				return
			}
			for i := range cs {
				cs[i] = mask(cs[i])
			}
			reply(w, 200, cs)
		} else {
			c, e := s.S.Camera(id)
			if e != nil {
				fail(w, 404, "camera not found")
				return
			}
			reply(w, 200, mask(c))
		}
		return
	}
	if r.Method == "DELETE" && id > 0 {
		if _, e := s.S.Camera(id); e != nil {
			fail(w, 404, "camera not found")
			return
		}
		s.M.Stop(id)
		if e := s.S.DeleteCamera(id); e != nil {
			fail(w, 500, "delete failed")
			return
		}
		s.H.Publish("status", nil)
		w.WriteHeader(204)
		return
	}
	if (r.Method == "POST" && id == 0) || (r.Method == "PUT" && id > 0) {
		c := model.Camera{FPS: 5, Enabled: true, Settings: model.DefaultSettings()}
		oldURL := ""
		if id > 0 {
			old, e := s.S.Camera(id)
			if e != nil {
				fail(w, 404, "camera not found")
				return
			}
			c = old
			oldURL = old.URL
		}
		if !decode(w, r, &c) {
			return
		}
		c.ID = id
		if c.URL == "" {
			c.URL = oldURL
		}
		if e := validateCamera(c, s.C); e != nil {
			fail(w, 400, e.Error())
			return
		}
		if e := s.S.SaveCamera(&c); e != nil {
			fail(w, 500, "camera save failed")
			return
		}
		s.M.Apply(c)
		s.H.Publish("status", nil)
		status := 200
		if id == 0 {
			status = 201
		}
		reply(w, status, mask(c))
		return
	}
	fail(w, 405, "method not allowed")
}
func (s *Server) zoneList(w http.ResponseWriter, r *http.Request, id int64) {
	if _, e := s.S.Camera(id); e != nil {
		fail(w, 404, "camera not found")
		return
	}
	if r.Method == "GET" {
		zs, e := s.S.Zones(id)
		if e != nil {
			fail(w, 500, "zone read failed")
			return
		}
		reply(w, 200, zs)
		return
	}
	if r.Method == "POST" {
		z := model.DefaultZone()
		if !decode(w, r, &z) {
			return
		}
		z.ID = 0
		z.CameraID = id
		s.saveZone(w, &z, 201)
		return
	}
	fail(w, 405, "method not allowed")
}
func (s *Server) saveZone(w http.ResponseWriter, z *model.Zone, status int) {
	if z.Name == "" || len(z.Name) > 120 {
		fail(w, 400, "zone name required")
		return
	}
	if e := zones.Validate(*z); e != nil {
		fail(w, 400, e.Error())
		return
	}
	if e := s.S.SaveZone(z); e != nil {
		fail(w, 500, "zone save failed")
		return
	}
	s.H.Publish("zones", map[string]any{"camera_id": z.CameraID})
	reply(w, status, z)
}
func (s *Server) zone(w http.ResponseWriter, r *http.Request, id int64) {
	z, e := s.S.Zone(id)
	if e != nil {
		fail(w, 404, "zone not found")
		return
	}
	if r.Method == "DELETE" {
		if e = s.S.DeleteZone(id); e != nil {
			fail(w, 500, "zone delete failed")
			return
		}
		s.H.Publish("zones", nil)
		w.WriteHeader(204)
		return
	}
	if r.Method == "PUT" {
		cam := z.CameraID
		if !decode(w, r, &z) {
			return
		}
		z.ID = id
		z.CameraID = cam
		s.saveZone(w, &z, 200)
		return
	}
	fail(w, 405, "method not allowed")
}
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var since, until time.Time
	var e error
	for k, p := range map[string]*time.Time{"since": &since, "until": &until} {
		if q.Get(k) != "" {
			*p, e = time.Parse(time.RFC3339, q.Get(k))
			if e != nil {
				fail(w, 400, "time filters must be RFC3339")
				return
			}
		}
	}
	state := q.Get("state")
	if state != "" && state != "candidate" && state != "confirmed" {
		fail(w, 400, "invalid state")
		return
	}
	acked := q.Get("acked")
	if acked != "" && acked != "true" && acked != "false" {
		fail(w, 400, "acked must be true or false")
		return
	}
	cs := q.Get("camera")
	var cameraID int64
	if cs != "" {
		cameraID, e = strconv.ParseInt(cs, 10, 64)
		if e != nil || cameraID < 1 {
			fail(w, 400, "invalid camera filter")
			return
		}
	}
	es, e := s.S.Events()
	if e != nil {
		fail(w, 500, "event read failed")
		return
	}
	out := []model.Event{}
	for _, v := range es {
		if cameraID > 0 && v.CameraID != cameraID || state != "" && v.State != state || !since.IsZero() && v.Start.Before(since) || !until.IsZero() && v.Start.After(until) || acked != "" && v.Acknowledged != (acked == "true") {
			continue
		}
		out = append(out, v)
	}
	reply(w, 200, out)
}
func safePath(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("invalid path")
	}
	base, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	base, e = filepath.EvalSymlinks(base)
	if e != nil {
		return "", e
	}
	p, e := filepath.EvalSymlinks(filepath.Join(base, rel))
	if e != nil {
		return "", e
	}
	r, e := filepath.Rel(base, p)
	if e != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", errors.New("unsafe path")
	}
	return p, nil
}
func (s *Server) media(w http.ResponseWriter, r *http.Request, id int64, kind string) {
	rel, e := s.S.Media(id, kind == "thumbnail")
	if e != nil {
		fail(w, 404, "event not found")
		return
	}
	path, e := safePath(s.C.DataDir, rel)
	if e != nil {
		fail(w, 404, "media pending, unavailable, or expired by retention")
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(path)))
	}
	http.ServeFile(w, r, path)
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request, se session) {
	f, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ch := make(chan []byte, 16)
	s.H.mu.Lock()
	s.H.Subs[ch] = true
	s.H.mu.Unlock()
	defer func() { s.H.mu.Lock(); delete(s.H.Subs, ch); s.H.mu.Unlock() }()
	fmt.Fprint(w, "data: {\"type\":\"resync\"}\n\n")
	f.Flush()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(20 * time.Second))
		select {
		case <-s.ctx.Done():
			return
		case <-r.Context().Done():
			return
		case b := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
			f.Flush()
		case <-tick.C:
			if time.Now().After(se.Expires) {
				return
			}
			s.mu.Lock()
			cookie, _ := r.Cookie("ig_session")
			_, valid := s.sessions[cookie.Value]
			s.mu.Unlock()
			if !valid {
				return
			}
			fmt.Fprint(w, ": heartbeat\n\n")
			f.Flush()
		}
	}
}

var _ = os.ErrNotExist
