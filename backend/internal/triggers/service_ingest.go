package triggers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// ─── Ingest (webhook) ─────────────────────────────────────────────────────────

// ingestWithoutSecret serves a source that is still waiting for its signing
// secret (ADR Decision 5). Verify cannot run, so the source answers only the
// provider handshake, unsigned, and writes no row, takes no replay key and moves
// no counter. Every other request gets the same ErrSignatureInvalid as a failed
// Verify, so the response does not show that the secret is missing.
func (s *Service) ingestWithoutSecret(ctx context.Context, src *WebhookSource, adapter SourceAdapter, body []byte) (IngestResult, error) {
	if hs, ok := adapter.(handshaker); ok {
		if reply, isHandshake := hs.Handshake(body); isHandshake {
			return IngestResult{Outcome: IngestHandshake, Reply: reply}, nil
		}
	}
	s.recordSourceRejection(ctx, src.ID, "signing secret not set")
	return IngestResult{}, ErrSignatureInvalid
}

// Ingest verifies an inbound delivery, records it and queues its fires. It
// returns IngestAccepted for a new, verified delivery, IngestDuplicate for a
// redelivery and IngestHandshake with the reply for a verified provider
// handshake. Signature/visibility failures are returned as sentinel errors and
// produce no delivery row (so unauthenticated callers cannot flood the audit
// log).
//
// A delivery, the outcome of each trigger that heard it and every fire it
// queues commit together. An error means none of it was stored, so the sender's
// retry is handled as a first arrival.
func (s *Service) Ingest(ctx context.Context, sourceID string, headers http.Header, body []byte) (IngestResult, error) {
	src, err := s.repo.GetSourceByID(ctx, sourceID)
	if err != nil {
		return IngestResult{}, err
	}
	// The answer of an unknown source, and nothing is stored or counted.
	if s.inactive(src.TenantID) {
		return IngestResult{}, ErrSourceNotFound
	}
	if !src.Enabled {
		s.recordSourceRejection(ctx, src.ID, "source is disabled")
		return IngestResult{}, ErrSourceDisabled
	}
	if s.registry.standalone(src) {
		s.recordSourceRejection(ctx, src.ID, "not connected to an integration")
		return IngestResult{}, ErrSourceDisabled
	}
	adapter, err := s.registry.ForSource(*src)
	if err != nil {
		return IngestResult{}, err
	}

	trust, signed := tokenTrustOf(adapter)
	var verifyErr error
	switch {
	case signed:
		verifyErr = s.tokens.Verify(ctx, trust, headers)
	case src.SecretCiphertext == "":
		return s.ingestWithoutSecret(ctx, src, adapter, body)
	default:
		secret, decryptErr := s.cipher.decrypt(src.SecretCiphertext)
		if decryptErr != nil {
			return IngestResult{}, fmt.Errorf("decrypt signing secret: %w", decryptErr)
		}
		verifyErr = adapter.Verify(secret, headers, body)
	}
	if verifyErr != nil {
		// The most common real cause is a mismatched signing secret, and until
		// now it presented as silence. Counted on the source rather than
		// recorded as a delivery: a refused request is usually unauthenticated,
		// so a row per request would be an attacker-controlled write (ADR Decision 4).
		s.recordSourceRejection(ctx, src.ID, verifyRejection(verifyErr))
		return IngestResult{}, ErrSignatureInvalid
	}

	// A handshake is not a delivery: it writes no row and takes no replay key.
	// It is answered only after Verify, so an unsigned caller cannot tell a real
	// source id from an unknown one. It counts as accepted: it is the first sign
	// that the sender reaches the source with the right secret.
	if hs, ok := adapter.(handshaker); ok {
		if reply, isHandshake := hs.Handshake(body); isHandshake {
			s.recordAccepted(ctx, src.ID)
			return IngestResult{Outcome: IngestHandshake, Reply: reply}, nil
		}
	}

	deliveryID := adapter.DeliveryID(headers, body)
	if deliveryID == "" {
		// Replay protection keys entirely on the provider delivery id via the
		// partial unique index on trigger_deliveries. The id is not part of the
		// authenticated payload for every provider (GitHub carries it in an
		// unsigned header; Alertmanager derives it from body content), so a
		// captured-and-replayed delivery whose id was stripped or unparseable
		// would otherwise re-dispatch unbounded. Reject fail-closed.
		//
		// A source that names the id of an event says which one was missing.
		s.recordSourceRejection(ctx, src.ID, missingDeliveryIDReason(adapter, headers, body))
		return IngestResult{}, ErrMissingDeliveryID
	}
	// Replay defense that does not depend on the delivery id being honest. The id
	// is not part of what a provider signs (GitHub puts it in a plain header), so
	// a captured body with a rewritten id verifies perfectly and dedups against
	// nothing — the same event starts a run as many times as it is re-sent. The
	// body is the one thing whoever holds a captured delivery cannot change
	// without invalidating the signature, so the window keys on that, and on the
	// id the body first arrived under so an ordinary provider retry still reads
	// as the duplicate it is.
	//
	// Failing OPEN on a storage error is deliberate: this is a second line behind
	// signature verification, and losing every genuine delivery because one dedup
	// table is unavailable is the larger outage.
	claim, err := s.claimBody(ctx, src.ID, adapter, deliveryID, body)
	if err != nil {
		return IngestResult{}, err
	}

	eventType := adapter.EventType(headers, body)

	delivery := &Delivery{
		ID:                 uuid.NewString(),
		TenantID:           src.TenantID,
		SourceID:           src.ID,
		Kind:               KindWebhook,
		ProviderDeliveryID: claim.deliveryID,
		EventType:          eventType,
		Status:             StatusVerified,
		PayloadExcerpt:     truncate(body, payloadExcerptBytes),
		Payload:            capturePayload(body),
		PayloadBytes:       len(body),
		Sender:             deliverySender(*src, adapter, eventType, body),
		Reason:             unreadableReason(adapter, body),
	}

	// Detached from the request context so that a client that hangs up cannot
	// abort the store half way, and bounded.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchTimeout)
	defer cancel()

	// A body this source has already handled, come back under an id no signature
	// covers, is that delivery again and not a new event.
	if claim.repeats != "" {
		return s.recordRepeatedBody(ctx, *src, adapter, claim.repeats, delivery, body)
	}
	return s.takeDelivery(ctx, *src, adapter, delivery, body)
}

