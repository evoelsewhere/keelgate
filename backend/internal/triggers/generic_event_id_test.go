package triggers

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// A generic source may say where the id of an event is, the way it says where
// the event type is (#186). With an id, a delivery that carries a known id is a
// repeat however late it comes, and another id is another event.

var (
	bearerVerification = map[string]any{"method": genericBearer}
	hmacVerification   = map[string]any{"method": genericHMACSHA256, "header": "X-Signature", "prefix": "sha256="}
)

// withEventID is a generic config that names where the id of an event sits:
// ("path", "id") for a field of the body, ("header", "X-Webhook-Id") for a header.
func withEventID(verification map[string]any, key, value string) map[string]any {
	return map[string]any{"verification": verification, "event_id": map[string]any{key: value}}
}

// fixedClock drives the replay windows of the mock repository from a clock the
// test moves, so "an hour later" is a line rather than an hour.
type fixedClock struct{ at time.Time }

func (c *fixedClock) now() time.Time          { return c.at }
func (c *fixedClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func TestGenericEventID_ConfigValidation(t *testing.T) {
	a := &genericAdapter{}
	valid := map[string]map[string]any{
		"bearer, a field":  withEventID(bearerVerification, "path", "id"),
		"bearer, a header": withEventID(bearerVerification, "header", "X-Webhook-Id"),
		"hmac, a field":    withEventID(hmacVerification, "path", "event.id"),
		"hmac, a header":   withEventID(hmacVerification, "header", "X-Webhook-Id"),
	}
	for name, c := range valid {
		if err := a.ValidateConfig(c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	invalid := map[string]map[string]any{
		"neither":              {"verification": bearerVerification, "event_id": map[string]any{}},
		"both":                 {"verification": bearerVerification, "event_id": map[string]any{"path": "id", "header": "X-Id"}},
		"bad path":             withEventID(bearerVerification, "path", "event..id"),
		"bad header":           withEventID(bearerVerification, "header", "X Webhook Id"),
		"authorization header": withEventID(bearerVerification, "header", "Authorization"),
		"signature header":     withEventID(hmacVerification, "header", "x-signature"),
		"signed id already":    withEventID(map[string]any{"method": genericStandardWebhooks}, "path", "id"),
		"unknown nested key":   withEventID(bearerVerification, "field", "id"),
	}
	for name, c := range invalid {
		if err := a.ValidateConfig(c); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: got %v, want ErrValidation", name, err)
		}
		if _, err := a.ForSource(c); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: ForSource got %v, want ErrValidation", name, err)
		}
	}
	// The setting is new, and a key beside it is still refused.
	if err := a.ValidateConfig(map[string]any{"verification": bearerVerification, "event_ids": map[string]any{"path": "id"}}); !errors.Is(err, ErrValidation) {
		t.Errorf("an unknown key beside event_id: got %v, want ErrValidation", err)
	}
}

func TestGenericEventID_DeliveryID(t *testing.T) {
	body := []byte(`{"id":"evt_1","event":{"id":"nested"}}`)
	byPath := configuredGeneric(t, withEventID(bearerVerification, "path", "id"))
	byNested := configuredGeneric(t, withEventID(hmacVerification, "path", "event.id"))
	byHeader := configuredGeneric(t, withEventID(bearerVerification, "header", "X-Webhook-Id"))

	cases := map[string]struct{ got, want string }{
		"field":           {byPath.DeliveryID(nil, body), "evt_1"},
		"nested field":    {byNested.DeliveryID(nil, body), "nested"},
		"header":          {byHeader.DeliveryID(http.Header{"X-Webhook-Id": {" msg_1 "}}, body), "msg_1"},
		"header missing":  {byHeader.DeliveryID(http.Header{}, body), ""},
		"field missing":   {byPath.DeliveryID(nil, []byte(`{"event":{}}`)), ""},
		"body not JSON":   {byPath.DeliveryID(nil, []byte(`id=evt_1`)), ""},
		"empty body":      {byPath.DeliveryID(nil, nil), ""},
		"id with a NUL":   {byPath.DeliveryID(nil, []byte(`{"id":"a\u0000b"}`)), "ab"},
		"id too long":     {byPath.DeliveryID(nil, []byte(`{"id":"`+strings.Repeat("x", maxEventIDBytes+1)+`"}`)), ""},
		"id at the bound": {byPath.DeliveryID(nil, []byte(`{"id":"`+strings.Repeat("x", maxEventIDBytes)+`"}`)), strings.Repeat("x", maxEventIDBytes)},
	}
	for name, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: DeliveryID = %q, want %q", name, c.got, c.want)
		}
	}
}

