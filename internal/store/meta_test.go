package store

import (
	"path/filepath"
	"testing"
)

// TestMetaSurvivesReopen: the shelf is durable, replaces on write and the
// migration that creates it is idempotent.
func TestMetaSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hisab.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Meta("reminder_day"); err != nil || ok {
		t.Fatalf("unset key = ok %v, err %v; want absent", ok, err)
	}
	if err := s.SetMeta("reminder_day", "20261127"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeta("reminder_day", "20261204"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path) // runs Migrate again over the existing table
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	v, ok, err := s.Meta("reminder_day")
	if err != nil || !ok || v != "20261204" {
		t.Fatalf("after reopen = %q ok %v err %v, want 20261204", v, ok, err)
	}
}
