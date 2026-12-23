package integrations

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// Registry reads the integrations.json `keelgate apply` writes into entries of the caller's
// own type T. It re-reads the file only when its modification time or size changes.
type Registry[T any] struct {
	path      string
	onFailure func(error)

	mu      sync.Mutex
	modTime time.Time
	size    int64
	entries []T
	err     error
	// reportedTime and reportedSize name the change onFailure last heard of.
	reportedTime time.Time
	reportedSize int64
}

// NewRegistry returns the registry at path. An empty path has no entries.
// onFailure, when set, hears once of each change of the file that cannot be read.
func NewRegistry[T any](path string, onFailure func(error)) *Registry[T] {
	return &Registry[T]{path: path, onFailure: onFailure}
}

// Entries returns the last contents that parsed, and the error of the latest
// read while the file is missing or does not parse. A file that failed is read
// again on the next call: a read can fail once and leave no trace on the file.
func (r *Registry[T]) Entries() ([]T, error) {
	if r == nil || r.path == "" {
		return nil, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	info, err := os.Stat(r.path)
	if err != nil {
		return r.entries, fmt.Errorf("read integration registry %q: %w", r.path, err)
	}
	if r.err == nil && !r.modTime.IsZero() && info.ModTime().Equal(r.modTime) && info.Size() == r.size {
		return r.entries, r.err
	}
	r.modTime, r.size = info.ModTime(), info.Size()
	entries, err := r.parse()
	r.err = err
	if r.err != nil {
		r.report(info)
		return r.entries, r.err
	}
	r.entries, r.reportedTime, r.reportedSize = entries, time.Time{}, 0
	return entries, nil
}

// parse reads the entries of the file. An empty file has none.
func (r *Registry[T]) parse() ([]T, error) {
	data, err := os.ReadFile(r.path)
	if err != nil {
		return nil, fmt.Errorf("read integration registry %q: %w", r.path, err)
	}
	var entries []T
	if len(data) > 0 {
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("parse integration registry %q: %w", r.path, err)
		}
	}
	return entries, nil
}

// report tells onFailure of the latest error, once for each change of the file.
func (r *Registry[T]) report(info os.FileInfo) {
	if r.onFailure != nil && (!info.ModTime().Equal(r.reportedTime) || info.Size() != r.reportedSize) {
		r.reportedTime, r.reportedSize = info.ModTime(), info.Size()
		r.onFailure(r.err)
	}
}
