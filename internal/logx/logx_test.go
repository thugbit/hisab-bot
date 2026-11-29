package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotationAndPrune(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.log")

	w, err := NewWriter(path)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	defer w.Close()

	// Small limit so a couple of writes force a rotation.
	w.maxBytes = 64
	w.maxFiles = 2
	w.maxAge = time.Hour

	if _, err := w.Write([]byte(strings.Repeat("x", 100) + "\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("second file\n")); err != nil {
		t.Fatal(err)
	}

	entries, _ := os.ReadDir(dir)
	var rotated []string
	for _, e := range entries {
		if strings.Contains(e.Name(), "-") {
			rotated = append(rotated, e.Name())
		}
	}
	if len(rotated) == 0 {
		t.Fatalf("expected a rotated file, got %v", entries)
	}

	// Create stale rotated files: they must be dropped by age and by count.
	old := filepath.Join(dir, "bot-19990101-000000.log")
	if err := os.WriteFile(old, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	// Exceed the count limit with fresh files.
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, "bot-20260101-00000"+string(rune('0'+i))+".log")
		if err := os.WriteFile(p, []byte("fresh"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	w.Prune()

	entries, _ = os.ReadDir(dir)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	if names[filepath.Base(old)] {
		t.Fatal("stale log survived pruning")
	}
	count := 0
	for n := range names {
		if strings.HasPrefix(n, "bot-") && strings.HasSuffix(n, ".log") {
			count++
		}
	}
	if count > w.maxFiles {
		t.Fatalf("rotated files = %d, want <= %d", count, w.maxFiles)
	}
	if !names["bot.log"] {
		t.Fatal("active log disappeared")
	}
}

func TestRotateWaitsADay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hisab.log")
	w, err := NewWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("boot line\n")); err != nil {
		t.Fatal(err)
	}
	w.Rotate() // fresh file: a restart must not rotate it away
	if b, _ := os.ReadFile(path); string(b) != "boot line\n" {
		t.Fatalf("rotated too early, live file = %q", b)
	}
	w.mu.Lock()
	w.since = time.Now().Add(-24 * time.Hour)
	w.mu.Unlock()
	w.Rotate()
	if b, _ := os.ReadFile(path); len(b) != 0 {
		t.Fatalf("day-old file was not rotated, live file = %q", b)
	}
}
