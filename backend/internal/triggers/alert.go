package triggers

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// alertSchema is the catalog of the alert document, which every alert adapter
// shares, so that one trigger reads the alerts of any tool.
//
//go:embed schemas/alert.json
var alertSchema []byte

// alertField is where a trigger reads the alert document.
const alertField = "alert"

// alertEventPrefix starts the event type of every alert.
const alertEventPrefix = "alert."

// Severities of the alert document.
const (
	severityCritical = "critical"
	severityHigh     = "high"
	severityMedium   = "medium"
	severityLow      = "low"
	severityInfo     = "info"
)

// severityWords are the words of the tools that say a severity. A word that is
// not here leaves the severity empty: a guess would wake people, or let them sleep.
var severityWords = map[string]string{
	severityCritical: severityCritical, severityHigh: severityHigh, severityMedium: severityMedium,
	severityLow: severityLow, severityInfo: severityInfo,
	"error": severityHigh, "warning": severityMedium, "warn": severityMedium, "informational": severityInfo,
	"p1": severityCritical, "p2": severityHigh, "p3": severityMedium, "p4": severityLow, "p5": severityInfo,
}

func severityOf(word string) string { return severityWords[strings.ToLower(strings.TrimSpace(word))] }

// errNoAlert is returned for a payload that holds no alert.
var errNoAlert = errors.New("the payload is not an alert")

// alertStatuses are the statuses of the alert document.
var alertStatuses = []string{integrations.AlertFiring, integrations.AlertAcknowledged, integrations.AlertResolved}

const alertStatusList = integrations.AlertFiring + ", " + integrations.AlertAcknowledged + " or " + integrations.AlertResolved

// checkAlert refuses an alert without the fields its triggers key on.
func checkAlert(a integrations.Alert) error {
	switch {
	case !slices.Contains(alertStatuses, a.Status):
		return fmt.Errorf("%w: its status must be %s, not %q", errNoAlert, alertStatusList, truncateBytes(cleanText(a.Status), 64))
	case strings.TrimSpace(a.Key) == "":
		return fmt.Errorf("%w: it has no key", errNoAlert)
	case strings.TrimSpace(a.Title) == "":
		return fmt.Errorf("%w: it has no title", errNoAlert)
	}
	return nil
}

// readAlert reads the alert of a payload, for an adapter of a monitoring tool.
func readAlert(aa alertAdapter, doc any) (integrations.Alert, error) {
	a, err := aa.Alert(doc)
	if err != nil {
		return a, err
	}
	return a, checkAlert(a)
}

// unreadableReason says why an alert source's payload holds no alert, nil when it
// does and for any other source. No trigger hears such a payload, so its
// delivery has to say it.
func unreadableReason(adapter SourceAdapter, body []byte) *string {
	aa, ok := adapter.(alertAdapter)
	if !ok {
		return nil
	}
	if _, err := readAlert(aa, decodeBody(body)); err != nil {
		return new(err.Error())
	}
	return nil
}

// withAlert returns the payload with the alert document under alert, over what
// the tool may have sent there. All else it sent stays readable. A payload that
// holds no alert is returned as it is.
func withAlert(aa alertAdapter, doc any) any {
	a, err := readAlert(aa, doc)
	if err != nil {
		return doc
	}
	payload, _ := doc.(map[string]any)
	out := maps.Clone(payload)
	if out == nil {
		out = map[string]any{}
	}
	fields := map[string]any{"severity_word": a.Severity}
	sent, _ := payload[alertField].(map[string]any)
	maps.Copy(fields, sent)
	maps.Copy(fields, map[string]any{
		"status": a.Status, "key": a.Key, "severity": severityOf(a.Severity),
		"title": a.Title, "text": a.Text, "resource": a.Resource, "url": a.URL, "started_at": a.StartedAt, "tool": a.Tool,
	})
	if a.Count > 0 {
		fields["count"] = a.Count
	}
	out[alertField] = fields
	return out
}

// alertCatalog adds the alert document to the events of a tool's own schema.
func alertCatalog(own *Catalog) (*Catalog, error) {
	shared, err := BuildCatalog(alertSchema)
	if err != nil {
		return nil, err
	}
	if len(own.events) == 0 {
		return shared, nil
	}
	for event, fields := range own.events {
		all := slices.Concat(shared.events[event], fields)
		slices.SortFunc(all, func(x, y Field) int { return strings.Compare(x.Path, y.Path) })
		own.events[event] = all
	}
	return own, nil
}
