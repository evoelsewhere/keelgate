package agents

import (
	"encoding/json"
	"slices"
	"sync"
	"time"
)

// PushedEvent is the payload received at POST /internal/runs/{id}/events
// from a session-manager instance.
type PushedEvent struct {
	Type       string          `json:"type"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	SequenceNo int64           `json:"sequence_no,omitempty"` // non-zero for durable events; assigned by PublishEvent on the run_events write
	At         time.Time       `json:"-"`                     // when keelgate-agents recorded or received it; the SSE envelope's "at"
}

// durableEventTypes are written to run_events so a reconnecting client can
// replay the run in order. Every other pushed type is streamed and then dropped
// (docs/adr/2026-05-11-agent-event-streaming-protocol.md).
//
// The session-manager keeps its own copy to choose a delivery timeout. Only this
// one decides persistence, so drift costs a bad timeout, not a lost row.
var durableEventTypes = map[string]bool{
	"message_complete":  true,
	"text_block":        true,
	"tool_use":          true,
	"tool_result":       true,
	"run_error":         true,
	"api_retry":         true,
	"sandbox_status":    true,
	"turn_stopped":      true,
	"guardrail_warning": true,
	eventAgentWaking:    true,
}

// replayOnlyEventTypes are persisted for replay but withheld from live
// subscribers, who already have the same content from the delta events.
var replayOnlyEventTypes = map[string]bool{"text_block": true}

func durableEventType(t string) bool { return durableEventTypes[t] }

func replayOnlyEventType(t string) bool { return replayOnlyEventTypes[t] }

// PubSub is the in-memory fan-out hub for live run events.
// Session-managers push events here; SSE clients subscribe per run.
// Ephemeral events (text_delta, thinking_delta) are dropped when no subscriber
// is present — they are never persisted (docs/adr/2026-05-11-agent-event-streaming-protocol.md).
type PubSub struct {
	mu   sync.RWMutex
	subs map[string][]chan PushedEvent

	// locks holds the publish lock of each run that a caller holds or waits for.
	locksMu sync.Mutex
	locks   map[string]*runLock
}

type runLock struct {
	sync.Mutex
	users int
}

// LockRun takes the run's publish lock and returns the call that releases it. A caller holds it across storing a
// recorded event and sending it, so that the streams get the events in the order of their sequence numbers.
func (ps *PubSub) LockRun(runID string) (unlock func()) {
	ps.locksMu.Lock()
	lock := ps.locks[runID]
	if lock == nil {
		lock = &runLock{}
		ps.locks[runID] = lock
	}
	lock.users++
	ps.locksMu.Unlock()

	lock.Lock()
	return func() {
		lock.Unlock()
		ps.locksMu.Lock()
		defer ps.locksMu.Unlock()
		// The last user removes it, so that an ended run leaves nothing behind.
		if lock.users--; lock.users == 0 {
			delete(ps.locks, runID)
		}
	}
}

// NewPubSub creates an empty hub.
func NewPubSub() *PubSub {
	return &PubSub{subs: make(map[string][]chan PushedEvent), locks: make(map[string]*runLock)}
}

// Subscribe registers a buffered channel for the given run.
// The caller must drain the channel and call the returned cancel func to
// deregister and close it when done (e.g. on SSE client disconnect). The hub
// closes the channel itself when a recorded event does not fit.
func (ps *PubSub) Subscribe(runID string) (<-chan PushedEvent, func()) {
	ch := make(chan PushedEvent, runStreamBuffer)
	ps.mu.Lock()
	ps.subs[runID] = append(ps.subs[runID], ch)
	ps.mu.Unlock()

	cancel := func() {
		ps.mu.Lock()
		defer ps.mu.Unlock()
		ps.removeLocked(runID, ch)
	}
	return ch, cancel
}

// removeLocked deregisters ch and closes it. A channel already removed stays as it is.
func (ps *PubSub) removeLocked(runID string, ch chan PushedEvent) {
	i := slices.Index(ps.subs[runID], ch)
	if i < 0 {
		return
	}
	ps.subs[runID] = slices.Delete(ps.subs[runID], i, i+1)
	if len(ps.subs[runID]) == 0 {
		delete(ps.subs, runID)
	}
	close(ch)
}

// Publish fans an event out to all current subscribers for the run. A subscriber
// whose buffer is full loses an unrecorded event. For a recorded one (SequenceNo
// above zero) its channel is closed, so its stream ends and resumes after the
// last event it got instead of skipping one.
// The lock is held for the duration so a channel is never closed while a send
// is in flight (which would panic even with a select).
func (ps *PubSub) Publish(runID string, ev PushedEvent) {
	if ev.At.IsZero() {
		ev.At = eventTime()
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	// Cloned because a removal shifts the subscribers.
	for _, ch := range slices.Clone(ps.subs[runID]) {
		select {
		case ch <- ev:
		default:
			if ev.SequenceNo > 0 {
				ps.removeLocked(runID, ch)
			}
		}
	}
}

// eventTime is the time keelgate-agents gives an event. Postgres stores
// microseconds, so minting at that precision keeps a live event's time equal to
// the same event's time on replay.
func eventTime() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
