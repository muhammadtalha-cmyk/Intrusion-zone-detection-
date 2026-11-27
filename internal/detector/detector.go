package detector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"intrusionguard/internal/model"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

type Detector interface {
	Detect(context.Context, []byte) ([]model.Box, error)
}
type HTTP struct {
	URL    string
	Client *http.Client
}

func NewHTTP(url string) *HTTP {
	return &HTTP{strings.TrimRight(url, "/"), &http.Client{Timeout: 3 * time.Second}}
}
func (h *HTTP) Detect(ctx context.Context, j []byte) ([]model.Box, error) {
	r, e := http.NewRequestWithContext(ctx, "POST", h.URL+"/detect", bytes.NewReader(j))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "image/jpeg")
	resp, e := h.Client.Do(r)
	if e != nil {
		return nil, errors.New("detector unreachable or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("detector returned non-200 response")
	}
	var boxes []model.Box
	e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&boxes)
	if e != nil {
		return nil, e
	}
	for _, b := range boxes {
		if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 || b.X+b.W > 1.001 || b.Y+b.H > 1.001 || b.Score < 0 || b.Score > 1 {
			return nil, errors.New("detector returned invalid normalized box")
		}
	}
	return boxes, nil
}

// Each camera owns a mock. The first 4 seconds are clear, then the box crosses
// the center zone and leaves. This repeats every 24 seconds; no pixel recognition.
type Mock struct{ Start time.Time }

func (m *Mock) Detect(ctx context.Context, j []byte) ([]model.Box, error) {
	if m.Start.IsZero() {
		m.Start = time.Now()
	}
	s := math.Mod(time.Since(m.Start).Seconds(), 24)
	if s < 4 || s > 16 {
		return []model.Box{}, nil
	}
	x := .05 + (s-4)*.065
	return []model.Box{{X: x, Y: .3, W: .10, H: .45, Score: .92}}, nil
}
