package triggers

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// Verification methods a generic source can use.
const (
	genericBearer           = "bearer"
	genericHMACSHA256       = "hmac_sha256"
	genericStandardWebhooks = "standard_webhooks"
)

// Signature encodings an hmac_sha256 source can use.
const (
	encodingHex    = "hex"
	encodingBase64 = "base64"
)

// genericEventTypeDefault is the event type of every delivery on a source with no event_type config.
const genericEventTypeDefault = "webhook"

// maxGenericPrefixBytes bounds the signature prefix an hmac_sha256 source strips.
const maxGenericPrefixBytes = 32

// maxEventIDBytes bounds the id a sender may give an event. The id is stored on
// the delivery row and read back through its unique index, whose entries
// Postgres caps at 2704 bytes, so the bound sits far below that: a longer id is
// refused rather than failing the insert and losing the delivery.
const maxEventIDBytes = 256

// headerNamePattern is the RFC 9110 token grammar an HTTP header name follows.
var headerNamePattern = regexp.MustCompile("^[!#$%&'*+\\-.^_`|~0-9A-Za-z]+$")

// genericConfig is the config a generic source stores in WebhookSource.Config.
type genericConfig struct {
	Verification *genericVerification `json:"verification"`
	EventType    *genericEventType    `json:"event_type"`
	EventID      *genericEventID      `json:"event_id"`
	Attribution  *genericAttribution  `json:"attribution"`
}

// genericAttribution holds the templates a run's source links and event summary
// are rendered from.
type genericAttribution struct {
	Links  []genericLink     `json:"links"`
	Actor  *genericActor     `json:"actor"`
	Object *genericObject    `json:"object"`
	Verbs  map[string]string `json:"verbs"`
}

type genericLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type genericActor struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type genericObject struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type genericVerification struct {
	Method   string `json:"method"`
	Header   string `json:"header"`
	Prefix   string `json:"prefix"`
	Encoding string `json:"encoding"`
}

type genericEventType struct {
	Header string `json:"header"`
	Path   string `json:"path"`
}

// genericEventID is where the sender puts the id that names an event: a field
// of the body, such as `id` or `event.id`, or a header, such as `X-Webhook-Id`.
// With it, a delivery whose id was already handled is a repeat however late it
// comes, and another id is another event.
type genericEventID struct {
	Header string `json:"header"`
	Path   string `json:"path"`
}

// genericAdapter is the provider for systems keelgate has no built-in adapter for.
// The registered value has no config and refuses every delivery.
type genericAdapter struct {
	cfg genericConfig
	// now is the clock for the Standard Webhooks window; nil means time.Now.
	now func() time.Time
}

// genericSuppliedAdapter is a generic adapter whose method accepts a secret the
// admin supplies. A bearer source is a plain genericAdapter.
type genericSuppliedAdapter struct {
	*genericAdapter
}

func (a *genericAdapter) Provider() string { return ProviderGeneric }

// ValidateConfig refuses a config the adapter cannot run with.
func (a *genericAdapter) ValidateConfig(config map[string]any) error {
	_, err := parseGenericConfig(config)
	return err
}

// ForSource returns the adapter for one source's config.
func (a *genericAdapter) ForSource(config map[string]any) (SourceAdapter, error) {
	cfg, err := parseGenericConfig(config)
	if err != nil {
		return nil, err
	}
	configured := &genericAdapter{cfg: cfg, now: a.now}
	if cfg.Verification.Method == genericBearer {
		return configured, nil
	}
	return &genericSuppliedAdapter{configured}, nil
}

