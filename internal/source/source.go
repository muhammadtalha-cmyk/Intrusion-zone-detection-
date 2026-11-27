package source

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"intrusionguard/internal/model"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Private LANs are allowed for physical cameras. Loopback, link-local, multicast,
// unspecified and DNS names are rejected. Literal IPs avoid DNS rebinding.
func Validate(src string, files, private bool) error {
	u, e := url.Parse(src)
	if e != nil {
		return errors.New("invalid source")
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		if files && filepath.IsAbs(src) {
			f, e := os.Stat(src)
			if e == nil && f.Mode().IsRegular() {
				return nil
			}
		}
		return errors.New("use rtsp/rtsps with a literal IP; files require ALLOW_FILE_SOURCES and an absolute regular-file path")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return errors.New("camera host must be a literal IP address")
	}
	if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return errors.New("unsafe camera address")
	}
	if !private && ip.IsPrivate() {
		return errors.New("private networks disabled")
	}
	if u.Port() != "" {
		p, e := strconv.Atoi(u.Port())
		if e != nil || p < 1 || p > 65535 {
			return errors.New("invalid port")
		}
	}
	if u.Fragment != "" {
		return errors.New("fragments not permitted")
	}
	return nil
}
func Args(c model.Camera) []string {
	a := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if strings.HasPrefix(c.URL, "rtsp://") || strings.HasPrefix(c.URL, "rtsps://") {
		a = append(a, "-rtsp_transport", c.Settings.Transport, "-timeout", "5000000", "-protocol_whitelist", "tcp,udp,rtp,rtsp,tls,crypto")
	} else {
		a = append(a, "-re", "-stream_loop", "-1", "-protocol_whitelist", "file,crypto")
	}
	return append(a, "-i", c.URL)
}
func Capture(ctx context.Context, ff string, c model.Camera, emit func([]byte)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := append(Args(c), "-an", "-vf", fmt.Sprintf("fps=%g,scale=%d:-2", c.FPS, c.Settings.Width), "-threads", "1", "-q:v", "4", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
	cmd := exec.CommandContext(ctx, ff, a...)
	out, e := cmd.StdoutPipe()
	if e != nil {
		return errors.New("capture pipe failed")
	}
	if e = cmd.Start(); e != nil {
		return errors.New("cannot start ffmpeg")
	}
	e = ReadJPEG(out, emit)
	cancel()
	_ = cmd.Wait()
	return e
}
func ReadJPEG(r io.Reader, emit func([]byte)) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var b []byte
	prev := byte(0)
	inside := false
	for {
		x, e := br.ReadByte()
		if e != nil {
			return e
		}
		if !inside {
			if prev == 255 && x == 216 {
				b = []byte{255, 216}
				inside = true
			}
		} else {
			b = append(b, x)
			if len(b) > 16<<20 {
				return errors.New("JPEG frame too large")
			}
			if prev == 255 && x == 217 {
				emit(b)
				b = nil
				inside = false
			}
		}
		prev = x
	}
}
func Snapshot(ctx context.Context, ff string, c model.Camera) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	a := append(Args(c), "-an", "-frames:v", "1", "-vf", "scale=640:-2", "-threads", "1", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
	b, e := exec.CommandContext(ctx, ff, a...).Output()
	if e != nil {
		return nil, errors.New("stream test failed (check source, transport, reachability)")
	}
	return b, nil
}
