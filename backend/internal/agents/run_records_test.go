package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type fakeRecordStore struct {
	batches []recordBatch
	err     error
	calls   int
}

func (f *fakeRecordStore) DeleteRunRecords(context.Context, *int) (recordBatch, error) {
	f.calls++
	if len(f.batches) == 0 {
		return recordBatch{}, f.err
	}
	b := f.batches[0]
	f.batches = f.batches[1:]
	return b, nil
}

// A sweep goes on while there is more, and ends at the first batch that fails.
func TestRunRecordSweeper(t *testing.T) {
	more := recordBatch{Days: 30, Runs: 2, Rows: 10, More: true}
	broken := errors.New("no answer")
	for name, tc := range map[string]struct {
		store *fakeRecordStore
		calls int
		err   error
	}{
		"off":            {&fakeRecordStore{}, 1, nil},
		"three batches":  {&fakeRecordStore{batches: []recordBatch{more, more, {Days: 30, Runs: 1}}}, 3, nil},
		"a failed batch": {&fakeRecordStore{batches: []recordBatch{more}, err: broken}, 2, broken},
	} {
		s := &RunRecordSweeper{store: tc.store, logger: logging.NewLoggerWithOutput(io.Discard)}
		if err := s.sweep(context.Background()); !errors.Is(err, tc.err) || tc.store.calls != tc.calls {
			t.Errorf("%s: %v after %d batches, want %v after %d", name, err, tc.store.calls, tc.err, tc.calls)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := &fakeRecordStore{batches: []recordBatch{more, more}}
	s := &RunRecordSweeper{store: store, logger: logging.NewLoggerWithOutput(io.Discard), pause: time.Hour}
	if err := s.sweep(ctx); !errors.Is(err, context.Canceled) || store.calls != 1 {
		t.Errorf("a stop: %v after %d batches, want canceled after 1", err, store.calls)
	}
}

// Both readers of a run's events say that its record was deleted, and neither does for another run.
func TestRunEvents_SayThatTheRecordWasDeleted(t *testing.T) {
	c, repo, _, _ := newTestController(t)
	at := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	seedAutonomousRun(t, repo, "run-old", "alice", RunStateCompleted)
	repo.runs["run-old"].RecordDeletedAt, repo.runs["run-old"].RecordKeptDays = &at, 30
	seedAutonomousRun(t, repo, "run-new", "alice", RunStateCompleted)

	var page struct {
		RecordDeletedAt *time.Time `json:"record_deleted_at"`
		RecordKeptDays  int        `json:"record_kept_days"`
	}
	w := eventsRequest(t, c, "run-old", "alice", "application/json")
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK || page.RecordDeletedAt == nil || !page.RecordDeletedAt.Equal(at) || page.RecordKeptDays != 30 {
		t.Errorf("page = %s, %v; want when and after how many days", w.Body.String(), err)
	}
	const event = "event: record_deleted\ndata: {\"at\":\"2026-12-30T08:00:00Z\",\"payload\":{\"kept_days\":30}}"
	if body := eventsRequest(t, c, "run-old", "alice", "").Body.String(); !strings.Contains(body, event) {
		t.Errorf("stream = %q, want %q", body, event)
	}
	for _, accept := range []string{"application/json", ""} {
		if body := eventsRequest(t, c, "run-new", "alice", accept).Body.String(); strings.Contains(body, "record_") {
			t.Errorf("a run with its record says %q", body)
		}
	}
}

// deletedWhileRead deletes the run's record after its events were read.
type deletedWhileRead struct{ *mockRepository }

func (r deletedWhileRead) ListRunEvents(ctx context.Context, runID string, after int64) ([]RunEvent, error) {
	events, err := r.mockRepository.ListRunEvents(ctx, runID, after)
	r.runs[runID].RecordDeletedAt = new(time.Now())
	return events, err
}

func TestRecordedEvents_DeletedWhileRead(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	seedAutonomousRun(t, repo, "run-1", "alice", RunStateCompleted)
	before := *repo.runs["run-1"]
	f.run.repo = deletedWhileRead{repo}
	_, run, err := f.run.recordedEvents(context.Background(), &before, 0)
	if err != nil || run.RecordDeletedAt == nil {
		t.Errorf("run = %+v, %v; want it to say that its record was deleted", run, err)
	}
}
