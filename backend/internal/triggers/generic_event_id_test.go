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

// byField and byHeader are generic configs that say where the id of an event sits.
func byField(verification map[string]any, path string) map[string]any {
	return map[string]any{"verification": verification, "event_id": map[string]any{"path": path}}
}

func byHeader(verification map[string]any, name string) map[string]any {
	return map[string]any{"verification": verification, "event_id": map[string]any{"header": name}}
}

// fixedClock drives the replay windows of the mock repository from a clock the
// test moves, so "an hour later" is a line rather than an hour.
type fixedClock struct{ at time.Time }

func (c *fixedClock) now() time.Time          { return c.at }
func (c *fixedClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func TestGenericEventID_ConfigValidation(t *testing.T) {
	a := &genericAdapter{}
	valid := map[string]map[string]any{
		"bearer, a field":  byField(bearerVerification, "id"),
		"bearer, a header": byHeader(bearerVerification, "X-Webhook-Id"),
		"hmac, a field":    byField(hmacVerification, "event.id"),
		"hmac, a header":   byHeader(hmacVerification, "X-Webhook-Id"),
	}
	for name, c := range valid {
		if err := a.ValidateConfig(c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	invalid := map[string]map[string]any{
		"neither":              {"verification": bearerVerification, "event_id": map[string]any{}},
		"both":                 {"verification": bearerVerification, "event_id": map[string]any{"path": "id", "header": "X-Id"}},
		"bad path":             byField(bearerVerification, "event..id"),
		"bad header":           byHeader(bearerVerification, "X Webhook Id"),
		"authorization header": byHeader(bearerVerification, "Authorization"),
		"signature header":     byHeader(hmacVerification, "x-signature"),
		"signed id already":    byField(map[string]any{"method": genericStandardWebhooks}, "id"),
		"unknown nested key":   {"verification": bearerVerification, "event_id": map[string]any{"field": "id"}},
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
	byPath := configuredGeneric(t, byField(bearerVerification, "id"))
	byNested := configuredGeneric(t, byField(hmacVerification, "event.id"))
	byHeader := configuredGeneric(t, byHeader(bearerVerification, "X-Webhook-Id"))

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
		{"with the setting", byField(bearerVerification, "id"), IngestDuplicate, 1},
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
	src, err := createGeneric(t, deps.sources, byHeader(bearerVerification, "X-Webhook-Id"), "")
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
	src, err := createGeneric(t, deps.sources, byField(hmacVerification, "id"), "")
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
// that keys on the signed body stays, as it does for GitHub: a second delivery
// of the same body starts nothing, whatever id it arrives under. What it does
// not do is answer the sender worse than a source without the setting would.
// That one is recorded as a repeat and answered as one, and this is too.
func TestIngest_EventID_HeaderUnderHMACKeepsTheBodyDefence(t *testing.T) {
	svc, deps := newTestService(t)
	clock := &fixedClock{at: time.Unix(1_800_000_000, 0)}
	deps.repo.now = clock.now
	src, err := createGeneric(t, deps.sources, byHeader(hmacVerification, "X-Webhook-Id"), "")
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
	drainPending(t, svc, deps.repo)
	clock.advance(time.Hour)
	if got, err := send("evt_1"); err != nil || got != IngestDuplicate {
		t.Errorf("the same event an hour later = %v, %v; want a duplicate", got, err)
	}

	// The same signed body under an id of the sender's choosing. Nothing new
	// starts, the sender is answered as it is for any repeat, and the source
	// counts no rejection for a request that verified perfectly.
	got, err := send("evt_2")
	if err != nil || got != IngestDuplicate {
		t.Errorf("the same body under a new id = %v, %v; want a duplicate, as without the setting", got, err)
	}
	drainPending(t, svc, deps.repo)
	if runs := deps.agents.callCount(); runs != 1 {
		t.Errorf("runs started = %d, want 1: the body defence must still hold", runs)
	}
	if reason := deps.repo.sources[src.ID].LastRejectionReason; reason != "" {
		t.Errorf("the source recorded a rejection %q for a verified delivery", reason)
	}
	all := deps.repo.allDeliveries()
	last := all[len(all)-1]
	if last.Status != StatusDuplicate || last.RedeliveryOf == nil {
		t.Errorf("the repeat was not recorded against the first delivery: status %q", last.Status)
	}
	if !strings.Contains(reasonOf(last), "evt_1") {
		t.Errorf("reason = %q, want one that names the delivery this body first arrived as", reasonOf(last))
	}
}

// An id names one event for the life of the source, and a sender that reuses
// one for a different event is not starting a second one. What the event must
// not do is disappear: it is stored with its payload, under a reason that says
// the id was reused, so a person can see it happened and replay it.
func TestIngest_EventID_AReusedIDWithDifferentContentIsNotARedelivery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		// auth builds the headers of one delivery: how it is verified, and the
		// event id when the source reads it from a header.
		auth func(secret, body string) http.Header
	}{
		{"bearer, a field", byField(bearerVerification, "id"), bearerAuth("")},
		{"bearer, a header", byHeader(bearerVerification, "X-Webhook-Id"), bearerAuth("evt_1")},
		{"hmac, a field", byField(hmacVerification, "id"), hmacAuth("")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := createGeneric(t, deps.sources, tc.config, "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			send := func(body string) IngestResult {
				t.Helper()
				out, err := svc.Ingest(t.Context(), src.ID, tc.auth(src.Secret, body), []byte(body))
				if err != nil {
					t.Fatalf("Ingest: %v", err)
				}
				return out
			}

			first := send(`{"id":"evt_1","data":{"title":"Disk full on db-1"}}`)
			if first.Outcome != IngestAccepted {
				t.Fatalf("first event = %v, want accepted", first.Outcome)
			}
			drainPending(t, svc, deps.repo)

			second := send(`{"id":"evt_1","data":{"title":"CPU on fire on web-9"}}`)
			drainPending(t, svc, deps.repo)
			if second.Outcome != IngestDuplicate {
				t.Errorf("the reused id = %v, want a duplicate: an id names one event", second.Outcome)
			}
			if runs := deps.agents.callCount(); runs != 1 {
				t.Errorf("runs started = %d, want 1", runs)
			}

			all := deps.repo.allDeliveries()
			if len(all) != 2 {
				t.Fatalf("deliveries = %d, want the second arrival recorded, not discarded", len(all))
			}
			last := all[len(all)-1]
			if !strings.Contains(string(last.Payload), "CPU on fire") {
				t.Errorf("the second event's payload is %q, want it stored: this row is its only copy", last.Payload)
			}
			if !strings.Contains(reasonOf(last), "already used here for a different event") {
				t.Errorf("reason = %q, want one that says the id was reused with different content", reasonOf(last))
			}
			if last.RedeliveryOf == nil || *last.RedeliveryOf != all[0].ID {
				t.Errorf("the second arrival points at %v, want the delivery that first used the id", last.RedeliveryOf)
			}
		})
	}
}

// The reason a source records says why the delivery carried no usable id, and
// it is true: an empty body is not an id that is too long, however the source
// reads its ids.
func TestIngest_EventID_MissingIsRefusedAndCounted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		body   string
		auth   func(secret, body string) http.Header
		// want is what the recorded reason has to say, and never what it must not.
		want, never string
	}{
		{"field of the body", byField(bearerVerification, "event.id"), `{"data":{"title":"Disk full"}}`, bearerAuth(""), `no field "event.id"`, "longer than"},
		{"header", byHeader(bearerVerification, "X-Webhook-Id"), `{"id":"evt_1"}`, bearerAuth(""), `no header "X-Webhook-Id"`, "longer than"},
		{"id too long", byField(bearerVerification, "id"), `{"id":"` + strings.Repeat("x", maxEventIDBytes+1) + `"}`, bearerAuth(""), "longer than 256 bytes", "carries no field"},
		{"empty body, a field", byField(bearerVerification, "id"), ``, bearerAuth(""), "the delivery has an empty body", "longer than"},
		{"empty body, a header", byHeader(bearerVerification, "X-Webhook-Id"), ``, bearerAuth("evt_1"), "the delivery has an empty body", "longer than"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := createGeneric(t, deps.sources, tc.config, "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			_, err = svc.Ingest(t.Context(), src.ID, tc.auth(src.Secret, tc.body), []byte(tc.body))
			if !errors.Is(err, ErrMissingDeliveryID) {
				t.Fatalf("got %v, want ErrMissingDeliveryID", err)
			}
			if len(deps.repo.allDeliveries()) != 0 {
				t.Error("a refused event must not be recorded as a delivery")
			}
			src2 := deps.repo.sources[src.ID]
			if src2.RejectionCount != 1 || !strings.Contains(src2.LastRejectionReason, tc.want) {
				t.Errorf("rejection = %d, %q; want one that says %q", src2.RejectionCount, src2.LastRejectionReason, tc.want)
			}
			if strings.Contains(src2.LastRejectionReason, tc.never) {
				t.Errorf("reason = %q, want no word of %q, which was not the problem", src2.LastRejectionReason, tc.never)
			}
		})
	}
}

