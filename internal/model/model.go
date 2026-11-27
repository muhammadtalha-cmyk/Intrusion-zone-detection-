package model

import "time"

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Box struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Score float64 `json:"score"`
}
type Settings struct {
	PreRoll        float64 `json:"pre_roll"`
	PostRoll       float64 `json:"post_roll"`
	Dropout        float64 `json:"dropout_seconds"`
	Width          int     `json:"width"`
	Transport      string  `json:"transport"`
	TrackIOU       float64 `json:"track_iou"`
	TrackDistance  float64 `json:"track_distance"`
	TrackRetention float64 `json:"track_retention_seconds"`
}

func DefaultSettings() Settings { return Settings{5, 5, 2, 640, "tcp", .2, .12, 60} }

type Camera struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	URL      string    `json:"rtsp_url"`
	Enabled  bool      `json:"enabled"`
	FPS      float64   `json:"detect_fps"`
	Settings Settings  `json:"settings"`
	Created  time.Time `json:"created_at"`
	Updated  time.Time `json:"updated_at"`
}
type Schedule struct {
	Timezone string      `json:"timezone"`
	Days     []int       `json:"days"`
	Ranges   []TimeRange `json:"ranges"`
}
type TimeRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}
type Zone struct {
	ID            int64    `json:"id"`
	CameraID      int64    `json:"camera_id"`
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	Points        []Point  `json:"points"`
	Reference     string   `json:"reference_point"`
	Dwell         float64  `json:"dwell_seconds"`
	Frames        int      `json:"confirm_frames"`
	Cooldown      float64  `json:"cooldown_seconds"`
	Schedule      Schedule `json:"schedule"`
	Enabled       bool     `json:"enabled"`
	MinConfidence float64  `json:"min_confidence"`
	MinArea       float64  `json:"min_box_area"`
	MinAspect     float64  `json:"min_aspect"`
	MaxAspect     float64  `json:"max_aspect"`
}

func DefaultZone() Zone {
	return Zone{Type: "intrusion", Reference: "foot", Dwell: 2, Frames: 10, Cooldown: 15, Enabled: true, MinConfidence: .3, MinArea: .0005, MinAspect: .1, MaxAspect: 1.5}
}

type Event struct {
	ID            int64      `json:"id"`
	CameraID      int64      `json:"camera_id"`
	ZoneID        int64      `json:"zone_id"`
	TrackID       int        `json:"track_id"`
	State         string     `json:"state"`
	Start         time.Time  `json:"start_ts"`
	End           *time.Time `json:"end_ts"`
	MaxConfidence float64    `json:"max_confidence"`
	Clip          string     `json:"clip_path"`
	Thumbnail     string     `json:"thumbnail_path"`
	Acknowledged  bool       `json:"acknowledged"`
	AckBy         string     `json:"acknowledged_by"`
	AckAt         *time.Time `json:"acknowledged_at"`
	ClipError     string     `json:"clip_error"`
}
type Status struct {
	CameraID      int64     `json:"camera_id"`
	Online        bool      `json:"online"`
	Recording     bool      `json:"recording"`
	FPS           float64   `json:"fps"`
	LastFrame     time.Time `json:"last_frame"`
	LastDetection time.Time `json:"last_detection"`
	Error         string    `json:"error"`
	RecorderError string    `json:"recorder_error"`
	Active        bool      `json:"active_intrusion"`
	Boxes         []Box     `json:"boxes"`
}
