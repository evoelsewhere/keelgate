package platformsettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Path is where config-sync writes the values saved in the console, in the registry volume.
const Path = "/etc/keelgate/registry/platform.json"

// statEvery limits how often a Follower looks at its file.
const statEvery = 5 * time.Second

// Values are settings that are set. A zero field is not set, so a reader keeps its own value.
type Values struct {
	ProductName        string `json:"product_name,omitempty"`
	EventRetentionDays int    `json:"event_retention_days,omitempty"`
	// RunRecordDays is set by an operator's file only. Its 0 is a value: it keeps the records whatever the console says.
	// The console's value is not in the file config-sync writes, since a copy that is behind would delete.
	RunRecordDays    *int   `json:"run_record_days,omitempty"`
	EnvironmentSizes *Sizes `json:"environment_sizes,omitempty"`
	// DisabledSoftware and AcceptedTerms name catalog entries.
	DisabledSoftware []string `json:"disabled_software,omitempty"`
	AcceptedTerms    []string `json:"accepted_terms,omitempty"`
}

func (v Values) check() error {
	var errs []error
	if v.ProductName != "" {
		errs = append(errs, CheckProductName(v.ProductName))
	}
	if v.EventRetentionDays != 0 {
		errs = append(errs, CheckRetentionDays(v.EventRetentionDays))
	}
	if v.EnvironmentSizes != nil {
		errs = append(errs, v.EnvironmentSizes.Check())
	}
	return errors.Join(errs...)
}

// Follower reads the file at its path again when it changes. A file that is missing or broken leaves the values of the
// last good read, which are none before the first one. A nil Follower has no values.
type Follower struct {
	path   string
	logger logging.Logger
	now    func() time.Time

	mu      sync.Mutex
	checked time.Time
	modTime time.Time
	size    int64
	values  Values
	// problem is the state last logged, "" for a good file.
	problem string
}

// NewFollower returns a Follower of the file at path. A nil logger logs nothing.
func NewFollower(path string, logger logging.Logger) *Follower {
	return &Follower{path: path, logger: logger, now: time.Now}
}

// Values returns what the file holds. Callers must not change what it points to.
func (f *Follower) Values() Values {
	if f == nil {
		return Values{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if now := f.now(); f.checked.IsZero() || now.Sub(f.checked) >= statEvery {
		f.checked = now
		f.read()
	}
	return f.values
}

func (f *Follower) read() {
	info, err := os.Stat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		f.modTime = time.Time{}
		f.report("missing", nil)
		return
	}
	if err != nil {
		f.report("unreadable", err)
		return
	}
	if !f.modTime.IsZero() && info.ModTime().Equal(f.modTime) && info.Size() == f.size {
		return
	}
	values, err := readValues(f.path)
	if err != nil {
		// Read again at the next look: the error may pass without the file changing.
		f.modTime = time.Time{}
		f.report("broken", err)
		return
	}
	f.modTime, f.size, f.values = info.ModTime(), info.Size(), values
	f.report("", nil)
}

func readValues(path string) (Values, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Values{}, err
	}
	var values Values
	if err := json.Unmarshal(data, &values); err != nil {
		return Values{}, fmt.Errorf("parse: %w", err)
	}
	return values, values.check()
}

// report logs a change of the file's state once.
func (f *Follower) report(problem string, err error) {
	if problem == f.problem {
		return
	}
	f.problem = problem
	if f.logger == nil {
		return
	}
	ctx := context.Background()
	fields := []logging.Field{{Key: "path", Value: f.path}}
	if err != nil {
		fields = append(fields, logging.Field{Key: "error", Value: err.Error()})
	}
	switch problem {
	case "":
		f.logger.Info(ctx, "platform settings file read", fields...)
	case "missing":
		f.logger.Info(ctx, "no platform settings file; keeping the values in use", fields...)
	default:
		f.logger.Warn(ctx, "platform settings file "+problem+"; keeping the values in use", fields...)
	}
}