// The reported bug: a bearer source takes the same body for the same event for
// thirty seconds only, so a sender whose answer was lost starts a second run an
// hour later. With an id the sender names its events, and the retry is a repeat.
func TestIngest_EventID_ALateRetryStartsNoSecondRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		// retry is what the same event an hour later is: a repeat when the source
		// knows the event by its id, and a new event when it does not.
		retry IngestOutcome
		runs  int
	}{
		{"with the setting", withEventID(bearerVerification, "path", "id"), IngestDuplicate, 1},
		{"without it", methodConfig(genericBearer), IngestAccepted, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			clock := &fixedClock{at: time.Unix(1_800_000_000, 0)}
			deps.repo.now = clock.now
			src, err := createGeneric(t, deps.sources, tc.config, "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			auth := http.Header{"Authorization": {"Bearer " + src.Secret}}
			body := []byte(`{"id":"evt_1","data":{"title":"Disk full"}}`)

			if out, err := svc.Ingest(t.Context(), src.ID, auth, body); err != nil || out.Outcome != IngestAccepted {
				t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
			}
			drainPending(t, svc, deps.repo)

			// The sender lost the answer and tries again an hour later.
			clock.advance(time.Hour)
			out, err := svc.Ingest(t.Context(), src.ID, auth, body)
			if err != nil {
				t.Fatalf("late retry: %v", err)
			}
			if out.Outcome != tc.retry {
				t.Errorf("late retry = %v, want %v", out.Outcome, tc.retry)
			}
			drainPending(t, svc, deps.repo)
			if got := deps.agents.callCount(); got != tc.runs {
				t.Errorf("runs started = %d, want %d", got, tc.runs)
			}
		})
	}
}

// With an id, a delivery that carries a known id is a repeat however late it
// comes: past the replay window, too, because the id of the delivery row holds
// for good.
func TestIngest_EventID_RepeatIsRecordedHoweverLate(t *testing.T) {
	svc, deps := newTestService(t)
	clock := &fixedClock{at: time.Unix(1_800_000_000, 0)}
	deps.repo.now = clock.now
	src, err := createGeneric(t, deps.sources, withEventID(bearerVerification, "header", "X-Webhook-Id"), "")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
	body := []byte(`{"data":{"title":"Disk full"}}`)
	send := func(id string) IngestResult {
		t.Helper()
		out, err := svc.Ingest(t.Context(), src.ID, http.Header{
			"Authorization": {"Bearer " + src.Secret}, "X-Webhook-Id": {id},
		}, body)
		if err != nil {
			t.Fatalf("Ingest(%s): %v", id, err)
		}
		return out
	}

	if got := send("evt_1"); got.Outcome != IngestAccepted {
		t.Fatalf("first arrival = %v, want accepted", got.Outcome)
	}
	drainPending(t, svc, deps.repo)

	// A day later, past the replay window and past the bearer repeat window.
	clock.advance(25 * time.Hour)
	if got := send("evt_1"); got.Outcome != IngestDuplicate {
		t.Errorf("the same id a day later = %v, want a duplicate", got.Outcome)
	}
	all := deps.repo.allDeliveries()
	if len(all) != 2 || all[1].RedeliveryOf == nil {
		t.Fatalf("deliveries = %d, want the repeat recorded against the original", len(all))
	}
	if got := deps.agents.callCount(); got != 1 {
		t.Errorf("runs started by the repeat = %d, want 1", got)
	}

	// Another id is another event, with the very same text.
	if got := send("evt_2"); got.Outcome != IngestAccepted {
		t.Fatalf("a new id = %v, want accepted", got.Outcome)
	}
	drainPending(t, svc, deps.repo)
	if got := deps.agents.callCount(); got != 2 {
		t.Errorf("runs started by another id = %d, want 2", got)
	}
}

