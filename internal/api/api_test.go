package api

import (
	"bytes"
	"context"
	"encoding/json"
	"intrusionguard/internal/camera"
	"intrusionguard/internal/config"
	"intrusionguard/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthRolesAndValidation(t *testing.T) {
	dir := t.TempDir()
	s, e := store.Open(dir, "admin", "test-password-123")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	s.User("viewer", "viewer-password-123", "viewer")
	c := config.Config{DataDir: dir, AllowPrivate: true, SegmentAge: 120, SegmentSeconds: 2}
	h := NewHub()
	m := camera.New(context.Background(), c, s, h.Publish)
	srv := New(context.Background(), c, s, m, h)
	call := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("X-IntrusionGuard", "1")
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		return w
	}
	if call("GET", "/api/cameras", "", "").Code != 401 {
		t.Fatal("unauthorized")
	}
	w := call("POST", "/api/login", `{"username":"viewer","password":"viewer-password-123"}`, "")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	cookie := w.Result().Cookies()[0].String()
	if call("POST", "/api/cameras", `{}`, cookie).Code != 403 {
		t.Fatal("viewer write permitted")
	}
	if call("GET", "/api/cameras", "", cookie).Code != 200 {
		t.Fatal("viewer read blocked")
	}
	w = call("POST", "/api/login", `{"username":"admin","password":"test-password-123"}`, "")
	cookie = w.Result().Cookies()[0].String()
	w = call("POST", "/api/cameras", `{"name":"test","rtsp_url":"rtsp://user:secret@192.168.1.9/live","enabled":false}`, cookie)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if bytes.Contains(w.Body.Bytes(), []byte("secret")) {
		t.Fatal("credential exposed")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "intrusionguard.db-wal"))
	if bytes.Contains(raw, []byte("user:secret")) {
		t.Fatal("plaintext credential in database")
	}
	w = call("GET", "/api/cameras/1", "", cookie)
	var cam map[string]any
	json.Unmarshal(w.Body.Bytes(), &cam)
	if cam["rtsp_url"] != "" {
		t.Fatal("URL not masked")
	}
	if call("PUT", "/api/cameras/1", `{"name":"changed","rtsp_url":""}`, cookie).Code != 200 {
		t.Fatal("masked update")
	}
	real, _ := s.Camera(1)
	if real.URL != "rtsp://user:secret@192.168.1.9/live" {
		t.Fatal("URL lost")
	}
	if call("POST", "/api/cameras", `{"name":"bad","rtsp_url":"rtsp://127.0.0.1/live"}`, cookie).Code != 400 {
		t.Fatal("unsafe source allowed")
	}
	if call("GET", "/api/events?since=wrong", "", cookie).Code != 400 {
		t.Fatal("bad filter")
	}
	r := httptest.NewRequest("POST", "/api/logout", nil)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-IntrusionGuard", "1")
	r.Header.Set("Origin", "http://evil.example")
	w = httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross-origin mutation")
	}
	_ = http.MethodGet
}
func TestSafeMediaPath(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "good.mp4"), []byte("test"), 0600)
	if _, e := safePath(root, "good.mp4"); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"../outside.mp4", "/etc/passwd", ""} {
		if _, e := safePath(root, p); e == nil {
			t.Fatal("unsafe path", p)
		}
	}
}