// bearerAuth and hmacAuth are the headers of one delivery, with the event id
// when the source reads it from one.
func bearerAuth(eventID string) func(secret, body string) http.Header {
	return func(secret, _ string) http.Header {
		h := http.Header{"Authorization": {"Bearer " + secret}}
		if eventID != "" {
			h.Set("X-Webhook-Id", eventID)
		}
		return h
	}
}

func hmacAuth(eventID string) func(secret, body string) http.Header {
	return func(secret, body string) http.Header {
		h := hmacHeaders(secret, []byte(body))
		if eventID != "" {
			h.Set("X-Webhook-Id", eventID)
		}
		return h
	}
}

// reasonOf is why a delivery ended as it did, empty when it carries no reason.
func reasonOf(d *Delivery) string {
	if d.Reason == nil {
		return ""
	}
	return *d.Reason
}

// genericOf is the generic adapter a config builds, whichever of the two forms
// ForSource returns: an hmac source carries a supplied secret and is wrapped.
func genericOf(t *testing.T, config map[string]any) *genericAdapter {
	t.Helper()
	switch a := configuredGeneric(t, config).(type) {
	case *genericAdapter:
		return a
	case *genericSuppliedAdapter:
		return a.genericAdapter
	}
	t.Fatalf("adapter = %T, want a generic one", configuredGeneric(t, config))
	return nil
}

