package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"intrusionguard/internal/model"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"time"
)

type Store struct {
	DB   *sql.DB
	aead cipher.AEAD
}

const migration = `CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY);
CREATE TABLE IF NOT EXISTS cameras(id INTEGER PRIMARY KEY, name TEXT NOT NULL, rtsp_url TEXT NOT NULL, enabled BOOLEAN NOT NULL, detect_fps REAL NOT NULL, settings TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS zones(id INTEGER PRIMARY KEY,camera_id INTEGER NOT NULL REFERENCES cameras(id) ON DELETE CASCADE,name TEXT NOT NULL,type TEXT NOT NULL,points TEXT NOT NULL,reference_point TEXT NOT NULL,dwell_seconds REAL,confirm_frames INTEGER,cooldown_seconds REAL,schedule TEXT,enabled BOOLEAN,filters TEXT);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY,camera_id INTEGER NOT NULL,zone_id INTEGER NOT NULL,track_id INTEGER,state TEXT NOT NULL,start_ts TEXT NOT NULL,end_ts TEXT,max_confidence REAL,clip_path TEXT,thumbnail_path TEXT,acknowledged BOOLEAN DEFAULT 0,acknowledged_by TEXT DEFAULT '',acknowledged_at TEXT,clip_error TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS event_time ON events(start_ts);
CREATE TABLE IF NOT EXISTS users(username TEXT PRIMARY KEY,password_hash TEXT NOT NULL,role TEXT NOT NULL CHECK(role IN ('admin','viewer')));
INSERT OR IGNORE INTO schema_migrations VALUES(1);`

