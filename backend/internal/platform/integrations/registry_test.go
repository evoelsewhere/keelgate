package integrations

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type registryEntry struct {
	Name string `json:"name"`
}

// The registry re-reads a changed file, keeps the last good contents with the
// error while the file is broken or missing, and tells onFailure once per change.
func TestRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integrations.json")
	var failures int
	r := NewRegistry[registryEntry](path, func(error) { failures++ })
	write := func(body string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()

	if _, err := r.Entries(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: err = %v, want ErrNotExist", err)
	}
	write(`[{"name":"a"}]`, now)
	if got, err := r.Entries(); err != nil || len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("Entries = %v, %v", got, err)
	}
	write(`[{"name":`, now.Add(time.Second))
	for range 2 {
		if got, err := r.Entries(); err == nil || len(got) != 1 || got[0].Name != "a" {
			t.Errorf("broken file: Entries = %v, %v, want the last good contents and an error", got, err)
		}
	}
	if failures != 1 {
		t.Errorf("onFailure heard %d failures, want one per change", failures)
	}
	write(`[{"name":"b"},{"name":"c"}]`, now.Add(2*time.Second))
	if got, err := r.Entries(); err != nil || len(got) != 2 {
		t.Errorf("changed file: Entries = %v, %v", got, err)
	}
	if got, err := NewRegistry[registryEntry]("", nil).Entries(); got != nil || err != nil {
		t.Errorf("no path: Entries = %v, %v", got, err)
	}
}

// A read that failed once is tried again although the file looks the same.
func TestRegistry_ReadsAgainAfterAFailedRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integrations.json")
	at := time.Now()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	var failures int
	r := NewRegistry[registryEntry](path, func(error) { failures++ })

	write(`[{"name":"a"]]`)
	if _, err := r.Entries(); err == nil {
		t.Fatal("a broken file gave no error")
	}
	write(`[{"name":"a"}]`) // the same size and time
	got, err := r.Entries()
	if err != nil || len(got) != 1 || failures != 1 {
		t.Errorf("Entries = %v, %v after %d failures, want the entry", got, err, failures)
	}
}
