package integrations

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrSignatureInvalid is returned when a delivery fails signature verification.
	ErrSignatureInvalid = errors.New("webhook signature verification failed")
	// ErrOutsideAccount is returned by Verify for an authentic delivery from
	// outside the integration's account, such as a project outside its group.
	ErrOutsideAccount = errors.New("delivery from outside the integration's account")
	// errStandardWebhooksKey is returned for a Standard Webhooks secret that
	// does not decode to a key.
	errStandardWebhooksKey = errors.New("a Standard Webhooks secret must be base64, with an optional whsec_ prefix")
)

// Standard Webhooks constants. The window bounds how far a delivery's
// timestamp may be from now.
const (
	StandardWebhooksSecretPrefix = "whsec_"
	standardWebhooksWindow       = 5 * time.Minute
)

// StandardWebhooksKey decodes a Standard Webhooks secret into its HMAC key.
func StandardWebhooksKey(secret string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, StandardWebhooksSecretPrefix))
	if err != nil || len(key) == 0 {
		return nil, errStandardWebhooksKey
	}
	return key, nil
}

// VerifyStandardWebhooks checks a Standard Webhooks v1 signature over
// "{webhook-id}.{webhook-timestamp}.{body}", in constant time, for a delivery
// whose timestamp is within five minutes of now.
func VerifyStandardWebhooks(secret string, headers http.Header, body []byte, now time.Time) error {
	key, err := StandardWebhooksKey(secret)
	if err != nil {
		return ErrSignatureInvalid
	}
	id, ts := headers.Get("webhook-id"), headers.Get("webhook-timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if id == "" || err != nil {
		return ErrSignatureInvalid
	}
	if age := now.Sub(time.Unix(sec, 0)); age > standardWebhooksWindow || age < -standardWebhooksWindow {
		return ErrSignatureInvalid
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	for entry := range strings.FieldsSeq(headers.Get("webhook-signature")) {
		encoded, ok := strings.CutPrefix(entry, "v1,")
		if !ok {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil && hmac.Equal(got, want) {
			return nil
		}
	}
	return ErrSignatureInvalid
}

// EventAdapter verifies and reads one provider's webhook deliveries. The
// trigger pipeline (verify, match, template, dispatch, log) is the same for
// every adapter. The fields a trigger can read come from the provider's schema.
type EventAdapter interface {
	// Provider returns the adapter's stable identifier (e.g. "github").
	Provider() string
	// Verify checks the delivery signature against the source's signing secret.
	// Returns nil if the signature is valid, ErrSignatureInvalid otherwise.
	Verify(secret string, headers http.Header, body []byte) error
	// DeliveryID returns the provider's unique delivery id for redelivery dedup,
	// or "" if the provider supplies none. Adapters that carry the id in a header
	// ignore body; adapters that derive the id from payload content (e.g. a
	// content hash) use it.
	DeliveryID(headers http.Header, body []byte) string
	// EventType returns the canonical event type for the delivery.
	EventType(headers http.Header, body []byte) string
	// Schema returns the provider's schema in the keelgate format: event types
	// mapped to the JSON Schema of their payloads.
	Schema() []byte
}

// VerificationGoogleIDToken is the verification method of a generic or alert
// source that trusts a Google service account in place of a secret.
const VerificationGoogleIDToken = "google_id_token"

// TokenTrust is whom a source trusts when its sender signs a token.
type TokenTrust struct {
	// Issuers are the values iss may have.
	Issuers []string
	// KeysURL is the address of the issuer's public keys.
	KeysURL  string
	Audience string
	// Claims must each be present in the token and equal.
	Claims map[string]any
}

// TokenSender is a configured adapter whose sender signs a token.
type TokenSender interface {
	// TokenTrust is not ok for a source with a secret.
	TokenTrust() (trust TokenTrust, ok bool)
}

// SenderIdentifier is implemented by adapters whose provider reports who
// caused an event. The adapter owns its provider's rules: which roles exist,
// and how ids compare.
type SenderIdentifier interface {
	// Sender reads the sender from the decoded body. ok is false when the event carries no sender.
	Sender(eventType string, body any) (s Sender, ok bool)
	// NormalizeID puts an id in the form Sender returns, for comparison.
	NormalizeID(id string) string
	// Roles lists the roles a restriction may name, with their labels.
	Roles() []SenderRole
}

// SenderRole is a role a provider reports, with the text the console shows.
type SenderRole struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Sender is who caused an event, as the provider reports it. ID and Roles
// serve the sender restriction. Roles is empty when the event says none, which is
// not the same as a role that is not allowed. ExternalID is the provider's stable user id,
// the value an account link is keyed on, and Name is what the console shows.
type Sender struct {
	ID         string
	Roles      []string
	ExternalID string
	Name       string
}

// ChatAdapter is implemented by chat platform adapters. A trigger on a chat
// source reads the document ChatEvent returns, in the shape of the chat schema.
type ChatAdapter interface {
	// ChatEvent maps a decoded payload to the chat document. ok is true only
	// when user.id, conversation.id and thread.id are all non-empty.
	ChatEvent(eventType string, doc any) (event map[string]any, ok bool)
}

// The states of an alert.
const (
	AlertFiring       = "firing"
	AlertAcknowledged = "acknowledged"
	AlertResolved     = "resolved"
)

// Alert is one message of a monitoring tool. A trigger reads it under alert.,
// in the same fields for every tool, beside the payload of the tool.
type Alert struct {
	// Status is AlertFiring, AlertAcknowledged or AlertResolved.
	Status string
	// Key is the same for every message about one alert.
	Key string
	// Severity is the word of the tool. It is empty when the tool says none.
	Severity  string
	Title     string
	Text      string
	Resource  string
	URL       string
	StartedAt string
	// Count is how many alerts the message holds, 0 when the tool does not group them.
	Count int
	// Tool names the tool, such as "alertmanager".
	Tool string
}

// AlertAdapter is implemented by adapters of monitoring tools.
type AlertAdapter interface {
	// Alert reads the alert from a decoded payload. An error says why the
	// payload is none, in words for the owner of the source.
	Alert(doc any) (Alert, error)
}

// IssuedSecret is implemented by adapters whose provider issues the signing
// secret. Their sources take the secret from the admin at create and rotate.
type IssuedSecret interface {
	ProviderIssuesSecret()
}

// Handshaker is implemented by adapters whose provider sends a verification
// request that expects a reply and is not a delivery.
type Handshaker interface {
	// Handshake returns the reply for a handshake request. ok is false for a delivery.
	Handshake(body []byte) (reply map[string]string, ok bool)
}

// VerifyHexHMACSHA256 checks that signature is the hex HMAC-SHA256 of body
// keyed by secret, in constant time.
func VerifyHexHMACSHA256(secret, signature string, body []byte) error {
	want, err := hex.DecodeString(signature)
	if err != nil {
		return ErrSignatureInvalid
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(want, mac.Sum(nil)) {
		return ErrSignatureInvalid
	}
	return nil
}

// The grammar of a field path: segments joined by dots. A segment is a bare name
// of letters, digits, underscores and dashes, or any other key in quotes, such
// as "incident.status". A quoted key holds no quote, backslash, brace or control
// character. The console and Hades hold the same grammar, and one table of cases
// (triggers/testdata/field_paths.json) is read by the tests of both sides.
const (
	bareSegment   = `[A-Za-z0-9_-]+`
	quotedSegment = `"[^"\\{}\x00-\x1f\x7f]+"`
	fieldSegment  = `(?:` + bareSegment + `|` + quotedSegment + `)`
	// FieldPathPattern matches one field path. It is unanchored.
	FieldPathPattern = fieldSegment + `(?:\.` + fieldSegment + `)*`
)

var (
	bareSegmentPattern   = regexp.MustCompile(`^` + bareSegment + `$`)
	quotedSegmentPattern = regexp.MustCompile(`^` + quotedSegment + `$`)
	segmentPattern       = regexp.MustCompile(fieldSegment)
)

// PathSegment writes an object key as a segment of a field path, in quotes when
// it needs them. ok is false for a key that no path can name.
func PathSegment(key string) (segment string, ok bool) {
	if bareSegmentPattern.MatchString(key) {
		return key, true
	}
	quoted := `"` + key + `"`
	return quoted, quotedSegmentPattern.MatchString(quoted)
}

// splitPath returns the keys a field path names. A path without quotes is split
// at its dots, whatever it holds.
func splitPath(path string) []string {
	if !strings.Contains(path, `"`) {
		return strings.Split(path, ".")
	}
	segments := segmentPattern.FindAllString(path, -1)
	for i, s := range segments {
		segments[i] = strings.Trim(s, `"`)
	}
	return segments
}

// ResolvePath returns the value at a dotted path as a string. A missing path resolves empty.
func ResolvePath(doc any, key string) string {
	return strings.ReplaceAll(StringValue(ResolveNode(doc, key)), "\x00", "")
}

// ResolveNode returns the decoded value at a dotted path, nil when the path is missing.
func ResolveNode(doc any, key string) any {
	node := doc
	for _, seg := range splitPath(key) {
		switch n := node.(type) {
		case map[string]any:
			node = n[seg]
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(n) {
				return nil
			}
			node = n[i]
		default:
			return nil
		}
	}
	return node
}

// StringValue converts a decoded JSON value to the string a field resolves to.
func StringValue(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}