// Under HMAC the id in the body is signed, so two alerts with the same text and
// different ids are two events, and neither is taken for a replay of the other.
func TestIngest_EventID_SameTextTwoIDsUnderHMAC(t *testing.T) {
	svc, deps := newTestService(t)
	clock := &fixedClock{at: time.Unix(1_800_000_000, 0)}
	deps.repo.now = clock.now
	src, err := createGeneric(t, deps.sources, withEventID(hmacVerification, "path", "id"), "")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
	send := func(body string) IngestOutcome {
		t.Helper()
		out, err := svc.Ingest(t.Context(), src.ID, hmacHeaders(src.Secret, []byte(body)), []byte(body))
		if err != nil {
			t.Fatalf("Ingest: %v", err)
		}
		return out.Outcome
	}

	const text = `"data":{"title":"Disk full"}`
	if got := send(`{"id":"evt_1",` + text + `}`); got != IngestAccepted {
		t.Fatalf("first event = %v, want accepted", got)
	}
	drainPending(t, svc, deps.repo)
	clock.advance(time.Hour)
	if got := send(`{"id":"evt_2",` + text + `}`); got != IngestAccepted {
		t.Errorf("second event with the same text = %v, want accepted", got)
	}
	drainPending(t, svc, deps.repo)
	if got := deps.agents.callCount(); got != 2 {
		t.Errorf("runs started = %d, want 2", got)
	}

	// The same event again, however late, is still one event.
	clock.advance(48 * time.Hour)
	if got := send(`{"id":"evt_1",` + text + `}`); got != IngestDuplicate {
		t.Errorf("the first event two days later = %v, want a duplicate", got)
	}
	drainPending(t, svc, deps.repo)
	if got := deps.agents.callCount(); got != 2 {
		t.Errorf("runs started after the late repeat = %d, want 2", got)
	}
}

// An id in a header is not covered by an HMAC signature, so there the defence
// that keys on the signed body stays, as it does for GitHub.
func TestIngest_EventID_HeaderUnderHMACKeepsTheBodyDefence(t *testing.T) {
	svc, deps := newTestService(t)
	clock := &fixedClock{at: time.Unix(1_800_000_000, 0)}
	deps.repo.now = clock.now
	src, err := createGeneric(t, deps.sources, withEventID(hmacVerification, "header", "X-Webhook-Id"), "")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
	body := []byte(`{"data":{"title":"Disk full"}}`)
	send := func(id string) (IngestOutcome, error) {
		h := hmacHeaders(src.Secret, body)
		h.Set("X-Webhook-Id", id)
		out, err := svc.Ingest(t.Context(), src.ID, h, body)
		return out.Outcome, err
	}

	if got, err := send("evt_1"); err != nil || got != IngestAccepted {
		t.Fatalf("first arrival = %v, %v; want accepted", got, err)
	}
	clock.advance(time.Hour)
	if got, err := send("evt_1"); err != nil || got != IngestDuplicate {
		t.Errorf("the same event an hour later = %v, %v; want a duplicate", got, err)
	}
	if _, err := send("evt_2"); !errors.Is(err, ErrReplayedPayload) {
		t.Errorf("the same body under a new id: got %v, want ErrReplayedPayload", err)
	}
}

// An event without the field is refused, and the source counts it with a reason
// that names the field. An id longer than the platform stores is refused the
// same way, and says so.
func TestIngest_EventID_MissingIsRefusedAndCounted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		body   string
		want   string
	}{
		{"field of the body", withEventID(bearerVerification, "path", "event.id"), `{"data":{"title":"Disk full"}}`, "no field \"event.id\""},
		{"header", withEventID(bearerVerification, "header", "X-Webhook-Id"), `{"id":"evt_1"}`, "no header \"X-Webhook-Id\""},
		{"id too long", withEventID(bearerVerification, "path", "id"), `{"id":"` + strings.Repeat("x", maxEventIDBytes+1) + `"}`, "longer than 256 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := createGeneric(t, deps.sources, tc.config, "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			body := []byte(tc.body)
			_, err = svc.Ingest(t.Context(), src.ID, http.Header{"Authorization": {"Bearer " + src.Secret}}, body)
			if !errors.Is(err, ErrMissingDeliveryID) {
				t.Fatalf("got %v, want ErrMissingDeliveryID", err)
			}
			if len(deps.repo.allDeliveries()) != 0 {
				t.Error("a refused event must not be recorded as a delivery")
			}
			src2 := deps.repo.sources[src.ID]
			if src2.RejectionCount != 1 || !strings.Contains(src2.LastRejectionReason, tc.want) {
				t.Errorf("rejection = %d, %q; want one that names %q", src2.RejectionCount, src2.LastRejectionReason, tc.want)
			}
		})
	}
}

// A declared source takes the setting, and a key beside it is refused as today.
func TestSourceApply_GenericEventID(t *testing.T) {
	_, deps := newTestService(t)
	declared := withEventID(hmacVerification, "path", "id")
	if res := mustApply(t, deps.sources, genericSourceItem(t, declared, "s3cret"), declarative.OutcomeProjected); deps.repo.sources[res.ID].Config["event_id"] == nil {
		t.Error("the declared source stored no event_id")
	}
	mustApply(t, deps.sources, genericSourceItem(t, withEventID(bearerVerification, "field", "id"), "token"), declarative.OutcomeInvalid)
	mustApply(t, deps.sources, genericSourceItem(t, withEventID(map[string]any{"method": genericStandardWebhooks}, "path", "id"), "whsec_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="), declarative.OutcomeInvalid)
}