// The reason a delivery is refused and the fact that it is refused come from
// one decision, so a source is never told an id is missing when it was read, or
// too long when it was never looked at.
func TestGenericEventID_ReasonAgreesWithDeliveryID(t *testing.T) {
	body := []byte(`{"id":"evt_1"}`)
	long := []byte(`{"id":"` + strings.Repeat("x", maxEventIDBytes+1) + `"}`)
	for _, tc := range []struct {
		name    string
		config  map[string]any
		headers http.Header
		body    []byte
		want    string
	}{
		{"usable", byField(bearerVerification, "id"), nil, body, ""},
		{"missing field", byField(bearerVerification, "event.id"), nil, body, "carries no field \"event.id\""},
		{"empty body", byField(bearerVerification, "id"), nil, nil, "has an empty body"},
		{"too long", byField(bearerVerification, "id"), nil, long, "longer than 256 bytes"},
		{"usable header", byHeader(bearerVerification, "X-Webhook-Id"), http.Header{"X-Webhook-Id": {"evt_1"}}, body, ""},
		{"missing header", byHeader(bearerVerification, "X-Webhook-Id"), nil, body, "carries no header \"X-Webhook-Id\""},
		{"header id, empty body", byHeader(bearerVerification, "X-Webhook-Id"), http.Header{"X-Webhook-Id": {"evt_1"}}, nil, "has an empty body"},
		{"header id, nothing else wrong", byHeader(hmacVerification, "X-Webhook-Id"), http.Header{"X-Webhook-Id": {"evt_1"}}, []byte(`not json at all`), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := genericOf(t, tc.config)
			id := a.DeliveryID(tc.headers, tc.body)
			reason := a.MissingDeliveryIDReason(tc.headers, tc.body)
			if (id == "") != (reason != "") {
				t.Fatalf("DeliveryID = %q, reason = %q; a delivery is refused exactly when there is a reason for it", id, reason)
			}
			if !strings.Contains(reason, tc.want) {
				t.Errorf("reason = %q, want it to say %q", reason, tc.want)
			}
		})
	}
}