// takeDelivery stores an authenticated delivery with its fires, as a first
// arrival or as a repeat of the one already stored.
func (s *Service) takeDelivery(ctx context.Context, src WebhookSource, adapter SourceAdapter, delivery *Delivery, body []byte) (IngestResult, error) {
	// A repeat keeps the original's sender, so it is recognized before identity
	// is asked anything.
	original, err := s.repo.GetDeliveryByProviderID(ctx, src.ID, delivery.ProviderDeliveryID)
	switch {
	case err == nil:
		return s.recordDuplicate(ctx, src, adapter, original, delivery, body, repeatOf(adapter, original, delivery))
	case !errors.Is(err, ErrDeliveryNotFound):
		return IngestResult{}, fmt.Errorf("look up the delivery: %w", err)
	}

	plan, err := s.prepareFanOut(ctx, src, adapter, arrival{
		deliveryID: delivery.ID, providerDeliveryID: delivery.ProviderDeliveryID, eventType: delivery.EventType,
		body: body, sender: delivery.Sender,
	}, nil)
	if err != nil {
		return IngestResult{}, err
	}
	delivery.Sender = plan.sender
	inserted, queued, err := s.storeDelivery(ctx, delivery, plan)
	if err != nil {
		return IngestResult{}, fmt.Errorf("store delivery: %w", err)
	}
	if !inserted {
		// Another arrival of the same delivery committed since the read above.
		original, err = s.repo.GetDeliveryByProviderID(ctx, src.ID, delivery.ProviderDeliveryID)
		if err != nil {
			return IngestResult{}, fmt.Errorf("look up the delivery: %w", err)
		}
		return s.recordDuplicate(ctx, src, adapter, original, delivery, body, repeatOf(adapter, original, delivery))
	}

	s.recordAccepted(ctx, src.ID)
	s.captureOrigin(ctx, delivery, plan, queued)

	return IngestResult{Outcome: IngestAccepted}, nil
}

// bodyNamedEvents is an adapter whose sender gives events no id, so that the
// body stands for the event during a window. 0 means that they have one.
type bodyNamedEvents interface{ RepeatWindow() time.Duration }

// alertReminder is an adapter whose tool sends an alert again, with the same
// body, for as long as it fires.
type alertReminder interface{ ReminderWindow() time.Duration }

// remindsOfAlert reports whether a repeat of original says that its alert still
// fires, and is no retry of the last arrival.
func (s *Service) remindsOfAlert(ctx context.Context, adapter SourceAdapter, original *Delivery, eventType string) (bool, error) {
	a, ok := adapter.(alertReminder)
	if !ok || eventType != eventAlertFiring {
		return false, nil
	}
	retry, err := s.repo.ArrivedWithin(ctx, original.ID, a.ReminderWindow())
	return err == nil && !retry, err
}

// eventIdentifier is an adapter whose delivery id tells two events with one body apart.
type eventIdentifier interface{ IDDistinguishesEvents() bool }

// unsignedEventID is an adapter whose source names its events by a value no
// signature covers, so that one signed body may come back under a new id
// without anything dishonest having happened.
type unsignedEventID interface{ EventIDUnsigned() bool }

// eventIDNamer is an adapter that can name where a source reads the id of an event.
type eventIDNamer interface{ EventIDField() string }

// deliveryIDNamer is an adapter that can say why a delivery carries no usable
// event id, naming the field or header it reads the id from.
type deliveryIDNamer interface {
	MissingDeliveryIDReason(headers http.Header, body []byte) string
}

// missingDeliveryIDReason is the reason a source records for a delivery with no
// id. It names the field the source was configured to read the id from, when it
// names one, because that is what the sender has to send.
func missingDeliveryIDReason(adapter SourceAdapter, headers http.Header, body []byte) string {
	if a, ok := adapter.(deliveryIDNamer); ok {
		if reason := a.MissingDeliveryIDReason(headers, body); reason != "" {
			return reason
		}
	}
	return "missing provider delivery id"
}

// claim is what the replay ledger says about one arrival.
type claim struct {
	// deliveryID is the id the delivery is stored under.
	deliveryID string
	// repeats is the delivery id this very body first arrived under, set when
	// the arrival is a repeat of that delivery rather than a new event or a
	// replay to refuse. Empty otherwise.
	repeats string
}