// parseGenericConfig decodes a stored config strictly and fills its defaults.
func parseGenericConfig(config map[string]any) (genericConfig, error) {
	var cfg genericConfig
	raw, err := json.Marshal(config)
	if err != nil {
		return cfg, fmt.Errorf("%w: config: %w", ErrValidation, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%w: config: %w", ErrValidation, err)
	}
	if err := checkGenericKeys(config); err != nil {
		return cfg, err
	}
	if err := validateGenericVerification(cfg.Verification); err != nil {
		return cfg, err
	}
	if err := validateGenericEventType(cfg.EventType, cfg.Verification.Header); err != nil {
		return cfg, err
	}
	if err := validateGenericEventID(cfg.EventID, cfg.Verification); err != nil {
		return cfg, err
	}
	if err := validateGenericAttribution(cfg.Attribution); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// genericKeys are the exact keys each config object takes, by its path. The JSON
// decoder matches keys without case, and the stored config must read as it runs.
// An object with no entry, such as attribution.verbs, takes any key.
var genericKeys = map[string][]string{
	"":                   {"verification", "event_type", "event_id", "attribution"},
	"verification":       {"method", "header", "prefix", "encoding"},
	"event_type":         {"header", "path"},
	"event_id":           {"header", "path"},
	"attribution":        {"links", "actor", "object", "verbs"},
	"attribution.links":  {"label", "url"},
	"attribution.actor":  {"name", "kind", "url"},
	"attribution.object": {"label", "url"},
}

// checkGenericKeys refuses a key that is not spelled exactly as genericKeys lists it.
func checkGenericKeys(config map[string]any) error {
	return checkKeysAt("", config)
}

// checkKeysAt checks one object's keys, then the objects nested in it and in its lists.
func checkKeysAt(path string, object map[string]any) error {
	allowed, ok := genericKeys[path]
	if !ok {
		return nil
	}
	for key, value := range object {
		child := strings.TrimPrefix(path+"."+key, ".")
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("%w: config.%s is not a known key", ErrValidation, child)
		}
		nested, _ := value.([]any)
		if m, ok := value.(map[string]any); ok {
			nested = []any{m}
		}
		for _, n := range nested {
			if m, ok := n.(map[string]any); ok {
				if err := checkKeysAt(child, m); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// attributionTemplate is one template in an attribution block, named for errors.
type attributionTemplate struct {
	field string
	tmpl  string
	url   bool
}

func validateGenericAttribution(a *genericAttribution) error {
	if a == nil {
		return nil
	}
	templates, err := linkTemplates(a.Links)
	if err != nil {
		return err
	}
	var name, label string
	if a.Actor != nil {
		if a.Actor.Kind != actorPerson && a.Actor.Kind != actorBot && a.Actor.Kind != actorSystem {
			return fmt.Errorf("%w: config.attribution.actor.kind must be %s, %s or %s", ErrValidation, actorPerson, actorBot, actorSystem)
		}
		name = a.Actor.Name
		templates = append(templates, attributionTemplate{"actor.name", a.Actor.Name, false}, attributionTemplate{"actor.url", a.Actor.URL, true})
	}
	if a.Object != nil {
		label = a.Object.Label
		templates = append(templates, attributionTemplate{"object.label", a.Object.Label, false}, attributionTemplate{"object.url", a.Object.URL, true})
	}
	if (strings.TrimSpace(name) == "") != (strings.TrimSpace(label) == "") {
		return fmt.Errorf("%w: config.attribution.actor.name and object.label must be set together", ErrValidation)
	}
	for _, t := range templates {
		if err := t.validate(); err != nil {
			return err
		}
	}
	for eventType, verb := range a.Verbs {
		if utf8.RuneCountInString(eventType) > agentsclient.MaxEventSummaryStringRunes || utf8.RuneCountInString(verb) > agentsclient.MaxEventSummaryStringRunes {
			return fmt.Errorf("%w: config.attribution.verbs entries must be at most %d characters", ErrValidation, agentsclient.MaxEventSummaryStringRunes)
		}
	}
	return nil
}

// linkTemplates checks the link count and that each link has a label and a url.
func linkTemplates(links []genericLink) ([]attributionTemplate, error) {
	if len(links) > agentsclient.MaxRunSourcesPerRequest {
		return nil, fmt.Errorf("%w: config.attribution.links takes at most %d links", ErrValidation, agentsclient.MaxRunSourcesPerRequest)
	}
	var templates []attributionTemplate
	for i, l := range links {
		if strings.TrimSpace(l.Label) == "" || strings.TrimSpace(l.URL) == "" {
			return nil, fmt.Errorf("%w: config.attribution.links[%d] needs a label and a url", ErrValidation, i)
		}
		templates = append(templates,
			attributionTemplate{fmt.Sprintf("links[%d].label", i), l.Label, false},
			attributionTemplate{fmt.Sprintf("links[%d].url", i), l.URL, true})
	}
	return templates, nil
}

// validate refuses a template over its limit or with a placeholder that is not
// a {{ path }} in the field key grammar.
func (t attributionTemplate) validate() error {
	if t.url && len(t.tmpl) > agentsclient.MaxRunSourceURLBytes {
		return fmt.Errorf("%w: config.attribution.%s must be at most %d bytes", ErrValidation, t.field, agentsclient.MaxRunSourceURLBytes)
	}
	if !t.url && utf8.RuneCountInString(t.tmpl) > agentsclient.MaxEventSummaryStringRunes {
		return fmt.Errorf("%w: config.attribution.%s must be at most %d characters", ErrValidation, t.field, agentsclient.MaxEventSummaryStringRunes)
	}
	for _, k := range placeholderKeys(t.tmpl) {
		if !fieldKeyPattern.MatchString(k) {
			return fmt.Errorf("%w: config.attribution.%s: %q is not a dotted field path", ErrValidation, t.field, k)
		}
	}
	if strings.Contains(templateVarPattern.ReplaceAllString(t.tmpl, ""), "{{") {
		return fmt.Errorf("%w: config.attribution.%s has a placeholder that is not {{ path }}", ErrValidation, t.field)
	}
	return nil
}

// renderAttribution fills a template's placeholders from the payload without
// escaping. A path the payload does not contain renders empty.
func renderAttribution(tmpl string, doc any) string {
	out := templateVarPattern.ReplaceAllStringFunc(tmpl, func(match string) string {
		return resolvePath(doc, templateVarPattern.FindStringSubmatch(match)[1])
	})
	return strings.TrimSpace(cleanText(out))
}

// reservedEventTypeHeaders carry credentials or signatures and must not become a stored event type.
var reservedEventTypeHeaders = []string{"Authorization", "Webhook-Id", "Webhook-Timestamp", "Webhook-Signature"}

func validateGenericVerification(v *genericVerification) error {
	if v == nil {
		return fmt.Errorf("%w: config.verification is required", ErrValidation)
	}
	switch v.Method {
	case genericBearer, genericStandardWebhooks:
		if v.Header != "" || v.Prefix != "" || v.Encoding != "" {
			return fmt.Errorf("%w: config.verification.header, prefix and encoding apply only to %s", ErrValidation, genericHMACSHA256)
		}
		return nil
	case genericHMACSHA256:
	default:
		return fmt.Errorf("%w: config.verification.method must be one of %s, %s or %s",
			ErrValidation, genericBearer, genericHMACSHA256, genericStandardWebhooks)
	}
	if !headerNamePattern.MatchString(v.Header) {
		return fmt.Errorf("%w: config.verification.header must be an HTTP header name", ErrValidation)
	}
	if len(v.Prefix) > maxGenericPrefixBytes {
		return fmt.Errorf("%w: config.verification.prefix must be at most %d bytes", ErrValidation, maxGenericPrefixBytes)
	}
	switch v.Encoding {
	case "":
		v.Encoding = encodingHex
	case encodingHex, encodingBase64:
	default:
		return fmt.Errorf("%w: config.verification.encoding must be %s or %s", ErrValidation, encodingHex, encodingBase64)
	}
	return nil
}

func validateGenericEventType(e *genericEventType, signatureHeader string) error {
	if e == nil {
		return nil
	}
	return validateGenericLocation("event_type", e.Header, e.Path, signatureHeader)
}

// validateGenericEventID checks where a source says the id of an event sits.
// Standard Webhooks already names each event by its signed webhook-id, so an
// event_id beside it could only weaken that: an unsigned header would let a
// captured delivery come back under an id of the sender's choosing.
func validateGenericEventID(id *genericEventID, v *genericVerification) error {
	if id == nil {
		return nil
	}
	if v.Method == genericStandardWebhooks {
		return fmt.Errorf("%w: config.event_id does not apply to %s, which already names each event by its signed webhook-id", ErrValidation, genericStandardWebhooks)
	}
	return validateGenericLocation("event_id", id.Header, id.Path, v.Header)
}

// validateGenericLocation checks a setting that reads one value out of a
// delivery, from a header or from a dotted path in the body. field is the config
// key it came from, so the error names the setting that is wrong.
func validateGenericLocation(field, header, path, signatureHeader string) error {
	reserved := append(slices.Clone(reservedEventTypeHeaders), http.CanonicalHeaderKey(signatureHeader))
	switch {
	case header != "" && slices.Contains(reserved, http.CanonicalHeaderKey(header)):
		return fmt.Errorf("%w: config.%s.header must not name a credential or signature header", ErrValidation, field)
	case (header == "") == (path == ""):
		return fmt.Errorf("%w: config.%s needs exactly one of header or path", ErrValidation, field)
	case header != "" && !headerNamePattern.MatchString(header):
		return fmt.Errorf("%w: config.%s.header must be an HTTP header name", ErrValidation, field)
	case path != "" && !fieldKeyPattern.MatchString(path):
		return fmt.Errorf("%w: config.%s.path must be a dotted field path", ErrValidation, field)
	}
	return nil
}

// Verify checks a delivery with the source's method. Every comparison is constant time.
func (a *genericAdapter) Verify(secret string, headers http.Header, body []byte) error {
	if a.cfg.Verification == nil {
		return ErrSignatureInvalid
	}
	switch a.cfg.Verification.Method {
	case genericBearer:
		return verifyBearer(secret, headers)
	case genericHMACSHA256:
		return a.verifyHMAC(secret, headers, body)
	case genericStandardWebhooks:
		return a.verifyStandardWebhooks(secret, headers, body)
	}
	return ErrSignatureInvalid
}

func verifyBearer(secret string, headers http.Header) error {
	token, ok := strings.CutPrefix(headers.Get("Authorization"), "Bearer ")
	if !ok || !hmac.Equal([]byte(token), []byte(secret)) {
		return ErrSignatureInvalid
	}
	return nil
}

func (a *genericAdapter) verifyHMAC(secret string, headers http.Header, body []byte) error {
	v := a.cfg.Verification
	encoded, ok := strings.CutPrefix(headers.Get(v.Header), v.Prefix)
	if !ok || encoded == "" {
		return ErrSignatureInvalid
	}
	var got []byte
	var err error
	if v.Encoding == encodingBase64 {
		got, err = base64.StdEncoding.DecodeString(encoded)
	} else {
		got, err = hex.DecodeString(encoded)
	}
	if err != nil {
		return ErrSignatureInvalid
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return ErrSignatureInvalid
	}
	return nil
}

// verifyStandardWebhooks checks the Standard Webhooks v1 signature over "{id}.{timestamp}.{body}".
func (a *genericAdapter) verifyStandardWebhooks(secret string, headers http.Header, body []byte) error {
	now := time.Now
	if a.now != nil {
		now = a.now
	}
	return integrations.VerifyStandardWebhooks(secret, headers, body, now())
}

// DeliveryID is what the event is known by: the configured event_id when the
// source has one, else the signed webhook-id under Standard Webhooks, else the
// hex SHA-256 of the body. An empty body has no id, and neither has an event
// that does not carry a usable one; both are refused.
func (a *genericAdapter) DeliveryID(headers http.Header, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if a.cfg.EventID != nil {
		if id := a.eventIDValue(headers, body); len(id) <= maxEventIDBytes {
			return id
		}
		return ""
	}
	if a.cfg.Verification.Method == genericStandardWebhooks {
		return headers.Get("webhook-id")
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// eventIDValue reads the configured id out of a delivery, trimmed and cleaned.
// Empty when the delivery does not carry it.
func (a *genericAdapter) eventIDValue(headers http.Header, body []byte) string {
	switch {
	case a.cfg.EventID == nil:
		return ""
	case a.cfg.EventID.Header != "":
		return cleanText(strings.TrimSpace(headers.Get(a.cfg.EventID.Header)))
	default:
		return cleanText(strings.TrimSpace(resolvePath(decodeBody(body), a.cfg.EventID.Path)))
	}
}

// eventIDField names where the source reads the id of an event, for a refusal
// that has to say what was missing. Empty when the source names no event.
func (a *genericAdapter) eventIDField() string {
	switch {
	case a.cfg.EventID == nil:
		return ""
	case a.cfg.EventID.Header != "":
		return fmt.Sprintf("header %q", a.cfg.EventID.Header)
	default:
		return fmt.Sprintf("field %q", a.cfg.EventID.Path)
	}
}

// MissingDeliveryIDReason says why a delivery carries no usable event id,
// naming the field or header the source reads it from. Empty when the source
// names no event, so the caller gives its own reason.
//
// The three cases are the three DeliveryID refuses, in the same order, so that
// the reason a source records and the refusal it records it for cannot disagree.
// An empty body is refused whatever names the event, as it was before a source
// could name one: it has no event type and no fields to match on.
func (a *genericAdapter) MissingDeliveryIDReason(headers http.Header, body []byte) string {
	field := a.eventIDField()
	if field == "" {
		return ""
	}
	switch id := a.eventIDValue(headers, body); {
	case len(body) == 0:
		return "the delivery has an empty body, so the event id in " + field + " was not read"
	case len(id) > maxEventIDBytes:
		return fmt.Sprintf("the event id in %s is longer than %d bytes", field, maxEventIDBytes)
	case id == "":
		return "missing event id: the delivery carries no " + field
	default:
		return ""
	}
}

// EventIDField names where the source reads the id of an event, such as `field
// "event.id"`. Empty when the source names no event.
func (a *genericAdapter) EventIDField() string { return a.eventIDField() }

// IDDistinguishesEvents reports whether the delivery id is part of what makes
// an event, so that two events may carry one body and differ by the id. The
// replay ledger then keys on the id and the body together; otherwise on the
// body alone, and a second event with the same bytes is a replay.
//
// The id qualifies when the sender signed it, or when nothing here signs the
// body for it to weaken: a bearer token authenticates the sender, so whoever
// holds a captured delivery holds the token as well. An id in a header is not
// covered by an HMAC signature, so there the ledger keeps keying on the body,
// as it does for GitHub.
func (a *genericAdapter) IDDistinguishesEvents() bool {
	switch {
	case a.cfg.Verification.Method == genericStandardWebhooks:
		return true
	case a.cfg.EventID == nil:
		return false
	case a.cfg.Verification.Method == genericBearer:
		return true
	default:
		return a.cfg.EventID.Path != ""
	}
}

// EventIDUnsigned reports that the source names its events by a value no
// signature covers. That is an id in a header on an HMAC source, and it is the
// only configuration where it is true: the signature is over the body alone, so
// the id is a thing anyone holding a signed delivery may write.
//
// The body therefore stands for the event there, as it does for GitHub, whose
// delivery id is in an unsigned header too. What differs is what a new id on a
// body already handled means. GitHub's id is the provider's and unique per
// delivery, so a different one is a rewritten one. Here the admin declared which
// header names the events, and a sender that repeats an alert word for word
// under a new id is doing what that declaration told it it could.
func (a *genericAdapter) EventIDUnsigned() bool {
	return a.cfg.EventID != nil && !a.IDDistinguishesEvents()
}

// bearerRepeatWindow covers a sender that tries again at once because it did
// not get the answer. Whoever holds a captured request holds the token too, so
// a longer window would protect nothing.
const bearerRepeatWindow = 30 * time.Second

// RepeatWindow is how long the same body counts as the same event, or 0 when
// the sender names its events. A signed body can be captured and sent again
// without the secret, so there it is the window of the replay defense. A source
// that says where the id of an event is names its events, so the window is 0
// however it is verified. What counts as a repeat then is the delivery id, held
// for good by the unique index on the delivery row.
func (a *genericAdapter) RepeatWindow() time.Duration {
	if a.cfg.EventID != nil {
		return 0
	}
	switch a.cfg.Verification.Method {
	case genericStandardWebhooks:
		return 0
	case genericBearer:
		return bearerRepeatWindow
	default:
		return replayWindow
	}
}

// EventType reads the configured header or payload path. A source with no
// event_type config gives every delivery the type "webhook".
func (a *genericAdapter) EventType(headers http.Header, body []byte) string {
	e := a.cfg.EventType
	switch {
	case e == nil:
		return genericEventTypeDefault
	case e.Header != "":
		return cleanText(headers.Get(e.Header))
	default:
		return cleanText(resolvePath(decodeBody(body), e.Path))
	}
}

// Schema is nil: a generic source has no declared events.
func (a *genericAdapter) Schema() []byte { return nil }

// CheckSuppliedSecret refuses a supplied secret the method cannot use.
func (a *genericSuppliedAdapter) CheckSuppliedSecret(secret string) error {
	if a.cfg.Verification.Method == genericStandardWebhooks {
		if _, err := integrations.StandardWebhooksKey(secret); err != nil {
			return fmt.Errorf("%w: signing_secret must be base64, with an optional %s prefix", ErrValidation, integrations.StandardWebhooksSecretPrefix)
		}
	}
	return nil
}

// GenerateSecret returns a new secret in the form the method expects.
func (a *genericSuppliedAdapter) GenerateSecret() (string, error) {
	if a.cfg.Verification.Method != genericStandardWebhooks {
		return generateSecret()
	}
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return integrations.StandardWebhooksSecretPrefix + base64.StdEncoding.EncodeToString(buf), nil
}
