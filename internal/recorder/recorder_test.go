package recorder

import (
	"intrusionguard/internal/config"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRetentionAgeBudgetAndPinnedEvidence(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "clips"), 0700)
	os.MkdirAll(filepath.Join(d, "spool"), 0700)
	old := filepath.Join(d, "clips", "old.mp4")
	recent := filepath.Join(d, "clips", "recent.mp4")
	os.WriteFile(old, make([]byte, 20), 0600)
	os.WriteFile(recent, make([]byte, 20), 0600)
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(old, past, past)
	c := config.Config{DataDir: d, ClipAge: 24, MaxBytes: 100}
	if e := Retain(c); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(old); !os.IsNotExist(e) {
		t.Fatal("age retention")
	}
	if _, e := os.Stat(recent); e != nil {
		t.Fatal("recent deleted")
	}
	pin := filepath.Join(d, "spool", "evidence.mkv")
	os.WriteFile(pin, make([]byte, 100), 0600)
	c.MaxBytes = 50
	if Retain(c) == nil {
		t.Fatal("must report pinned media pressure")
	}
	if _, e := os.Stat(pin); e != nil {
		t.Fatal("pinned evidence deleted")
	}
	if _, e := os.Stat(recent); !os.IsNotExist(e) {
		t.Fatal("budget did not evict closed clips")
	}
}
