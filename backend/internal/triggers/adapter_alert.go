package triggers

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// alertSourceAdapter is the provider for a monitoring tool whose payload can be
// written freely: the tool sends the alert document itself, under alert. It is
// verified as a generic source is, and takes the settings for that alone.
type alertSourceAdapter struct {
	*genericAdapter
	// statuses maps the words of the tool to the statuses of the document, in lower case.
	statuses map[string]string
}

// alertSuppliedAdapter is an alert source whose method accepts a secret the admin supplies.
type alertSuppliedAdapter struct {
	*alertSourceAdapter
	supplied *genericSuppliedAdapter
}

func newAlertSourceAdapter() *alertSourceAdapter {
	return &alertSourceAdapter{genericAdapter: &genericAdapter{}}
}

func (a *alertSourceAdapter) Provider() string { return ProviderAlert }

// alertConfigKeys are the settings of a generic source that an alert source takes.
// The document says the rest: the event type, the link and the summary.
var alertConfigKeys = []string{"verification", "event_id"}

// statusWordsKey is the setting for a tool that cannot send the statuses of the
// document: its own words, each with the status it stands for.
const statusWordsKey = "status_words"

// Bounds of status_words.
const (
	maxStatusWords     = 50
	maxStatusWordBytes = 64
)

// statusWords reads the setting. A word is matched whatever its case.
func statusWords(config map[string]any) (map[string]string, error) {
	raw, set := config[statusWordsKey]
	if !set {
		return nil, nil
	}
	words, ok := raw.(map[string]any)
	if !ok || len(words) > maxStatusWords {
		return nil, fmt.Errorf("%w: config.%s must be an object of at most %d words", ErrValidation, statusWordsKey, maxStatusWords)
	}
	out := make(map[string]string, len(words))
	for word, value := range words {
		status, _ := value.(string)
		key := strings.ToLower(strings.TrimSpace(word))
		if key == "" || len(key) > maxStatusWordBytes || !slices.Contains(alertStatuses, status) {
			return nil, fmt.Errorf("%w: config.%s: %q needs a status of %s", ErrValidation, statusWordsKey, truncateBytes(word, maxStatusWordBytes), alertStatusList)
		}
		if known, taken := out[key]; taken && known != status {
			return nil, fmt.Errorf("%w: config.%s names %q twice", ErrValidation, statusWordsKey, key)
		}
		out[key] = status
	}
	return out, nil
}

// verificationOf is the config of the source without what the generic adapter does not know.
func verificationOf(config map[string]any) map[string]any {
	out := maps.Clone(config)
	delete(out, statusWordsKey)
	return out
}

// ValidateConfig refuses a config the adapter cannot run with.
func (a *alertSourceAdapter) ValidateConfig(config map[string]any) error {
	if _, err := statusWords(config); err != nil {
		return err
	}
	for _, key := range genericKeys[""] {
		if _, set := config[key]; set && !slices.Contains(alertConfigKeys, key) {
			return fmt.Errorf("%w: config.%s does not apply to an %s source: the alert document says it", ErrValidation, key, ProviderAlert)
		}
	}
	return a.genericAdapter.ValidateConfig(verificationOf(config))
}

// ForSource returns the adapter for one source's config.
func (a *alertSourceAdapter) ForSource(config map[string]any) (SourceAdapter, error) {
	if err := a.ValidateConfig(config); err != nil {
		return nil, err
	}
	words, err := statusWords(config)
	if err != nil {
		return nil, err
	}
	configured, err := a.genericAdapter.ForSource(verificationOf(config))
	if err != nil {
		return nil, err
	}
	if supplied, ok := configured.(*genericSuppliedAdapter); ok {
		return &alertSuppliedAdapter{&alertSourceAdapter{supplied.genericAdapter, words}, supplied}, nil
	}
	plain, _ := configured.(*genericAdapter)
	return &alertSourceAdapter{plain, words}, nil
}

// CheckSuppliedSecret refuses a supplied secret the method cannot use.
func (a *alertSuppliedAdapter) CheckSuppliedSecret(secret string) error {
	return a.supplied.CheckSuppliedSecret(secret)
}

// GenerateSecret returns a new secret in the form the method expects.
func (a *alertSuppliedAdapter) GenerateSecret() (string, error) { return a.supplied.GenerateSecret() }

// Alert reads the document the tool sent.
func (a *alertSourceAdapter) Alert(doc any) (integrations.Alert, error) {
	if _, ok := resolveNode(doc, alertField).(map[string]any); !ok {
		return integrations.Alert{}, fmt.Errorf("%w: it has no object named %s", errNoAlert, alertField)
	}
	read := func(field string) string {
		return strings.TrimSpace(cleanText(resolvePath(doc, alertEventPrefix+field)))
	}
	count, _ := strconv.Atoi(read("count"))
	status := strings.ToLower(read("status"))
	if known, ok := a.statuses[status]; ok {
		status = known
	}
	return integrations.Alert{
		Status: status, Key: read("key"), Severity: read("severity"), Title: read("title"), Text: read("text"),
		Resource: read("resource"), URL: read("url"), StartedAt: read("started_at"), Count: count, Tool: read("tool"),
	}, nil
}

// EventType is alert. with the status of the alert, and "" for a payload that holds none.
func (a *alertSourceAdapter) EventType(_ http.Header, body []byte) string {
	alert, err := readAlert(a, decodeBody(body))
	if err != nil {
		return ""
	}
	return alertEventPrefix + alert.Status
}

// Objects links the alert in its tool. A link keelgate-agents would refuse is left off.
func (a *alertSourceAdapter) Objects(_ string, doc any) []integrations.LinkedSource {
	link := resolvePath(doc, alertEventPrefix+"url")
	if len(link) > agentsclient.MaxRunSourceURLBytes || !agentsclient.ValidRunSourceURL(link) {
		return nil
	}
	return []integrations.LinkedSource{{Kind: sourceKindTrigger, URL: link, Label: "Alert"}}
}

// EventSummary describes the alert by its document.
func (a *alertSourceAdapter) EventSummary(_ string, doc any) *agentsclient.RunEventSummary {
	alert, err := readAlert(a, doc)
	if err != nil {
		return nil
	}
	verb, status := "fired", &agentsclient.RunEventStatus{Label: "Firing", Tone: toneBad}
	switch alert.Status {
	case integrations.AlertAcknowledged:
		verb, status = "acknowledged", &agentsclient.RunEventStatus{Label: "Acknowledged"}
	case integrations.AlertResolved:
		verb, status = "resolved", &agentsclient.RunEventStatus{Label: "Resolved", Tone: toneOK}
	}
	var facts []string
	for _, fact := range []string{alert.Severity, alert.Resource} {
		if fact != "" {
			facts = append(facts, fact)
		}
	}
	if alert.Count > 1 {
		facts = append(facts, strconv.Itoa(alert.Count)+" alerts")
	}
	actor := alert.Tool
	if actor == "" {
		actor = "Monitoring"
	}
	return &agentsclient.RunEventSummary{
		Actor:   agentsclient.RunEventActor{Name: actor, Kind: actorSystem},
		Verb:    verb,
		Object:  agentsclient.RunEventObject{Label: alert.Title, URL: alert.URL},
		Quote:   alert.Text,
		Preview: &agentsclient.RunEventPreview{Title: alert.Title, Facts: facts, Status: status},
	}
}
