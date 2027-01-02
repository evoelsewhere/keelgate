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
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// Verification methods a generic source can use.
const (
	genericBearer           = "bearer"
	genericBasic            = "basic"
	genericHMACSHA256       = "hmac_sha256"
	genericStandardWebhooks = "standard_webhooks"
	genericGoogleIDToken    = integrations.VerificationGoogleIDToken
)

// Google writes its issuer both with and without the scheme.
const (
	googleIssuer         = "https://accounts.google.com"
	googleKeysURL        = "https://www.googleapis.com/oauth2/v3/certs"
	serviceAccountSuffix = ".gserviceaccount.com"
)

// Signature encodings an hmac_sha256 source can use.
const (
	encodingHex    = "hex"
	encodingBase64 = "base64"
)

// genericEventTypeDefault is the event type of every delivery on a source with no event_type config.
const genericEventTypeDefault = "webhook"

// Bounds of the verification settings.
const (
	maxGenericPrefixBytes   = 32
	maxGenericUsernameBytes = 128
	maxSignedTextBytes      = 64
)

const authorizationHeader = "Authorization"

// The slots of a signed text.
const (
	timestampSlot = "{timestamp}"
	bodySlot      = "{body}"
)

const (
	// signedTimestampWindow is how far a signed time may be from now.
	signedTimestampWindow = 5 * time.Minute
	// firstMillisecondTimestamp separates Unix seconds from milliseconds: as
	// seconds it lies in the year 5138, as milliseconds in 1973.
	firstMillisecondTimestamp = 100_000_000_000
)

// errTimestampOutsideWindow is returned by Verify for a right signature over an
// old time. The sender gets the answer of a wrong one; the source keeps the reason.
var errTimestampOutsideWindow = fmt.Errorf("the signature is right, but its timestamp is more than %d minutes away: %w",
	int(signedTimestampWindow.Minutes()), ErrSignatureInvalid)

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
	Method string `json:"method"`
	// Header carries the signature of an hmac_sha256 source or the token of a
	// bearer source, where it defaults to Authorization.
	Header   string `json:"header"`
	Prefix   string `json:"prefix"`
	Encoding string `json:"encoding"`
	// Username is the user name of a basic source. The secret is its password.
	Username       string            `json:"username"`
	Timestamp      *genericTimestamp `json:"timestamp"`
	Audience       string            `json:"audience"`
	ServiceAccount string            `json:"service_account"`
}

// genericTimestamp is a time that an hmac_sha256 sender signs with the body. A
// delivery whose time is more than signedTimestampWindow away is refused.
type genericTimestamp struct {
	Header string `json:"header"`
	// SignedText is what the signature covers, with one {timestamp} and one {body}.
	SignedText string `json:"signed_text"`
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
// admin supplies. A bearer or basic source is a plain genericAdapter: whoever
// knows its secret can send, so keelgate makes a strong one.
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
	switch cfg.Verification.Method {
	case genericBearer, genericBasic, genericGoogleIDToken:
		return configured, nil
	}
	return &genericSuppliedAdapter{configured}, nil
}

