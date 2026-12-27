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
	// fields says where a payload that the tool writes itself holds each field of
	// the document: templates over the payload, of which the first one that says
	// something counts. nil for a tool that sends the document.
	fields map[string][]string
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

// alertFieldsKey is the setting for a tool whose payload is fixed: where it holds
// each field of the document.
const alertFieldsKey = "alert_fields"

// Bounds of alert_fields.
const (
	maxAlertFieldTemplates    = 5
	maxAlertFieldTemplateSize = 512
)

// documentFields are the fields of the alert document a tool fills.
var documentFields = []string{"status", "key", "title", "severity", "text", "resource", "url", "started_at", "count", "tool"}

// alertFieldTemplates reads the setting. A field takes one template or a list of them.
func alertFieldTemplates(config map[string]any) (map[string][]string, error) {
	raw, set := config[alertFieldsKey]
	if !set {
		return nil, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: config.%s must be an object", ErrValidation, alertFieldsKey)
	}
	out := make(map[string][]string, len(object))
	for field, value := range object {
		if !slices.Contains(documentFields, field) {
			return nil, fmt.Errorf("%w: config.%s.%s is no field of an alert; it has %s", ErrValidation, alertFieldsKey, field, strings.Join(documentFields, ", "))
		}
		templates, err := templatesOf(value)
		if err != nil {
			return nil, fmt.Errorf("%w: config.%s.%s: %w", ErrValidation, alertFieldsKey, field, err)
		}
		out[field] = templates
	}
	for _, field := range []string{"status", "key", "title"} {
		if len(out[field]) == 0 {
			return nil, fmt.Errorf("%w: config.%s needs %s", ErrValidation, alertFieldsKey, field)
		}
	}
	return out, nil
}

// templatesOf reads one template or a list of them.
func templatesOf(value any) ([]string, error) {
	list, ok := value.([]any)
	if !ok {
		list = []any{value}
	}
	if len(list) == 0 || len(list) > maxAlertFieldTemplates {
		return nil, fmt.Errorf("it takes 1 to %d templates", maxAlertFieldTemplates)
	}
	var out []string
	for _, item := range list {
		tmpl, ok := item.(string)
		if !ok || strings.TrimSpace(tmpl) == "" || len(tmpl) > maxAlertFieldTemplateSize {
			return nil, fmt.Errorf("a template is a text of at most %d bytes", maxAlertFieldTemplateSize)
		}
		for _, key := range placeholderKeys(tmpl) {
			if !fieldKeyPattern.MatchString(key) || strings.HasPrefix(key, metaFieldsPrefix) {
				return nil, fmt.Errorf("%q is no field of a payload", key)
			}
		}
		out = append(out, tmpl)
	}
	return out, nil
}

// firstRendered renders the templates over a payload and returns the first that
// says something: one with placeholders does when a field of them is there.
func firstRendered(templates []string, doc any) string {
	for _, tmpl := range templates {
		keys := placeholderKeys(tmpl)
		values, found := make(map[string]string, len(keys)), len(keys) == 0
		for _, key := range keys {
			values[key] = resolvePath(doc, key)
			found = found || strings.TrimSpace(values[key]) != ""
		}
		if text := strings.TrimSpace(cleanText(renderTemplate(tmpl, values))); found && text != "" {
			return text
		}
	}
	return ""
}

// countOf adds up what the templates say, where a list counts its entries: a
// tool that cuts a long list says beside it how many it left out.
func countOf(templates []string, doc any) int {
	total := 0
	for _, tmpl := range templates {
		if keys := placeholderKeys(tmpl); len(keys) == 1 {
			if list, ok := resolveNode(doc, keys[0]).([]any); ok {
				total += len(list)
				continue
			}
		}
		n, _ := strconv.Atoi(firstRendered([]string{tmpl}, doc))
		total += n
	}
	return total
}

// verificationOf is the config of the source without what the generic adapter does not know.
func verificationOf(config map[string]any) map[string]any {
	out := maps.Clone(config)
	delete(out, statusWordsKey)
	delete(out, alertFieldsKey)
	return out
}

// ValidateConfig refuses a config the adapter cannot run with.
func (a *alertSourceAdapter) ValidateConfig(config map[string]any) error {
	if _, err := statusWords(config); err != nil {
		return err
	}
	if _, err := alertFieldTemplates(config); err != nil {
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
	fields, err := alertFieldTemplates(config)
	if err != nil {
		return nil, err
	}
	configured, err := a.genericAdapter.ForSource(verificationOf(config))
	if err != nil {
		return nil, err
	}
	if supplied, ok := configured.(*genericSuppliedAdapter); ok {
		return &alertSuppliedAdapter{&alertSourceAdapter{supplied.genericAdapter, words, fields}, supplied}, nil
	}
	plain, _ := configured.(*genericAdapter)
	return &alertSourceAdapter{plain, words, fields}, nil
}

// CheckSuppliedSecret refuses a supplied secret the method cannot use.
func (a *alertSuppliedAdapter) CheckSuppliedSecret(secret string) error {
	return a.supplied.CheckSuppliedSecret(secret)
}

// GenerateSecret returns a new secret in the form the method expects.
func (a *alertSuppliedAdapter) GenerateSecret() (string, error) { return a.supplied.GenerateSecret() }

// Alert reads the document the tool sent.
func (a *alertSourceAdapter) Alert(doc any) (integrations.Alert, error) {
	read := func(field string) string { return firstRendered(a.fields[field], doc) }
	if a.fields == nil {
		if _, ok := resolveNode(doc, alertField).(map[string]any); !ok {
			return integrations.Alert{}, fmt.Errorf("%w: it has no object named %s", errNoAlert, alertField)
		}
		read = func(field string) string {
			return strings.TrimSpace(cleanText(resolvePath(doc, alertEventPrefix+field)))
		}
	}
	count, _ := strconv.Atoi(read("count"))
	if a.fields != nil {
		count = countOf(a.fields["count"], doc)
	}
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
	alert, err := readAlert(a, doc)
	if err != nil {
		return nil
	}
	link := alert.URL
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