func Open(dir, user, password string) (*Store, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	keyPath := filepath.Join(dir, "credential.key")
	key, e := os.ReadFile(keyPath)
	if os.IsNotExist(e) {
		key = make([]byte, 32)
		if _, e = rand.Read(key); e != nil {
			return nil, e
		}
		if e = os.WriteFile(keyPath, key, 0600); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	gcm, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", filepath.Join(dir, "intrusionguard.db"))
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	s := &Store{db, gcm}
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", "PRAGMA busy_timeout=5000", migration} {
		if _, e = db.Exec(q); e != nil {
			db.Close()
			return nil, e
		}
	}
	var n int
	if e = db.QueryRow("SELECT COUNT(*) FROM users WHERE role='admin'").Scan(&n); e != nil {
		return nil, e
	}
	if n == 0 {
		if len(password) < 12 {
			db.Close()
			return nil, errors.New("set ADMIN_PASSWORD to at least 12 characters for first run")
		}
		if e = s.User(user, password, "admin"); e != nil {
			return nil, e
		}
	}
	_, e = db.Exec("UPDATE events SET end_ts=?,clip_error='server restarted before clip completion' WHERE end_ts IS NULL", time.Now().UTC().Format(time.RFC3339Nano))
	return s, e
}
func (s *Store) encrypt(v string) (string, error) {
	n := make([]byte, s.aead.NonceSize())
	if _, e := rand.Read(n); e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(n, n, []byte(v), nil)), nil
}
func (s *Store) decrypt(v string) (string, error) {
	b, e := base64.StdEncoding.DecodeString(v)
	if e != nil || len(b) < s.aead.NonceSize() {
		return "", errors.New("invalid encrypted credential")
	}
	n := s.aead.NonceSize()
	p, e := s.aead.Open(nil, b[:n], b[n:], nil)
	return string(p), e
}
func js(v any) string { b, _ := json.Marshal(v); return string(b) }
func (s *Store) User(u, p, r string) error {
	if u == "" || len(u) > 100 || len(p) < 12 || len(p) > 72 || (r != "admin" && r != "viewer") {
		return errors.New("invalid user, role, or password (12–72 bytes)")
	}
	h, e := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if e != nil {
		return e
	}
	_, e = s.DB.Exec("INSERT INTO users VALUES(?,?,?) ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash,role=excluded.role", u, string(h), r)
	return e
}
func (s *Store) Login(u, p string) (string, bool) {
	var h, r string
	e := s.DB.QueryRow("SELECT password_hash,role FROM users WHERE username=?", u).Scan(&h, &r)
	if e != nil {
		return "", false
	}
	return r, bcrypt.CompareHashAndPassword([]byte(h), []byte(p)) == nil
}
func (s *Store) Cameras() ([]model.Camera, error) {
	rows, e := s.DB.Query("SELECT id,name,rtsp_url,enabled,detect_fps,settings,created_at,updated_at FROM cameras ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []model.Camera{}
	for rows.Next() {
		var c model.Camera
		var st, cr, up string
		if e = rows.Scan(&c.ID, &c.Name, &c.URL, &c.Enabled, &c.FPS, &st, &cr, &up); e != nil {
			return nil, e
		}
		if c.URL, e = s.decrypt(c.URL); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(st), &c.Settings); e != nil {
			return nil, e
		}
		c.Created, _ = time.Parse(time.RFC3339Nano, cr)
		c.Updated, _ = time.Parse(time.RFC3339Nano, up)
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) Camera(id int64) (model.Camera, error) {
	cs, e := s.Cameras()
	if e != nil {
		return model.Camera{}, e
	}
	for _, c := range cs {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Camera{}, sql.ErrNoRows
}
func (s *Store) SaveCamera(c *model.Camera) error {
	encrypted, e := s.encrypt(c.URL)
	if e != nil {
		return e
	}
	c.Updated = time.Now().UTC()
	if c.ID == 0 {
		c.Created = c.Updated
		r, e := s.DB.Exec("INSERT INTO cameras(name,rtsp_url,enabled,detect_fps,settings,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", c.Name, encrypted, c.Enabled, c.FPS, js(c.Settings), c.Created.Format(time.RFC3339Nano), c.Updated.Format(time.RFC3339Nano))
		if e != nil {
			return e
		}
		c.ID, e = r.LastInsertId()
		return e
	}
	_, e = s.DB.Exec("UPDATE cameras SET name=?,rtsp_url=?,enabled=?,detect_fps=?,settings=?,updated_at=? WHERE id=?", c.Name, encrypted, c.Enabled, c.FPS, js(c.Settings), c.Updated.Format(time.RFC3339Nano), c.ID)
	return e
}
func (s *Store) DeleteCamera(id int64) error {
	_, e := s.DB.Exec("DELETE FROM cameras WHERE id=?", id)
	return e
}
func (s *Store) Zones(id int64) ([]model.Zone, error) {
	rows, e := s.DB.Query("SELECT id,camera_id,name,type,points,reference_point,dwell_seconds,confirm_frames,cooldown_seconds,schedule,enabled,filters FROM zones WHERE camera_id=?", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []model.Zone{}
	for rows.Next() {
		var z model.Zone
		var pts, sch, filters string
		if e = rows.Scan(&z.ID, &z.CameraID, &z.Name, &z.Type, &pts, &z.Reference, &z.Dwell, &z.Frames, &z.Cooldown, &sch, &z.Enabled, &filters); e != nil {
			return nil, e
		}
		json.Unmarshal([]byte(pts), &z.Points)
		json.Unmarshal([]byte(sch), &z.Schedule)
		var f [4]float64
		json.Unmarshal([]byte(filters), &f)
		z.MinConfidence, z.MinArea, z.MinAspect, z.MaxAspect = f[0], f[1], f[2], f[3]
		out = append(out, z)
	}
	return out, rows.Err()
}
func (s *Store) Zone(id int64) (model.Zone, error) {
	var camera int64
	if e := s.DB.QueryRow("SELECT camera_id FROM zones WHERE id=?", id).Scan(&camera); e != nil {
		return model.Zone{}, e
	}
	zs, e := s.Zones(camera)
	for _, z := range zs {
		if z.ID == id {
			return z, nil
		}
	}
	if e == nil {
		e = sql.ErrNoRows
	}
	return model.Zone{}, e
}
func (s *Store) SaveZone(z *model.Zone) error {
	args := []any{z.CameraID, z.Name, z.Type, js(z.Points), z.Reference, z.Dwell, z.Frames, z.Cooldown, js(z.Schedule), z.Enabled, js([4]float64{z.MinConfidence, z.MinArea, z.MinAspect, z.MaxAspect})}
	if z.ID == 0 {
		r, e := s.DB.Exec("INSERT INTO zones(camera_id,name,type,points,reference_point,dwell_seconds,confirm_frames,cooldown_seconds,schedule,enabled,filters) VALUES(?,?,?,?,?,?,?,?,?,?,?)", args...)
		if e != nil {
			return e
		}
		z.ID, e = r.LastInsertId()
		return e
	}
	args = append(args, z.ID)
	_, e := s.DB.Exec("UPDATE zones SET camera_id=?,name=?,type=?,points=?,reference_point=?,dwell_seconds=?,confirm_frames=?,cooldown_seconds=?,schedule=?,enabled=?,filters=? WHERE id=?", args...)
	return e
}
func (s *Store) DeleteZone(id int64) error {
	_, e := s.DB.Exec("DELETE FROM zones WHERE id=?", id)
	return e
}
func (s *Store) SaveEvent(ev *model.Event) error {
	if ev.ID == 0 {
		r, e := s.DB.Exec("INSERT INTO events(camera_id,zone_id,track_id,state,start_ts,max_confidence,clip_path,thumbnail_path) VALUES(?,?,?,?,?,?,?,?)", ev.CameraID, ev.ZoneID, ev.TrackID, ev.State, ev.Start.UTC().Format(time.RFC3339Nano), ev.MaxConfidence, ev.Clip, ev.Thumbnail)
		if e != nil {
			return e
		}
		ev.ID, e = r.LastInsertId()
		return e
	}
	var end any
	if ev.End != nil {
		end = ev.End.UTC().Format(time.RFC3339Nano)
	}
	_, e := s.DB.Exec("UPDATE events SET state=?,end_ts=?,max_confidence=?,clip_path=?,thumbnail_path=?,clip_error=? WHERE id=?", ev.State, end, ev.MaxConfidence, ev.Clip, ev.Thumbnail, ev.ClipError, ev.ID)
	return e
}
func (s *Store) Events() ([]model.Event, error) {
	rows, e := s.DB.Query("SELECT id,camera_id,zone_id,track_id,state,start_ts,end_ts,max_confidence,COALESCE(clip_path,''),COALESCE(thumbnail_path,''),acknowledged,acknowledged_by,acknowledged_at,clip_error FROM events ORDER BY id DESC LIMIT 10000")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []model.Event{}
	for rows.Next() {
		var v model.Event
		var start string
		var end, at sql.NullString
		if e = rows.Scan(&v.ID, &v.CameraID, &v.ZoneID, &v.TrackID, &v.State, &start, &end, &v.MaxConfidence, &v.Clip, &v.Thumbnail, &v.Acknowledged, &v.AckBy, &at, &v.ClipError); e != nil {
			return nil, e
		}
		v.Start, _ = time.Parse(time.RFC3339Nano, start)
		if end.Valid {
			t, _ := time.Parse(time.RFC3339Nano, end.String)
			v.End = &t
		}
		if at.Valid {
			t, _ := time.Parse(time.RFC3339Nano, at.String)
			v.AckAt = &t
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) Ack(id int64, user string) error {
	r, e := s.DB.Exec("UPDATE events SET acknowledged=1,acknowledged_by=?,acknowledged_at=? WHERE id=?", user, time.Now().UTC().Format(time.RFC3339Nano), id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
func (s *Store) DeleteEvent(id int64) (string, string, error) {
	var clip, thumb string
	if e := s.DB.QueryRow("SELECT COALESCE(clip_path,''), COALESCE(thumbnail_path,'') FROM events WHERE id=?", id).Scan(&clip, &thumb); e != nil {
		return "", "", e
	}
	r, e := s.DB.Exec("DELETE FROM events WHERE id=?", id)
	if e != nil {
		return "", "", e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return "", "", sql.ErrNoRows
	}
	return clip, thumb, nil
}

// Alarm state is independent of the history list's display limit.
func (s *Store) Active(cameraID int64) bool {
	var n int
	if e := s.DB.QueryRow("SELECT COUNT(*) FROM events WHERE camera_id=? AND state='confirmed' AND acknowledged=0", cameraID).Scan(&n); e != nil {
		return false
	}
	return n > 0
}
func (s *Store) Media(id int64, thumbnail bool) (string, error) {
	column := "clip_path"
	if thumbnail {
		column = "thumbnail_path"
	}
	var path string
	e := s.DB.QueryRow("SELECT COALESCE("+column+",'') FROM events WHERE id=?", id).Scan(&path)
	return path, e
}