func (a *genericAdapter) TokenTrust() (integrations.TokenTrust, bool) {
	v := a.cfg.Verification
	if v == nil || v.Method != genericGoogleIDToken {
		return integrations.TokenTrust{}, false
	}
	return integrations.TokenTrust{
		Issuers:  []string{googleIssuer, strings.TrimPrefix(googleIssuer, "https://")},
		KeysURL:  googleKeysURL,
		Audience: v.Audience,
		Claims:   map[string]any{"email": v.ServiceAccount, "email_verified": true},
	}, true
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
	"":             {"verification", "event_type", "event_id", "attribution"},
	"verification": {"method", "header", "prefix", "encoding", "username", "timestamp", "audience", "service_account"},

	"verification.timestamp": {"header", "signed_text"},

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
var reservedEventTypeHeaders = []string{authorizationHeader, "Webhook-Id", "Webhook-Timestamp", "Webhook-Signature"}

func validateGenericVerification(v *genericVerification) error {
	if v == nil {
		return fmt.Errorf("%w: config.verification is required", ErrValidation)
	}
	takes, ok := verificationKeys[v.Method]
	if !ok {
		return fmt.Errorf("%w: config.verification.method must be one of %s, %s, %s, %s or %s",
			ErrValidation, genericBearer, genericBasic, genericHMACSHA256, genericStandardWebhooks, genericGoogleIDToken)
	}
	for _, k := range []struct {
		key string
		set bool
	}{
		{"header", v.Header != ""},
		{"prefix", v.Prefix != ""},
		{"encoding", v.Encoding != ""},
		{"username", v.Username != ""},
		{"timestamp", v.Timestamp != nil},
		{"audience", v.Audience != ""},
		{"service_account", v.ServiceAccount != ""},
	} {
		if k.set && !slices.Contains(takes, k.key) {
			return fmt.Errorf("%w: config.verification.%s does not apply to %s", ErrValidation, k.key, v.Method)
		}
	}
	if len(v.Prefix) > maxGenericPrefixBytes {
		return fmt.Errorf("%w: config.verification.prefix must be at most %d bytes", ErrValidation, maxGenericPrefixBytes)
	}
	switch v.Method {
	case genericBearer:
		return validateGenericToken(v)
	case genericBasic:
		return validateGenericUsername(v.Username)
	case genericHMACSHA256:
		return validateGenericHMAC(v)
	case genericGoogleIDToken:
		return validateGenericGoogle(v)
	}
	return nil
}

// verificationKeys are the keys each method takes beside method.
var verificationKeys = map[string][]string{
	genericBearer:           {"header", "prefix"},
	genericBasic:            {"username"},
	genericHMACSHA256:       {"header", "prefix", "encoding", "timestamp"},
	genericStandardWebhooks: {},
	genericGoogleIDToken:    {"audience", "service_account"},
}

// validateGenericToken fills the defaults of a bearer source: the Authorization
// header, and there the prefix "Bearer ".
func validateGenericToken(v *genericVerification) error {
	if v.Header == "" {
		v.Header = authorizationHeader
		if v.Prefix == "" {
			v.Prefix = "Bearer "
		}
	}
	if !headerNamePattern.MatchString(v.Header) {
		return fmt.Errorf("%w: config.verification.header must be an HTTP header name", ErrValidation)
	}
	return nil
}

// validateGenericUsername refuses a name that basic auth cannot carry: a colon
// ends the name there.
func validateGenericUsername(name string) error {
	if name == "" || len(name) > maxGenericUsernameBytes || strings.ContainsFunc(name, func(r rune) bool { return r == ':' || unicode.IsControl(r) }) {
		return fmt.Errorf("%w: config.verification.username must be 1 to %d bytes without a colon or a control character", ErrValidation, maxGenericUsernameBytes)
	}
	return nil
}

func validateGenericGoogle(v *genericVerification) error {
	if strings.TrimSpace(v.Audience) == "" {
		return fmt.Errorf("%w: config.verification.audience is required", ErrValidation)
	}
	if !strings.HasSuffix(v.ServiceAccount, serviceAccountSuffix) {
		return fmt.Errorf("%w: config.verification.service_account must be a service account, which ends in %s", ErrValidation, serviceAccountSuffix)
	}
	return nil
}

func validateGenericHMAC(v *genericVerification) error {
	if !headerNamePattern.MatchString(v.Header) {
		return fmt.Errorf("%w: config.verification.header must be an HTTP header name", ErrValidation)
	}
	switch v.Encoding {
	case "":
		v.Encoding = encodingHex
	case encodingHex, encodingBase64:
	default:
		return fmt.Errorf("%w: config.verification.encoding must be %s or %s", ErrValidation, encodingHex, encodingBase64)
	}
	ts := v.Timestamp
	if ts == nil {
		return nil
	}
	if !headerNamePattern.MatchString(ts.Header) || http.CanonicalHeaderKey(ts.Header) == http.CanonicalHeaderKey(v.Header) {
		return fmt.Errorf("%w: config.verification.timestamp.header must be an HTTP header name, and not the signature header", ErrValidation)
	}
	if len(ts.SignedText) > maxSignedTextBytes || strings.Count(ts.SignedText, timestampSlot) != 1 || strings.Count(ts.SignedText, bodySlot) != 1 {
		return fmt.Errorf("%w: config.verification.timestamp.signed_text must hold %s and %s once each, in at most %d bytes",
			ErrValidation, timestampSlot, bodySlot, maxSignedTextBytes)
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
		if v.Method == genericGoogleIDToken {
			return fmt.Errorf("%w: config.event_id is required with %s", ErrValidation, genericGoogleIDToken)
		}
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
		return a.verifyToken(secret, headers)
	case genericBasic:
		return a.verifyBasic(secret, headers)
	case genericHMACSHA256:
		return a.verifyHMAC(secret, headers, body)
	case genericStandardWebhooks:
		return a.verifyStandardWebhooks(secret, headers, body)
	}
	return ErrSignatureInvalid
}

// verifyToken checks the token of a bearer source.
func (a *genericAdapter) verifyToken(secret string, headers http.Header) error {
	v := a.cfg.Verification
	token, ok := strings.CutPrefix(headers.Get(v.Header), v.Prefix)
	if !ok || !hmac.Equal([]byte(token), []byte(secret)) {
		return ErrSignatureInvalid
	}
	return nil
}

// verifyBasic checks the name and the password of a basic source. Both are
// compared whatever the first one says.
func (a *genericAdapter) verifyBasic(secret string, headers http.Header) error {
	name, password, ok := (&http.Request{Header: headers}).BasicAuth()
	nameOK := hmac.Equal([]byte(name), []byte(a.cfg.Verification.Username))
	passwordOK := hmac.Equal([]byte(password), []byte(secret))
	if !ok || !nameOK || !passwordOK {
		return ErrSignatureInvalid
	}
	return nil
}

// verifyHMAC checks the signatures in the header: one that is right is enough,
// so a sender may sign with the old and the new secret while it changes them.
// The time is judged only after the signature that covers it.
func (a *genericAdapter) verifyHMAC(secret string, headers http.Header, body []byte) error {
	v := a.cfg.Verification
	mac := hmac.New(sha256.New, []byte(secret))
	var timestamp string
	if v.Timestamp == nil {
		mac.Write(body)
	} else {
		if timestamp = headers.Get(v.Timestamp.Header); timestamp == "" {
			return ErrSignatureInvalid
		}
		// One pass over the template: a body may hold the name of a slot.
		slots := strings.NewReplacer(timestampSlot, timestamp, bodySlot, string(body))
		_, _ = slots.WriteString(mac, v.Timestamp.SignedText)
	}
	if !a.anySignature(headers.Values(v.Header), mac.Sum(nil)) {
		return ErrSignatureInvalid
	}
	if v.Timestamp != nil && !a.recent(timestamp) {
		return errTimestampOutsideWindow
	}
	return nil
}

// anySignature reports whether one of the signatures in the header's values is
// want. A value is one signature, or several separated by commas.
func (a *genericAdapter) anySignature(values []string, want []byte) bool {
	found := false
	for _, value := range values {
		if a.isSignature(value, want) {
			found = true
		}
		for one := range strings.SplitSeq(value, ",") {
			if a.isSignature(strings.TrimSpace(one), want) {
				found = true
			}
		}
	}
	return found
}

func (a *genericAdapter) isSignature(value string, want []byte) bool {
	encoded, ok := strings.CutPrefix(value, a.cfg.Verification.Prefix)
	if !ok || encoded == "" {
		return false
	}
	var got []byte
	var err error
	if a.cfg.Verification.Encoding == encodingBase64 {
		got, err = base64.StdEncoding.DecodeString(encoded)
	} else {
		got, err = hex.DecodeString(encoded)
	}
	return err == nil && hmac.Equal(got, want)
}

// recent reports whether a signed time is within signedTimestampWindow of now.
// It is read as Unix seconds, Unix milliseconds or RFC 3339.
func (a *genericAdapter) recent(timestamp string) bool {
	at, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		n, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return false
		}
		if at = time.Unix(n, 0); n >= firstMillisecondTimestamp {
			at = time.UnixMilli(n)
		}
	}
	age := a.clock().Sub(at)
	return age <= signedTimestampWindow && age >= -signedTimestampWindow
}