// Two events of one length that begin alike are where a repeat recorded as a
// plain redelivery throws an event away, and once retention has taken the first
// body the sentence is not even true. The row says which of the three things
// happened, and keeps the body wherever that body is the only copy there is.
func TestIngest_EventID_ARepeatThatCannotBeComparedKeepsItsBody(t *testing.T) {
	const cannotTell = "cannot be compared"
	for _, tc := range []struct {
		name          string
		first, second string
		// purge drops the stored body of the first delivery, as retention does.
		purge bool
		// kept is what the repeat's stored body has to contain.
		kept string
		want string
	}{
		{
			name: "the original purged, and the two differ after the excerpt",
			// 601 bytes each, identical up to the 512 an excerpt holds.
			first: eventBody(601, `AAA`), second: eventBody(601, `BBB`), purge: true, kept: `BBB`,
			want: cannotTell,
		},
		{
			name:  "the original purged, and the very same event come back",
			first: eventBody(601, `AAA`), second: eventBody(601, `AAA`), purge: true, kept: `AAA`,
			want: cannotTell,
		},
		{
			name:  "the original purged, and the two differ before the excerpt ends",
			first: `{"id":"evt_1","data":{"title":"Disk full on db-1"}}`, second: `{"id":"evt_1","data":{"title":"CPU on fire on web-9"}}`,
			purge: true, kept: "CPU on fire",
			want: "already used here for a different event",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := createGeneric(t, deps.sources, byField(bearerVerification, "id"), "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			auth := http.Header{"Authorization": {"Bearer " + src.Secret}}

			if out, err := svc.Ingest(t.Context(), src.ID, auth, []byte(tc.first)); err != nil || out.Outcome != IngestAccepted {
				t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
			}
			drainPending(t, svc, deps.repo)
			if n := deps.repo.purgeStoredBodies(); n != 1 {
				t.Fatalf("purged %d bodies, want the one that arrived", n)
			}

			if out, err := svc.Ingest(t.Context(), src.ID, auth, []byte(tc.second)); err != nil || out.Outcome != IngestDuplicate {
				t.Fatalf("second arrival = %v, %v; want a duplicate: an id names one event", out.Outcome, err)
			}
			drainPending(t, svc, deps.repo)
			if runs := deps.agents.callCount(); runs != 1 {
				t.Errorf("runs started = %d, want 1", runs)
			}

			all := deps.repo.allDeliveries()
			if len(all) != 2 {
				t.Fatalf("deliveries = %d, want the repeat recorded against the first", len(all))
			}
			last := all[len(all)-1]
			if !strings.Contains(string(last.Payload), tc.kept) {
				t.Errorf("stored body ends %q, want the arrival's own, with %q in it", last.Payload[max(0, len(last.Payload)-16):], tc.kept)
			}
			if last.PayloadBytes != len(tc.second) {
				t.Errorf("stored %d bytes of an arrival of %d", last.PayloadBytes, len(tc.second))
			}
			// Whatever else it says, it must not claim a redelivery it cannot know about.
			if reason := reasonOf(last); !strings.Contains(reason, tc.want) {
				t.Errorf("reason = %q, want one that says %q", reason, tc.want)
			} else if strings.Contains(reason, "redelivered") {
				t.Errorf("reason = %q, want no word of a redelivery, which nothing stored can tell it", reason)
			}
		})
	}
}

