package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/lioilsources/Kitchen/internal/model"
)

// tools/report reads the log while the server has it open and must never create or change a file.
func TestOpenReadOnlyNextToLiveStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	live, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if err := live.Append(&model.Event{TS: time.Now(), Type: model.EvQuiet, Payload: map[string]any{"on": true}}); err != nil {
		t.Fatal(err)
	}

	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	n := 0
	if err := ro.Events(time.Time{}, func(*model.Event) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("read-only store sees %d events, want 1", n)
	}
	if err := ro.Append(&model.Event{TS: time.Now(), Type: model.EvQuiet}); err == nil {
		t.Error("read-only store accepted a write")
	}

	// The live store keeps working, and the reader sees what it writes next.
	if err := live.Append(&model.Event{TS: time.Now(), Type: model.EvQuiet}); err != nil {
		t.Fatal(err)
	}
	n = 0
	ro.Events(time.Time{}, func(*model.Event) error { n++; return nil })
	if n != 2 {
		t.Errorf("read-only store sees %d events after another write, want 2", n)
	}

	missing := filepath.Join(t.TempDir(), "none.db")
	if _, err := OpenReadOnly(missing); err == nil {
		t.Error("OpenReadOnly created or accepted a missing file")
	}
	if matches, _ := filepath.Glob(missing + "*"); len(matches) != 0 {
		t.Errorf("OpenReadOnly left files behind: %v", matches)
	}
}