// clock is the time a signed timestamp is held against.
func (a *genericAdapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// verifyStandardWebhooks checks the Standard Webhooks v1 signature over "{id}.{timestamp}.{body}".
func (a *genericAdapter) verifyStandardWebhooks(secret string, headers http.Header, body []byte) error {
	return integrations.VerifyStandardWebhooks(secret, headers, body, a.clock())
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
	case slices.Contains([]string{genericBearer, genericBasic, genericGoogleIDToken}, a.cfg.Verification.Method):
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

// signedTimeRepeatWindow covers every moment at which one signed time is taken,
// from early to late, with a minute for clocks that differ. After it the time
// itself refuses a captured request, so the same body is a new event. The time is
// no part of the event: a sender that tries again may sign a new one.
const signedTimeRepeatWindow = 2*signedTimestampWindow + time.Minute

// RepeatWindow is how long the same body counts as the same event, or 0 when
// the sender names its events. A signed body can be captured and sent again
// without the secret, so there it is the window of the replay defense, unless the
// signature covers a time that is checked. A source
// that says where the id of an event is names its events, so the window is 0
// however it is verified. What counts as a repeat then is the delivery id, held
// for good by the unique index on the delivery row.
func (a *genericAdapter) RepeatWindow() time.Duration {
	if a.cfg.EventID != nil {
		return 0
	}
	switch {
	case a.cfg.Verification.Method == genericStandardWebhooks:
		return 0
	case a.cfg.Verification.Method == genericBearer, a.cfg.Verification.Method == genericBasic:
		return bearerRepeatWindow
	case a.cfg.Verification.Timestamp != nil:
		return signedTimeRepeatWindow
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