// A body over maxPayloadBytes is stored cut, and so is the repeat's copy of it.
// Where the two cut copies agree the platform keeps nothing more of either, so
// the row must say that rather than claim a redelivery, and it must not store a
// second megabyte of bytes the first delivery already holds.
func TestIngest_EventID_ABodyStoredCutIsSaidToBeAlike(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second string
		want          string
	}{
		{
			name: "the two differ before the cut",
			// The pad is at the end, so a difference in the title sits inside the first megabyte.
			first:  strings.Replace(eventBody(maxPayloadBytes+64, `AAA`), "Disk full", "Disk full on db-1", 1),
			second: strings.Replace(eventBody(maxPayloadBytes+64, `AAA`), "Disk full", "CPU fire on web-9", 1),
			want:   "already used here for a different event",
		},
		{
			name:  "the two differ only past the cut",
			first: eventBody(maxPayloadBytes+64, `AAA`), second: eventBody(maxPayloadBytes+64, `BBB`),
			want: "the two cannot be told apart",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := createGeneric(t, deps.sources, byField(bearerVerification, "id"), "")
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
			auth := http.Header{"Authorization": {"Bearer " + src.Secret}}

			if out, err := svc.Ingest(t.Context(), src.ID, auth, []byte(tc.first)); err != nil || out.Outcome != IngestAccepted {
				t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
			}
			drainPending(t, svc, deps.repo)
			if out, err := svc.Ingest(t.Context(), src.ID, auth, []byte(tc.second)); err != nil || out.Outcome != IngestDuplicate {
				t.Fatalf("second arrival = %v, %v; want a duplicate", out.Outcome, err)
			}
			all := deps.repo.allDeliveries()
			if len(all) != 2 {
				t.Fatalf("deliveries = %d, want the repeat recorded against the first", len(all))
			}
			// The row has to hold the event it may have swallowed, whatever its size.
			last := all[1]
			if len(last.Payload) != maxPayloadBytes || last.PayloadBytes != len(tc.second) {
				t.Errorf("the repeat stored %d bytes of %d, want the start of its own event", len(last.Payload), last.PayloadBytes)
			}
			if reason := reasonOf(last); !strings.Contains(reason, tc.want) {
				t.Errorf("reason = %q, want one that says %q", reason, tc.want)
			} else if strings.Contains(reason, "redelivered") {
				t.Errorf("reason = %q, want no word of a redelivery: nothing stored here proves one", reason)
			}
			if _, err := svc.Redeliver(t.Context(), testTenant, last.ID, RedeliverRequest{}, "user:1", true); err != nil {
				t.Errorf("Redeliver the repeat: %v", err)
			}
		})
	}
}

// eventBody is a valid event of exactly size bytes under the one id, ending in
// tail, so two of them can be the same length and differ only at the end.
func eventBody(size int, tail string) string {
	const head = `{"id":"evt_1","data":{"title":"Disk full","pad":"`
	const end = `"}}`
	return head + strings.Repeat("x", size-len(head)-len(end)-len(tail)) + tail + end
}

// The second event of a reused id started nothing, so the row it was recorded on
// has to be worth something: it holds the payload, and replaying it starts the
// run the event should have started.
func TestIngest_EventID_ASwallowedEventCanBeReplayed(t *testing.T) {
	svc, deps := newTestService(t)
	src, err := createGeneric(t, deps.sources, byField(bearerVerification, "id"), "")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	genericTrigger(t, deps, src.ID, "on-alert", genericEventTypeDefault)
	auth := http.Header{"Authorization": {"Bearer " + src.Secret}}

	for _, body := range []string{`{"id":"evt_1","data":{"title":"Disk full on db-1"}}`, `{"id":"evt_1","data":{"title":"CPU on fire on web-9"}}`} {
		if _, err := svc.Ingest(t.Context(), src.ID, auth, []byte(body)); err != nil {
			t.Fatalf("Ingest: %v", err)
		}
	}
	drainPending(t, svc, deps.repo)
	if runs := deps.agents.callCount(); runs != 1 {
		t.Fatalf("runs before the replay = %d, want 1", runs)
	}

	all := deps.repo.allDeliveries()
	swallowed := all[len(all)-1]
	if _, err := svc.Redeliver(t.Context(), testTenant, swallowed.ID, RedeliverRequest{}, "user:1", true); err != nil {
		t.Fatalf("Redeliver: %v", err)
	}
	drainPending(t, svc, deps.repo)
	if runs := deps.agents.callCount(); runs != 2 {
		t.Errorf("runs after replaying the swallowed event = %d, want 2", runs)
	}
	call, _ := deps.agents.lastCall()
	if !strings.Contains(call.initialMessage, "CPU on fire on web-9") {
		t.Errorf("the replayed run says %q, want the event that was swallowed", call.initialMessage)
	}
}

