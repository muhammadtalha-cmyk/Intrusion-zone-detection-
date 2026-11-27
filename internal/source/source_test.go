package source

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestURLValidation(t *testing.T) {
	for _, tt := range []struct {
		s             string
		private, want bool
	}{{"rtsp://user:pass@192.168.1.2/live", true, true}, {"rtsps://10.2.3.4:322/live", true, true}, {"rtsp://192.168.1.2", false, false}, {"rtsp://127.0.0.1/live", true, false}, {"rtsp://169.254.169.254/latest", true, false}, {"rtsp://[::1]/live", true, false}, {"rtsp://[::ffff:127.0.0.1]/live", true, false}, {"rtsp://localhost/live", true, false}, {"https://8.8.8.8", true, false}, {"rtsp://224.0.0.1", true, false}, {"rtsp://8.8.8.8:99999", true, false}, {"rtsp://8.8.8.8/live", false, true}} {
		if (Validate(tt.s, false, tt.private) == nil) != tt.want {
			t.Errorf("%s", tt.s)
		}
	}
	p := filepath.Join(t.TempDir(), "test.mp4")
	os.WriteFile(p, []byte("test"), 0600)
	if Validate(p, false, true) == nil || Validate(p, true, true) != nil {
		t.Fatal("file dev flag")
	}
}
func TestJPEGReader(t *testing.T) {
	n := 0
	ReadJPEG(bytes.NewReader([]byte{1, 255, 216, 3, 4, 255, 217, 255, 216, 5, 255, 217}), func(b []byte) {
		n++
		if b[0] != 255 || b[len(b)-1] != 217 {
			t.Fatal("frame split")
		}
	})
	if n != 2 {
		t.Fatal(n)
	}
}
