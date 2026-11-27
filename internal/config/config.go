package config

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Listen         string `json:"listen"`
	DataDir        string `json:"data_dir"`
	Detector       string `json:"detector_type"`
	DetectorURL    string `json:"detector_url"`
	FFmpeg         string `json:"ffmpeg"`
	AllowFiles     bool   `json:"allow_file_sources"`
	AllowPrivate   bool   `json:"allow_private_networks"`
	AdminUser      string `json:"admin_user"`
	AdminPassword  string `json:"admin_password"`
	SecureCookie   bool   `json:"secure_cookie"`
	SegmentSeconds int    `json:"segment_seconds"`
	SegmentAge     int    `json:"segment_max_age_seconds"`
	ClipAge        int    `json:"clip_max_age_hours"`
	MaxBytes       int64  `json:"max_media_bytes"`
	Demo           bool   `json:"demo"`
}

func Load(path string) (Config, error) {
	c := Config{Listen: "127.0.0.1:8080", DataDir: "data", Detector: "mediapipe", DetectorURL: "http://127.0.0.1:8765", FFmpeg: "ffmpeg", AllowPrivate: true, AdminUser: "admin", SegmentSeconds: 2, SegmentAge: 120, ClipAge: 168, MaxBytes: 10 << 30}
	if path != "" {
		b, e := os.ReadFile(path)
		if e != nil {
			return c, e
		}
		if e = json.Unmarshal(b, &c); e != nil {
			return c, e
		}
	}
	for k, p := range map[string]*string{"LISTEN": &c.Listen, "DATA_DIR": &c.DataDir, "DETECTOR_TYPE": &c.Detector, "DETECTOR_URL": &c.DetectorURL, "FFMPEG": &c.FFmpeg, "ADMIN_USER": &c.AdminUser, "ADMIN_PASSWORD": &c.AdminPassword} {
		if v, ok := os.LookupEnv(k); ok {
			*p = v
		}
	}
	for k, p := range map[string]*bool{"ALLOW_FILE_SOURCES": &c.AllowFiles, "ALLOW_PRIVATE_NETWORKS": &c.AllowPrivate, "SECURE_COOKIE": &c.SecureCookie, "DEMO": &c.Demo} {
		if v, ok := os.LookupEnv(k); ok {
			b, e := strconv.ParseBool(v)
			if e != nil {
				return c, e
			}
			*p = b
		}
	}
	if c.Demo {
		c.Detector = "mock"
		c.AllowFiles = true
		if c.AdminPassword == "" {
			c.AdminPassword = "Demo-Change-Me-123!"
		}
	}
	if c.Detector != "mock" && c.Detector != "mediapipe" {
		return c, errors.New("detector_type must be mock or mediapipe")
	}
	if c.SegmentSeconds < 1 || c.SegmentAge < c.SegmentSeconds*3 || c.ClipAge < 1 || c.MaxBytes < 1<<20 {
		return c, errors.New("invalid retention limits")
	}
	return c, nil
}