// A declared source takes the setting, and a key beside it is refused as today.
func TestSourceApply_GenericEventID(t *testing.T) {
	_, deps := newTestService(t)
	declared := byField(hmacVerification, "id")
	if res := mustApply(t, deps.sources, genericSourceItem(t, declared, "s3cret"), declarative.OutcomeProjected); deps.repo.sources[res.ID].Config["event_id"] == nil {
		t.Error("the declared source stored no event_id")
	}
	unknownKey := map[string]any{"verification": bearerVerification, "event_id": map[string]any{"field": "id"}}
	mustApply(t, deps.sources, genericSourceItem(t, unknownKey, "token"), declarative.OutcomeInvalid)
	mustApply(t, deps.sources, genericSourceItem(t, byField(map[string]any{"method": genericStandardWebhooks}, "id"), "whsec_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="), declarative.OutcomeInvalid)
}

// Where the id of a delivery is a hash of its body or the provider's own, a
// repeat is a redelivery also when the first body is gone or was stored cut. It
// keeps no second body, so the console offers no replay of an event that ran.
func TestIngest_ARepeatOfASourceWithNoEventIDIsARedelivery(t *testing.T) {
	alert := []byte(`{"groupKey":"g","status":"firing","receiver":"k"}`)
	large := []byte(eventBody(maxPayloadBytes+64, `AAA`))
	bearer := func(secret string, _ []byte) http.Header { return http.Header{"Authorization": {"Bearer " + secret}} }
	for name, tc := range map[string]struct {
		source  func(deps *testDeps) (*SourceResponse, error)
		headers func(secret string, body []byte) http.Header
		body    []byte
		purge   bool
	}{
		"Alertmanager, the first body purged": {
			func(deps *testDeps) (*SourceResponse, error) {
				return deps.sources.CreateSource(t.Context(), testTenant, CreateSourceRequest{Name: "am", Provider: ProviderAlertmanager})
			}, bearer, alert, true,
		},
		"GitHub, the first body purged": {
			func(deps *testDeps) (*SourceResponse, error) { return mustSource(t, deps.sources), nil }, sign, prBody("opened", "main"), true,
		},
		"HMAC, a body stored cut": {
			func(deps *testDeps) (*SourceResponse, error) {
				return createGeneric(t, deps.sources, hmacConfig("X-Signature", "sha256=", ""), "")
			}, hmacHeaders, large, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := tc.source(deps)
			if err != nil {
				t.Fatalf("CreateSource: %v", err)
			}
			headers := tc.headers(src.Secret, tc.body)
			if out, err := svc.Ingest(t.Context(), src.ID, headers, tc.body); err != nil || out.Outcome != IngestAccepted {
				t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
			}
			if tc.purge {
				deps.repo.purgeStoredBodies()
			}
			if out, err := svc.Ingest(t.Context(), src.ID, headers, tc.body); err != nil || out.Outcome != IngestDuplicate {
				t.Fatalf("second arrival = %v, %v; want a duplicate", out.Outcome, err)
			}
			all := deps.repo.allDeliveries()
			last := all[len(all)-1]
			if reason := reasonOf(last); reason != "the sender redelivered an event this source has already handled" {
				t.Errorf("reason = %q, want a redelivery", reason)
			}
			if len(last.Payload) != 0 || last.PayloadBytes != 0 {
				t.Errorf("the redelivery stored %d bytes, want none", len(last.Payload))
			}
		})
	}
}
