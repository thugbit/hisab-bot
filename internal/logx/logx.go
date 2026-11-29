// Package logx provides a size- and age-bounded file logger. Log output never
// goes to stdout/journald, so the host's disk usage stays under our control.
package logx

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxBytes = 5 << 20 // rotate the active file past 5 MB
	defaultMaxFiles = 10      // keep at most 10 rotated files
	defaultMaxAge   = 60 * 24 * time.Hour
)

// Writer is an append-only log file that rotates on size and is pruned by age
// and count.
type Writer struct {
	mu       sync.Mutex
	path     string
	f        *os.File
	maxBytes int64
	maxFiles int
	maxAge   time.Duration
	since    time.Time // when the active file was opened
}

// NewWriter opens (creating if needed) the log file at path.
func NewWriter(path string) (*Writer, error) {
	w := &Writer{
		path:     path,
		maxBytes: defaultMaxBytes,
		maxFiles: defaultMaxFiles,
		maxAge:   defaultMaxAge,
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := w.open(); err != nil {
		return nil, err
	}
	w.Prune()
	return w, nil
}

// NewLogger wraps a Writer in a text slog logger.
func NewLogger(path string, level slog.Leveler) (*slog.Logger, *Writer, error) {
	w, err := NewWriter(path)
	if err != nil {
		return nil, nil, err
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})), w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	w.f = f
	w.since = time.Now()
	return nil
}

// Write implements io.Writer for the active log file.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	if st, statErr := w.f.Stat(); statErr == nil && st.Size() >= w.maxBytes {
		_ = w.rotateLocked()
	}
	return n, err
}

// Rotate starts a new file once the active one has been open for about a
// day (called by the daily sweep so quiet logs still age out). A restart
// does not rotate, so boot lines stay in the live file `hisab logs` reads.
func (w *Writer) Rotate() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Since(w.since) < 23*time.Hour {
		return
	}
	if st, err := os.Stat(w.path); err == nil && st.Size() > 0 {
		_ = w.rotateLocked()
	}
}

func (w *Writer) rotateLocked() error {
	if w.f != nil {
		_ = w.f.Close()
		w.f = nil
	}
	if st, err := os.Stat(w.path); err == nil && st.Size() > 0 {
		bak := strings.TrimSuffix(w.path, filepath.Ext(w.path)) +
			"-" + time.Now().Format("20060102-150405") + ".log"
		if err := os.Rename(w.path, bak); err != nil {
			return err
		}
	}
	return w.open()
}

// Prune deletes rotated logs that are too old or beyond the count limit.
func (w *Writer) Prune() {
	w.mu.Lock()
	defer w.mu.Unlock()

	base := strings.TrimSuffix(w.path, filepath.Ext(w.path))
	dir := filepath.Dir(w.path)
	prefix := filepath.Base(base) + "-"

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var rotated []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		rotated = append(rotated, filepath.Join(dir, e.Name()))
	}
	// Names carry timestamps, so lexical order == chronological order.
	sortStrings(rotated)

	cutoff := time.Now().Add(-w.maxAge)
	keepFrom := 0
	if len(rotated) > w.maxFiles {
		keepFrom = len(rotated) - w.maxFiles
	}
	for i, p := range rotated {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if i < keepFrom || st.ModTime().Before(cutoff) {
			_ = os.Remove(p)
		}
	}
}

// Close closes the active file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