// claimBody records the body for the replay defense and returns what the
// delivery is known by. Where the body stands for the event, a repeat within the
// window gets the id of the first arrival, and a later one is a new event.
func (s *Service) claimBody(ctx context.Context, sourceID string, adapter SourceAdapter, deliveryID string, body []byte) (claim, error) {
	c := claim{deliveryID: deliveryID}
	window, fingerprint, named := replayWindow, bodyFingerprint(body), true
	if a, ok := adapter.(bodyNamedEvents); ok && a.RepeatWindow() > 0 {
		window, named = a.RepeatWindow(), false
		c.deliveryID += "." + uuid.NewString()
	}
	if a, ok := adapter.(eventIdentifier); ok && a.IDDistinguishesEvents() {
		fingerprint = deliveryFingerprint(c.deliveryID, body)
	}
	known, err := s.repo.ClaimReplayKey(ctx, sourceID, fingerprint, c.deliveryID, window)
	switch {
	case err != nil:
		s.logger.Error(ctx, "replay check failed; accepting the delivery",
			logging.Field{Key: "source_id", Value: sourceID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return c, nil
	case known != c.deliveryID && named:
		// A source that names its events by a value no signature covers is told
		// the body came back, not that it forged one: the id in a header under an
		// HMAC signature says nothing the holder of a signed delivery could not
		// write, and the same request was recorded as a repeat here before the
		// source named its events at all.
		if a, ok := adapter.(unsignedEventID); ok && a.EventIDUnsigned() {
			c.repeats = known
			return c, nil
		}
		s.recordSourceRejection(ctx, sourceID, "payload already delivered under a different delivery id")
		return claim{}, ErrReplayedPayload
	}
	c.deliveryID = known
	return c, nil
}

// recordRepeatedBody stores an arrival whose body this source has already
// handled, under an id of its own, as the repeat of that delivery. The sender is
// answered as it is for any repeat.
func (s *Service) recordRepeatedBody(ctx context.Context, src WebhookSource, adapter SourceAdapter, firstID string, delivery *Delivery, body []byte) (IngestResult, error) {
	original, err := s.repo.GetDeliveryByProviderID(ctx, src.ID, firstID)
	switch {
	case err == nil:
		// The replay ledger matched this very body, so this repeat is known to
		// carry what the original carried, whatever is left of the original.
		reason := fmt.Sprintf("the same body was already handled here, as event %q", original.ProviderDeliveryID)
		return s.recordDuplicate(ctx, src, adapter, original, delivery, body, repeat{reason: reason})
	case !errors.Is(err, ErrDeliveryNotFound):
		return IngestResult{}, fmt.Errorf("look up the delivery: %w", err)
	}
	// The delivery the replay key remembers is gone, so the arrival is taken as a first one.
	return s.takeDelivery(ctx, src, adapter, delivery, body)
}

// repeat is what becomes of an arrival that carries an id this source has
// already handled: what the row says happened, and whether the arrival's body
// is kept on it. Decided together, so that what a row says and what it holds
// cannot disagree.
type repeat struct {
	// reason is what the delivery row records, in the words an operator reads.
	reason string
	// keepBody says this row is where the arrival's body survives, because
	// nothing stored of the original holds it.
	keepBody bool
}

// repeatOf compares an arrival with the delivery it repeats and decides both
// halves of the answer.
//
// An arrival that carries what the original carried is the redelivery it looks
// like. One that does not is a sender that reused an id for a different event,
// which the source's own configuration invited: this row is where an operator
// finds that out, so it says so. And where nothing stored can settle it, the
// reason says that instead of claiming either, and the body is kept so that the
// doubt costs a row rather than an event.
//
// Only a source that names its events by a field of its own can leave that
// doubt. Any other id is unique to one event: it is a hash of the whole body, as
// for Alertmanager and a source with no event id, or the provider's own. There
// the same id is the same event, also when retention took the body.
func repeatOf(adapter SourceAdapter, original, attempted *Delivery) repeat {
	redelivered := repeat{reason: "the sender redelivered an event this source has already handled"}
	match := contentMatchOf(original, attempted)
	if match != contentDifferent && !namesItsEvents(adapter) {
		return redelivered
	}
	switch match {
	case contentSame:
		return redelivered
	case contentDifferent:
		return repeat{reason: eventIDNamed(adapter, original) + " was already used here for a different event", keepBody: true}
	case contentAlike:
		// The bodies agree up to the cut. What follows it is stored nowhere, so
		// the first row cannot stand for this event: it holds what both begin with.
		return repeat{
			reason:   eventIDNamed(adapter, original) + " was already used here, and this delivery was kept because the two cannot be told apart: only the start of each is stored",
			keepBody: true,
		}
	default:
		// Nothing is stored of the original to compare with, so this body is the
		// only copy there is of what the arrival carried.
		return repeat{
			reason:   eventIDNamed(adapter, original) + " was already used here, and this delivery was kept because the two cannot be compared: the first is not stored in full",
			keepBody: true,
		}
	}
}

// namesItsEvents reports whether the source reads the id of an event from a
// field or header its admin chose, which a sender can use twice.
func namesItsEvents(adapter SourceAdapter) bool {
	a, ok := adapter.(eventIDNamer)
	return ok && a.EventIDField() != ""
}

// eventIDNamed is what the id is called where the sender configured it, so that
// a reason names the setting an admin has to go and look at.
func eventIDNamed(adapter SourceAdapter, original *Delivery) string {
	if a, ok := adapter.(eventIDNamer); ok {
		if field := a.EventIDField(); field != "" {
			return "the event id in " + field
		}
	}
	return fmt.Sprintf("the delivery id %q", original.ProviderDeliveryID)
}

// contentMatch is what comparing an arrival with the delivery it repeats can
// say. Three answers and not two, because the original is not always stored in
// full, and reading a redelivery into two events that merely begin alike throws
// away the event the arrival carried.
type contentMatch int

const (
	// contentSame: both bodies are stored whole, and they are the same bytes.
	contentSame contentMatch = iota
	// contentDifferent: they are not, so this delivery is an event of its own.
	contentDifferent
	// contentAlike: a body is stored cut at maxPayloadBytes, and the cut copies
	// agree. Nothing the platform keeps of the two tells them apart.
	contentAlike
	// contentUnknown: nothing is stored of the original to compare with.
	contentUnknown
)

// contentMatchOf compares an arrival with the delivery it repeats, and says so
// when it cannot.
//
// A byte count or a head that differs proves two events, and both outlive a
// purge: the excerpt is cut from the body by one function and retention nulls
// the payload alone. The stored body settles the rest while it holds the whole
// of it. Past that the platform does not know, and says so.
func contentMatchOf(original, attempted *Delivery) contentMatch {
	switch {
	case original.PayloadBytes != attempted.PayloadBytes,
		original.PayloadExcerpt != attempted.PayloadExcerpt,
		len(original.Payload) > 0 && !bytes.Equal(original.Payload, attempted.Payload):
		return contentDifferent
	// Nothing is stored of the original to compare with. The count and the head
	// above are what a purge leaves, and reading a nil body as a different one
	// would call an honest redelivery a reused id.
	case original.PayloadPurged, len(original.Payload) == 0:
		return contentUnknown
	case original.PayloadBytes > maxPayloadBytes:
		return contentAlike
	default:
		return contentSame
	}
}

// verifyRejection is the reason a source records for a failed Verify. An
// authentic delivery from outside the integration's account has its own.
func verifyRejection(err error) string {
	if refusal, ok := errors.AsType[tokenRefusal](err); ok {
		return string(refusal)
	}
	if errors.Is(err, integrations.ErrOutsideAccount) {
		return integrations.ErrOutsideAccount.Error()
	}
	if errors.Is(err, errTimestampOutsideWindow) {
		return "the timestamp of the signature is too old or too new"
	}
	return "invalid signature"
}

// replayWindow is how long a source remembers the bodies it has handled.
//
// Twenty-four hours covers the realistic replay: a delivery captured off the
// wire or out of a log is used quickly, and a window measured in days would keep
// a fingerprint per delivery for a cost that buys very little more. It is a
// window and not a permanent ledger for exactly that reason.
const replayWindow = 24 * time.Hour

// bodyFingerprint identifies a delivery body.
//
// A hash, not the body: this is stored per arrival, and keeping a second copy of
// every payload here would double the retention footprint the retention window
// exists to bound.
func bodyFingerprint(body []byte) []byte {
	sum := sha256.Sum256(body)
	return sum[:]
}

// deliveryFingerprint identifies a delivery by the id it arrived under and its
// body, for a source whose delivery id tells two events with one body apart. The
// id is a line of its own, so that no id and body pair reads as another.
func deliveryFingerprint(deliveryID string, body []byte) []byte {
	return bodyFingerprint(append([]byte(deliveryID+"\n"), body...))
}

// recordAccepted counts an inbound request that got through, best-effort on the
// same reasoning as recordSourceRejection: the delivery is already accepted, and
// a counter that failed to increment must not change that.
func (s *Service) recordAccepted(ctx context.Context, sourceID string) {
	if err := s.repo.RecordAccepted(ctx, sourceID); err != nil {
		s.logger.Error(ctx, "failed to count accepted delivery",
			logging.Field{Key: "source_id", Value: sourceID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// recordDuplicate writes the row for a repeat arrival and, for the triggers that
// asked not to dedupe, queues it as if it were fresh.
//
// The repeat becomes its own delivery pointing at the original rather than an
// edit of it: the original's outcome is history and must not be rewritten by a
// retry that arrived days later.
//
// The payload is captured only when it may say something the original does not.
// A redelivery repeats what is already stored, and storing it again would
// multiply retention cost by however many times a provider retries. An arrival
// that carries an id this source has already handled with different content is
// the other case, and so is one whose original is no longer stored in full for
// the two to be compared. In both, this body is the only copy there is: a
// person replaying this row is how that event still gets to run.
func (s *Service) recordDuplicate(ctx context.Context, src WebhookSource, adapter SourceAdapter, original, attempted *Delivery, body []byte, r repeat) (IngestResult, error) {
	reminder, err := s.remindsOfAlert(ctx, adapter, original, attempted.EventType)
	if err != nil {
		return IngestResult{}, err
	}
	if reminder {
		r.reason = "the sender says again that the alert still fires"
	}
	dup := &Delivery{
		ID:                 uuid.NewString(),
		TenantID:           src.TenantID,
		SourceID:           src.ID,
		Kind:               KindWebhook,
		ProviderDeliveryID: attempted.ProviderDeliveryID,
		EventType:          attempted.EventType,
		Status:             StatusDuplicate,
		Reason:             &r.reason,
		RedeliveryOf:       &original.ID,
		// A repeat names who the original named. The sender is not looked up again.
		Sender: original.Sender,
	}
	if r.keepBody {
		dup.Payload = attempted.Payload
		dup.PayloadExcerpt = attempted.PayloadExcerpt
		dup.PayloadBytes = attempted.PayloadBytes
	}

	// Whether a repeat is suppressed or re-run is a per-trigger decision, and
	// dedupe_enabled is where a tenant makes it. The unique index stays as the
	// storage-level guarantee (one original per provider delivery id); it cannot
	// express a per-trigger choice, and this is the level that can.
	//
	// A trigger with dedupe on records nothing here: the duplicate delivery row
	// is the acknowledgement, and adding a per-trigger row saying "did nothing"
	// to every trigger on a noisy source is noise, not audit.
	//
	// The reminder of an alert is also news for a trigger that follows the alert
	// and still works on it.
	plan, err := s.prepareFanOut(ctx, src, adapter, arrival{
		deliveryID: dup.ID, providerDeliveryID: dup.ProviderDeliveryID, eventType: dup.EventType, body: body, sender: dup.Sender,
		reminder: reminder,
	}, func(t Trigger) bool { return !t.DedupeEnabled || (reminder && t.followsAlerts()) })
	if err != nil {
		return IngestResult{}, err
	}
	dup.Sender = plan.sender
	_, queued, err := s.storeDelivery(ctx, dup, plan)
	if err != nil {
		return IngestResult{}, fmt.Errorf("store duplicate delivery: %w", err)
	}

	s.logger.Info(ctx, "duplicate webhook delivery recorded",
		logging.Field{Key: "source_id", Value: src.ID},
		logging.Field{Key: "delivery_id", Value: dup.ID},
		logging.Field{Key: "redelivery_of", Value: original.ID},
		logging.Field{Key: "reason", Value: r.reason},
	)
	s.captureOrigin(ctx, dup, plan, queued)

	return IngestResult{Outcome: IngestDuplicate}, nil
}

// arrival is one webhook delivery as fan-out sees it.
type arrival struct {
	deliveryID         string // the keelgate delivery row
	providerDeliveryID string
	eventType          string
	body               []byte
	// truncated marks a stored body cut at maxPayloadBytes; it resolves no delivery fields.
	truncated bool
	// replay marks a stored delivery a person sent again. It gets a run of its own.
	replay bool
	// reminder marks a repeat which says that an alert still fires. A trigger that
	// drops repeats hears it only while it works on the alert.
	reminder bool
	// sender is who the delivery row names, nil when it names nobody.
	sender *DeliverySender
}

// fanOutPlan is what one arrival does to the triggers that hear it, worked out
// before anything is stored.
type fanOutPlan struct {
	// filtered are the outcomes of the triggers that declined the delivery.
	filtered []*DeliveryRun
	// matched are the fires to admit.
	matched []triggerMatch
	// sender is what the delivery row records, nil when it names nobody.
	sender *DeliverySender
	// origin is where the delivery's feedback goes, nil for none.
	origin *deliveryFeedback
	// ticket is the issue or pull request the delivery is about, nil for none.
	ticket *integrations.Ticket
}

// triggerMatch is a trigger that fires and the fields of its fire.
type triggerMatch struct {
	trigger Trigger
	fields  map[string]string
}

// prepareFanOut matches a delivery against the source's triggers and builds
// each match's fields. It stores nothing: it asks identity about the sender and
// the link keys, and those calls must not hold a transaction.
//
// considers narrows which triggers this delivery is even offered to (nil means
// all of them). It is applied before matching so that a trigger excluded here
// records nothing at all, rather than a 'filtered' row it never had a say in.
func (s *Service) prepareFanOut(
	ctx context.Context,
	src WebhookSource,
	adapter SourceAdapter,
	a arrival,
	considers func(Trigger) bool,
) (fanOutPlan, error) {
	deliveryID, eventType := a.deliveryID, a.eventType
	plan := fanOutPlan{sender: a.sender}
	var doc any
	if !a.truncated {
		doc = decodeBody(a.body)
	}
	meta := map[string]string{metaEventType: eventType, metaDeliveryID: a.providerDeliveryID, metaSource: src.Name}
	sender, hasSender := identifySender(adapter, eventType, doc)
	plan.origin = s.feedback.originOf(src, eventType, doc)
	plan.ticket = ticketOf(adapter, eventType, doc)
	alert := followed(adapter, doc, a.replay)
	doc, readable := triggerDocument(adapter, eventType, doc)
	if !readable {
		// A chat payload keelgate cannot read must never start or join a run.
		return plan, nil
	}

	addEventSummary(meta, adapter, eventType, doc)

	triggers, err := s.listeners(ctx, src, a, alert, considers)
	if err != nil {
		return fanOutPlan{}, err
	}

	// Two reasons a listening trigger does not fire, and an admin needs to tell
	// them apart because the fixes differ:
	//
	//   filtered:  this trigger wanted this event type, but its sender
	//               restriction or its match_condition excluded this
	//               particular event. Recorded per trigger with the cause:
	//               the fix is a trigger setting.
	//   unmatched: no trigger wanted this event type at all. Not recorded per
	//               trigger (there is nobody to attribute it to) and not a
	//               filter decision, so it does not multiply rows on a noisy
	//               source. The fix is a missing trigger.
	for _, t := range triggers {
		if !senderAllowed(t.SenderRestriction, sender, hasSender) {
			plan.filtered = append(plan.filtered, &DeliveryRun{
				TenantID: src.TenantID, DeliveryID: deliveryID,
				TriggerID: t.ID, TriggerName: t.Name,
				Status: RunStatusFiltered,
				Error:  new(senderExclusion(t.SenderRestriction, sender, hasSender)),
			})
			continue
		}
		fields := triggerFields(t, doc, meta)
		matches := matchesCondition(t.MatchCondition, fields) && matchesContains(t.MatchContains, fields)
		var known bool
		if alert.over(t) {
			if known, err = s.repo.AlertKnown(ctx, t.ID, alertKey(alert.alert.Key)); err != nil {
				return fanOutPlan{}, err
			}
			// Many tools leave fields out of a recovery. One of an alert the trigger took is always heard.
			matches = matches || known
		}
		if !matches {
			plan.filtered = append(plan.filtered, &DeliveryRun{
				TenantID: src.TenantID, DeliveryID: deliveryID,
				TriggerID: t.ID, TriggerName: t.Name,
				Status: RunStatusFiltered,
				Error:  new("event excluded by the trigger's match condition"),
			})
			continue
		}
		if alert.over(t) && t.AlertOver == AlertOverIgnore {
			plan.filtered = append(plan.filtered, refusedOutcome(t, deliveryID, RunStatusAlertOver, reasonAlertIgnored))
			continue
		}
		alert.addTo(fields, t, known)
		plan.matched = append(plan.matched, triggerMatch{trigger: t, fields: fields})
	}
	if len(plan.matched) > 0 {
		fields := make([]map[string]string, len(plan.matched))
		for i, m := range plan.matched {
			fields[i] = m.fields
		}
		plan.sender = s.addMatchedContext(ctx, src, deliveryID, a.sender, adapter, eventType, doc, fields)
	}
	return plan, nil
}

// storeDelivery stores a webhook delivery and what its fan-out does, in one
// transaction. inserted is false, and nothing is stored, when the delivery was
// already there. queued counts the fires waiting for a run.
func (s *Service) storeDelivery(ctx context.Context, d *Delivery, plan fanOutPlan) (inserted bool, queued int, err error) {
	err = s.repo.InTransaction(ctx, func(ctx context.Context) error {
		var insertErr error
		if inserted, insertErr = s.repo.InsertDelivery(ctx, d); insertErr != nil || !inserted {
			return insertErr
		}
		s.recordTicket(ctx, d, plan.ticket)
		s.outcomes.deriveLast(ctx, func(ctx context.Context) { queued = s.storeFanOut(ctx, d.ID, plan) })
		return nil
	})
	return inserted, queued, err
}

// storeFanOut records the outcome of every trigger that declined and admits the
// others. Each match goes through admission rather than starting here: the run
// begins when the worker claims it, so a fire the platform acknowledged
// survives a restart instead of vanishing between the two.
//
// A write that fails outside a savepoint aborts the transaction, so its commit
// fails and the whole delivery is refused.
func (s *Service) storeFanOut(ctx context.Context, deliveryID string, plan fanOutPlan) (queued int) {
	// Insert without deriving: the summary is computed once, below, after the
	// whole fan-out is written. Taking the first success as the whole answer
	// cannot express "started two runs, denied by a third" (ADR Decision 3).
	for _, dr := range plan.filtered {
		s.outcomes.insert(ctx, dr)
	}
	for _, m := range plan.matched {
		if s.fireInSavepoint(ctx, m.trigger, deliveryID, func(ctx context.Context) (bool, error) {
			return s.admit(ctx, m.trigger, deliveryID, m.fields)
		}) {
			queued++
		}
	}
	if queued == 0 {
		// Nothing will start, so the outcome is already final.
		s.outcomes.derive(ctx, deliveryID)
	}
	return queued
}

// fireInSavepoint runs one trigger's fire in a savepoint of its own, so that a
// failure costs that trigger a dropped outcome and leaves the rest of the
// fan-out to commit. It reports whether a fire was queued.
func (s *Service) fireInSavepoint(ctx context.Context, t Trigger, deliveryID string, fire func(context.Context) (bool, error)) bool {
	var queued bool
	err := s.repo.InSavepoint(ctx, func(ctx context.Context) (err error) {
		queued, err = fire(ctx)
		return err
	})
	if err != nil {
		s.outcomes.insert(ctx, &DeliveryRun{
			TenantID: t.TenantID, DeliveryID: deliveryID,
			TriggerID: t.ID, TriggerName: t.Name,
			Status: RunStatusDropped, Error: new(err.Error()),
		})
		return false
	}
	return queued
}

// captureOrigin stores the feedback origin of a delivery that queued a fire.
// Best effort, after the delivery committed.
func (s *Service) captureOrigin(ctx context.Context, d *Delivery, plan fanOutPlan, queued int) {
	if queued > 0 {
		s.feedback.capture(ctx, d.TenantID, d.ID, plan.origin)
	}
}

// addMatchedContext puts the sender and the source links of a delivery a
// trigger matched into each matched trigger's fields, and returns the sender
// the delivery row records. Identity is asked only about a matched delivery.
func (s *Service) addMatchedContext(ctx context.Context, src WebhookSource, deliveryID string, sender *DeliverySender,
	adapter SourceAdapter, eventType string, doc any, fields []map[string]string) *DeliverySender {
	who, stored := s.attributeSender(ctx, src, deliveryID, sender)
	if who != nil {
		for _, f := range fields {
			addSenderFields(f, src.Provider, *who)
		}
	}
	if links := encodeJSON(s.deliveryLinks(ctx, src, adapter, eventType, doc)); links != "" {
		for _, f := range fields {
			f[metaSourceLinks] = links
		}
	}
	if refs := encodeJSON(deliveryReferences(adapter, eventType, doc)); refs != "" {
		for _, f := range fields {
			f[metaSourceRefs] = refs
		}
	}
	return stored
}

// listeners returns the triggers of a source that an arrival is offered to. One
// that drops repeats is offered a reminder only while it works on the alert.
func (s *Service) listeners(ctx context.Context, src WebhookSource, a arrival, alert alertFollower, considers func(Trigger) bool) ([]Trigger, error) {
	triggers, err := s.repo.ListMatchableTriggersForSource(ctx, src.ID)
	if err != nil {
		return nil, fmt.Errorf("list triggers: %w", err)
	}
	triggers = listening(triggers, a.eventType, a.replay, considers)
	if !a.reminder {
		return triggers, nil
	}
	var out []Trigger
	for _, t := range triggers {
		ongoing := !t.DedupeEnabled
		if !ongoing {
			if ongoing, err = s.repo.AlertOngoing(ctx, t.ID, alertKey(alert.alert.Key)); err != nil {
				return nil, err
			}
		}
		if ongoing {
			out = append(out, t)
		}
	}
	return out, nil
}

// listening keeps the triggers a delivery is offered to: those that want its
// event type and that considers admits. A nil considers admits every trigger.
func listening(triggers []Trigger, eventType string, replay bool, considers func(Trigger) bool) []Trigger {
	var out []Trigger
	for _, t := range triggers {
		if t.hears(eventType, replay) && (considers == nil || considers(t)) {
			out = append(out, t)
		}
	}
	return out
}

// identifySender asks the adapter who caused the event, when its provider says.
func identifySender(adapter SourceAdapter, eventType string, doc any) (Sender, bool) {
	si, ok := adapter.(senderIdentifier)
	if !ok || doc == nil {
		return Sender{}, false
	}
	return si.Sender(eventType, doc)
}

// triggerDocument returns what triggers read of a payload: an alert source's
// payload with the alert document beside it, a chat source's chat document in
// its place, and any other payload as it is. ok is false when a chat adapter
// cannot map the payload, or maps it without the ids its triggers key on.
func triggerDocument(adapter SourceAdapter, eventType string, doc any) (any, bool) {
	if aa, ok := adapter.(alertAdapter); ok && doc != nil {
		return withAlert(aa, doc), true
	}
	ca, ok := adapter.(chatAdapter)
	if !ok {
		return doc, true
	}
	if doc == nil {
		return nil, false
	}
	event, ok := ca.ChatEvent(eventType, doc)
	if !ok {
		return nil, false
	}
	for _, key := range chatRequiredFields {
		if resolvePath(event, key) == "" {
			return nil, false
		}
	}
	return event, true
}

// chatRequiredFields are the chat document fields without which a payload is unreadable.
var chatRequiredFields = []string{"user.id", "conversation.id", "thread.id"}

// senderAllowed applies a trigger's sender restriction. Stored ids are already
// normalised. An event with no sender fails any restriction.
func senderAllowed(r *SenderRestriction, s Sender, ok bool) bool {
	if r.empty() {
		return true
	}
	if !ok {
		return false
	}
	return slices.Contains(r.IDs, s.ID) || slices.ContainsFunc(s.Roles, func(role string) bool {
		return role != "" && slices.Contains(r.Roles, role)
	})
}

// senderExclusion says why senderAllowed refused. A provider names a role only on
// some events (GitHub for the author of the item), so an owner who labels another
// person's issue has none here. That is no refusal of the owner's role.
func senderExclusion(r *SenderRestriction, s Sender, ok bool) string {
	const reason = "event excluded by the trigger's sender restriction"
	if !ok || r.empty() || len(r.Roles) == 0 || len(s.Roles) > 0 {
		return reason
	}
	return reason + ": the event does not say the role of its sender, only of the author of an item. List the sender to allow it"
}

// overLimit reports whether the limit of a ticket or of a factory held a run or a message back.
func overLimit(err error) bool {
	return errors.Is(err, agentsclient.ErrTicketLimit) || errors.Is(err, agentsclient.ErrFactoryLimit)
}

// runStatusForDispatchError maps a dispatch failure to the per-trigger outcome
// that names its cause. A policy denial is not a failure — the trigger is
// working, its grant is not — and an admin fixing "denied" reaches for the grant
// rather than the agent.
func runStatusForDispatchError(err error) string {
	if errors.Is(err, agentsclient.ErrForbidden) {
		return RunStatusDenied
	}
	if overLimit(err) {
		return RunStatusOverLimit
	}
	return RunStatusFailed
}

// countsTowardAutoPause reports whether a dispatch failure says something about
// this trigger, as opposed to something about the platform underneath it.
//
// Auto-pause is a statement that a trigger is broken, and undoing it costs a
// human a manual re-enable, so only a failure intrinsic to the trigger counts:
// a genuine authorization denial (a revoked grant, past the grant-propagation
// retry), or the agent type it binds having been deleted. Retrying either is
// futile and the failure is the trigger's own, so pausing stops the noise.
//
// A ticket at its limit says nothing about the trigger: its next fire can be
// for another ticket. The limit of a factory is for its manager to raise.
//
// Everything else is a platform condition that pausing cannot fix, and is
// matched by exclusion rather than by name: keelgate-agents unreachable (a raw
// transport error) or erroring (5xx), a dispatch that timed out, shutdown
// canceling the call, or a token the identity service could not mint. Each of
// those fails every trigger in the tenant at once, so counting them would pause
// the whole estate during a blip and leave someone re-enabling each one by
// hand. An allowlist rather than a blocklist because the platform faults have
// no common sentinel (a connection refused is an arbitrary net error), and the
// harm worth avoiding is the wrongful mass-pause: an unrecognized error stays
// visible as a failed delivery without moving the trigger toward disabled.
func countsTowardAutoPause(err error) bool {
	return errors.Is(err, agentsclient.ErrForbidden) ||
		errors.Is(err, ErrMessageRefused) ||
		errors.Is(err, agentsclient.ErrAgentTypeNotFound)
}

// runPrincipal resolves whose identity a trigger's run executes under.
//
// Webhook triggers inherit their source's principal: a source owns the grant,
// and every trigger hanging off it acts as that source. Scheduled and manual
// triggers own a principal each, because there is no source to inherit from.
//
// Getting this wrong is not a small bug — it would start a run under the wrong
// identity, which is the one thing the trigger model exists to make verifiable.
func (s *Service) runPrincipal(ctx context.Context, t Trigger) (principalID, displayName string, err error) {
	if t.Kind != KindWebhook {
		if t.PrincipalID == "" {
			return "", "", fmt.Errorf("trigger %s has no principal", t.ID)
		}
		return t.PrincipalID, "trigger:" + t.ID, nil
	}
	if t.SourceID == "" {
		return "", "", fmt.Errorf("webhook trigger %s has no source to inherit identity from", t.ID)
	}
	src, err := s.repo.GetSourceByID(ctx, t.SourceID)
	if err != nil {
		return "", "", fmt.Errorf("load source for trigger identity: %w", err)
	}
	return src.PrincipalID, "trigger-source:" + src.Name, nil
}

// startRunForTriggerWithFields renders the prompt and starts a run under the
// trigger's resolved identity, telling keelgate-agents which trigger and delivery
// the run came from.
//
// The backlink is set in startRunAs, the only place a run is started from a trigger.
// Without it the run's created_by is the trigger's SERVICE principal and nothing
// more, so a person opening the run cannot tell what caused it — the forward
// link (delivery → run) existed, and the reverse did not.
func (s *Service) startRunForTriggerWithFields(ctx context.Context, t Trigger, deliveryID string, fields map[string]string) (string, error) {
	tok, err := s.triggerToken(ctx, t)
	if err != nil {
		return "", err
	}
	return s.startRunAs(ctx, t, tok, t.AgentTypeID, renderPrompt(t, fields), deliveryID, chainOf(fields), linksFromFields(fields), eventFromFields(fields), senderFromFields(fields))
}

// triggerToken mints the SERVICE token a trigger's runs, messages and decision
// calls travel under.
func (s *Service) triggerToken(ctx context.Context, t Trigger) (string, error) {
	principalID, displayName, err := s.runPrincipal(ctx, t)
	if err != nil {
		return "", err
	}
	// A mint call can fail for a moment (an identity restart, a timeout) without
	// the trigger having done anything wrong, so retry it within the budget.
	// A refusal, an unexpected status and an empty token are answers from
	// identity, not transient failures, and are not retried.
	var tok string
	var mintErr error
	err = retryWhileGrantPropagates(ctx,
		func(err error) bool {
			return ctx.Err() == nil &&
				!errors.Is(err, identityclient.ErrMintForbidden) &&
				!errors.Is(err, identityclient.ErrUnexpectedStatus) &&
				!errors.Is(err, identityclient.ErrMissingToken)
		},
		func(backoff time.Duration) {
			s.logger.Debug(ctx, "token mint failed, retrying",
				logging.Field{Key: "trigger_id", Value: t.ID},
				logging.Field{Key: "backoff", Value: backoff.String()},
			)
		},
		func() error {
			tok, mintErr = s.minter.MintServiceToken(ctx, t.TenantID, principalID, displayName, sourceTokenTTL)
			return mintErr
		})
	if err != nil {
		// A cancel during backoff returns the context error; the outcome should
		// still show the mint error that was being retried.
		if mintErr != nil {
			err = mintErr
		}
		return "", fmt.Errorf("mint trigger token: %w", err)
	}
	return tok, nil
}

// startRunAs starts a run of agentTypeID under tok, attributed to the trigger,
// the delivery and the event chain. sender is recorded on the run and changes
// nothing about tok.
func (s *Service) startRunAs(ctx context.Context, t Trigger, tok, agentTypeID, prompt, deliveryID string, chain eventChain, links runLinks, event *agentsclient.RunEventSummary, sender *agentsclient.RunSender) (string, error) {
	req := agentsclient.StartRunRequest{
		AgentTypeID:    agentTypeID,
		InitialMessage: prompt,
		// The name travels with the ids: keelgate-agents does not read the triggers
		// database, and a run that outlives its trigger still has to render as
		// something a person recognizes.
		TriggerID:   t.ID,
		TriggerName: t.Name,
		TriggerKind: t.Kind,
		DeliveryID:  deliveryID,

		TriggerIdleTimeoutSecs: t.IdleTimeoutSecs(),
		CausedBy:               chain.causedBy,
		ChainDepth:             chain.depth,
		LinkRunID:              chain.linkRun,
		LinkRunAgent:           chain.linkAgent,
		Sources:                links.sources,
		References:             links.references,
		Event:                  event,
		Sender:                 senderOf(t, sender),
		CheckFirst:             t.checkFirst(),
	}

	var run agentsclient.StartRunResponse
	err := s.retryYoungGrant(ctx, t, agentsclient.ErrForbidden, func() error {
		var startErr error
		run, startErr = s.agents.StartRun(ctx, tok, req)
		return startErr
	})
	if err != nil {
		return "", fmt.Errorf("start run: %w", err)
	}
	return run.ID, nil
}

// retryYoungGrant runs call, retrying a refusal while the trigger is young
// enough for it to be grant propagation.
//
// A trigger's grant is minted when the trigger is created, and is not visible
// to keelgate-agents or the inference gateway until their next OPA bundle poll. A
// trigger fired within that window is refused for a reason that is nothing to
// do with the fire: the grant exists, it is merely young.
//
// Retry only while that explanation is available. Once the trigger is older
// than the propagation window, a refusal is a real denial (a revoked grant, a
// delegated agent type) and retrying would delay an honest failure and hold a
// queue slot for the whole budget.
func (s *Service) retryYoungGrant(ctx context.Context, t Trigger, refusal error, call func() error) error {
	// A routing update can replace the grant, so its age runs from the later write.
	minted := t.CreatedAt
	if t.UpdatedAt.After(minted) {
		minted = t.UpdatedAt
	}
	young := time.Since(minted) < grantPropagationWindow
	return retryWhileGrantPropagates(ctx,
		func(err error) bool { return young && errors.Is(err, refusal) },
		func(backoff time.Duration) {
			s.logger.Debug(ctx, "call refused, retrying while the grant propagates",
				logging.Field{Key: "trigger_id", Value: t.ID},
				logging.Field{Key: "backoff", Value: backoff.String()},
			)
		},
		call)
}

// retryWhileGrantPropagates runs call, retrying with exponential backoff while
// retryable classifies its error as grant-propagation lag and the budget
// allows. Both trigger creation (resolving the agent type under a just-minted
// grant) and dispatch (starting a run under one) hit the same window; the
// backoff arithmetic lives once so a fix to it cannot land in one path and
// miss the other.
//
// Returns the last error unwrapped — including ctx.Err() when canceled
// mid-backoff — so each caller adds its own context.
func retryWhileGrantPropagates(ctx context.Context, retryable func(error) bool, onRetry func(time.Duration), call func() error) error {
	backoff := agentTypeRetryInitialBackoff
	deadline := time.Now().Add(agentTypeRetryBudget)
	for {
		err := call()
		if err == nil {
			return nil
		}
		if !retryable(err) || time.Now().Add(backoff).After(deadline) {
			return err
		}
		if onRetry != nil {
			onRetry(backoff)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}

// Retry budget for reaching keelgate-agents under a just-created grant, used both
// when resolving the agent type at create and when starting the first run.
//
// The budget is sized against keelgate-agents' OPA bundle poll interval
// (policy.bundlePollIntervalSecs in backend/cmd/keelgate-agents/config/base.yaml,
// currently 3s): it must comfortably exceed one poll, or a create request
// returns "not found in this tenant" for a grant that is merely young. Raising
// that interval without raising this budget breaks trigger creation.
const (
	agentTypeRetryInitialBackoff = 250 * time.Millisecond
	agentTypeRetryBudget         = 6 * time.Second

	// How long after a trigger is created a run-start refusal is still
	// attributable to grant propagation rather than to policy. Deliberately
	// wider than the retry budget: a fire queued behind others can reach
	// dispatch well after the trigger was written.
	grantPropagationWindow = 60 * time.Second
)

func (s *Service) recordFailure(ctx context.Context, deliveryID, msg string) {
	if err := s.repo.UpdateDeliveryOutcome(ctx, deliveryID, StatusFailed, nil, nil, &msg); err != nil {
		s.logger.Error(ctx, "failed to record failed delivery",
			logging.Field{Key: "delivery_id", Value: deliveryID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}
