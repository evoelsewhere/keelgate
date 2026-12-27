package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

type alertmanagerAdapter struct{}

func (a *alertmanagerAdapter) Provider() string { return ProviderAlertmanager }

// Verify authenticates an inbound Alertmanager delivery. Alertmanager's
// webhook_config has no body-signature scheme; authentication is delegated to
// http_config, which supports bearer tokens on Authorization.
//
// The comparison uses hmac.Equal for constant-time comparison of equal-length
// slices. hmac.Equal returns false immediately on a length mismatch, which
// leaks the length of one operand via timing — this is acceptable here because
// generateSecret() produces a fixed-length (43-char base64) secret, so its
// length is not itself a secret.
func (a *alertmanagerAdapter) Verify(secret string, headers http.Header, _ []byte) error {
	auth := headers.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return ErrSignatureInvalid
	}
	token := strings.TrimPrefix(auth, prefix)
	if !hmac.Equal([]byte(token), []byte(secret)) {
		return ErrSignatureInvalid
	}
	return nil
}

// DeliveryID derives a content-hash dedup key for an Alertmanager delivery:
// sha256(receiver || 0 || groupKey || 0 || status || 0 || body), hex-encoded.
// Alertmanager emits no per-delivery id, so the reminders of repeat_interval
// re-post identical bodies and are repeats of the first one (ReminderWindow says
// who still hears them); a firing → resolved transition changes status and
// produces a distinct hash.
//
// The receiver field is included so two Alertmanager instances that happen to
// share a groupKey (uncommon but possible in shared-tenant setups) do not
// collide across senders.
//
// The 0-byte delimiters are anti-collision separators: without them,
// (receiver="a", groupKey="bc") would hash the same as (receiver="ab",
// groupKey="c") — the delimiters make each field's boundary observable to the
// hash.
//
// Returns "" if the top-level groupKey/status cannot be parsed, in which case
// Ingest rejects the delivery fail-closed (ErrMissingDeliveryID) — preserving
// the platform's replay defense.
func (a *alertmanagerAdapter) DeliveryID(_ http.Header, body []byte) string {
	var p struct {
		GroupKey string `json:"groupKey"`
		Status   string `json:"status"`
		Receiver string `json:"receiver"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ""
	}
	if p.GroupKey == "" || p.Status == "" {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(p.Receiver))
	h.Write([]byte{0})
	h.Write([]byte(p.GroupKey))
	h.Write([]byte{0})
	h.Write([]byte(p.Status))
	h.Write([]byte{0})
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// alertmanagerRetryWindow covers a retry of a delivery that got no answer, and
// the copy of a second Alertmanager of the same cluster, which waits 15 seconds
// for each one before it. A reminder comes with the next group_interval at the
// earliest, 5 minutes by default.
const alertmanagerRetryWindow = time.Minute

// ReminderWindow is how long after an alert the same body is a retry. Later it is
// the reminder that the alert still fires.
func (a *alertmanagerAdapter) ReminderWindow() time.Duration { return alertmanagerRetryWindow }

// EventType derives the event type from the payload's top-level `status`,
// namespaced as "alert.firing" or "alert.resolved" so it never collides with
// other providers' event-type spaces. Only the two Alertmanager-documented
// statuses are surfaced; anything else (including missing/empty status)
// returns "" and matches no trigger. This is a deliberate allow-list — an
// unknown status must not silently be exposed as its own event type where a
// trigger author could accidentally gate on it.
func (a *alertmanagerAdapter) EventType(_ http.Header, body []byte) string {
	var p struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ""
	}
	switch p.Status {
	case "firing", "resolved":
		return "alert." + p.Status
	default:
		return ""
	}
}

// Alert reads the notification as one alert: the group, which keeps its key while
// it fires and resolves. What the alerts of the group do not share is left out,
// so that the severity or the text of one is not taken for that of all.
func (a *alertmanagerAdapter) Alert(doc any) (integrations.Alert, error) {
	common := func(keys ...string) string {
		for _, key := range keys {
			if v := resolvePath(doc, key); v != "" {
				return v
			}
		}
		return ""
	}
	alerts, _ := resolveNode(doc, "alerts").([]any)
	left, _ := strconv.Atoi(resolvePath(doc, "truncatedAlerts"))
	return integrations.Alert{
		Status:    resolvePath(doc, "status"),
		Key:       resolvePath(doc, "groupKey"),
		Severity:  common("commonLabels.severity"),
		Title:     common("commonAnnotations.summary", "commonLabels.alertname", "alerts.0.labels.alertname", "groupKey"),
		Text:      common("commonAnnotations.description", "commonAnnotations.message"),
		Resource:  common("commonLabels.service", "commonLabels.instance", "commonLabels.job"),
		URL:       common("alerts.0.generatorURL", "externalURL"),
		StartedAt: firstStart(alerts),
		Count:     len(alerts) + left,
		Tool:      ProviderAlertmanager,
	}, nil
}

// firstStart is the earliest start of the alerts, as the tool wrote it.
func firstStart(alerts []any) string {
	var first time.Time
	var written string
	for _, alert := range alerts {
		at := resolvePath(alert, "startsAt")
		if t, err := time.Parse(time.RFC3339, at); err == nil && (written == "" || t.Before(first)) {
			first, written = t, at
		}
	}
	return written
}

//go:embed schemas/alertmanager.json
var alertmanagerSchema []byte

// Schema returns the hand-written Alertmanager webhook schema.
func (a *alertmanagerAdapter) Schema() []byte { return alertmanagerSchema }
