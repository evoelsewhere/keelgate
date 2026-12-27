package triggers

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"sigs.k8s.io/yaml"
)

// sourceTemplateFiles holds one file for each tool that can be connected without
// knowing its webhook. A new tool needs a file here and an icon in the console.
//
//go:embed templates/*.yaml
var sourceTemplateFiles embed.FS

// SourceTemplate is how to connect one tool: the source to create here, what to
// do in the tool, and a trigger to start from.
type SourceTemplate struct {
	// ID is the name of the file.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Icon names the tool's mark in the console.
	Icon        string `json:"icon"`
	Description string `json:"description"`
	// Docs is the page of the tool the template was written after.
	Docs string `json:"docs"`
	// Checked is the day the template was last compared with those pages, and
	// Tried the day it last ran against a real account. Empty means never.
	Checked string `json:"checked"`
	Tried   string `json:"tried,omitempty"`
	// TriedWith is the version of the tool it ran against, for one people host themselves.
	TriedWith string                  `json:"tried_with,omitempty"`
	Source    SourceTemplateSource    `json:"source"`
	Steps     []SourceTemplateStep    `json:"steps"`
	Triggers  []SourceTemplateTrigger `json:"triggers"`
	// MCPDocs is the page about the tool's own MCP server, for an agent that has
	// to read more than the delivery says, or to answer in the tool.
	MCPDocs string `json:"mcp_docs,omitempty"`
}

// SourceTemplateSource is the source to create, as the API takes it.
type SourceTemplateSource struct {
	Provider string         `json:"provider"`
	Config   map[string]any `json:"config,omitempty"`
}

// SourceTemplateStep is one thing to do in the tool, in the names of its own menus.
type SourceTemplateStep struct {
	Text string               `json:"text"`
	Copy []SourceTemplateCopy `json:"copy,omitempty"`
	// TakesSecret asks for the secret of a tool that makes its own. It replaces
	// the one the source was created with.
	TakesSecret bool `json:"takes_secret,omitempty"`
}

// SourceTemplateCopy is a text to paste into the tool. [[address]] and [[secret]]
// in it stand for the address and the secret of the new source.
type SourceTemplateCopy struct {
	Label string `json:"label"`
	Text  string `json:"text"`
	// Payload marks the text that the tool fills in and sends.
	Payload bool `json:"payload,omitempty"`
	// File is the name of a text that the tool imports as a file.
	File string `json:"file,omitempty"`
}

// SourceTemplateTrigger is a trigger to start from.
type SourceTemplateTrigger struct {
	// Name says what it starts on, such as "A new incident".
	Name           string              `json:"name"`
	EventType      string              `json:"event_type"`
	MatchCondition map[string][]string `json:"match_condition,omitempty"`
	AlertOver      string              `json:"alert_over,omitempty"`
	// MaxParallel is set where one cause can bring many deliveries at once.
	MaxParallel *int16 `json:"max_parallel,omitempty"`
	Prompt      string `json:"prompt"`
}

// sourceTemplateExample is one delivery of the tool, which the test of the template sends.
type sourceTemplateExample struct {
	Name string `json:"name"`
	// Values are what the tool puts in the place of its variables in the pasted
	// payload, over the values of the example before. Body is the whole body of a tool that sends its own.
	Values map[string]string `json:"values"`
	Body   string            `json:"body"`
	// Headers are those the tool sends beside the ones that carry the secret.
	Headers   map[string]string `json:"headers"`
	EventType string            `json:"event_type"`
	// Starts is the name of the trigger that starts a run, and Tells says that
	// the open run hears of it. Unread says that no trigger can read the delivery.
	Starts string `json:"starts"`
	Tells  bool   `json:"tells"`
	Unread bool   `json:"unread"`
}

// sourceTemplateFile is a template as its file writes it.
type sourceTemplateFile struct {
	SourceTemplate
	Examples []sourceTemplateExample `json:"examples"`
}

// SourceTemplatesResponse is the body of GET /api/v1/trigger-providers/templates.
type SourceTemplatesResponse struct {
	Templates []SourceTemplate `json:"templates"`
}

// templateSlots are the names a template may put in double brackets.
var templateSlots = []string{"address", "secret"}

var templateSlotPattern = regexp.MustCompile(`\[\[(\w*)\]\]`)

// readSourceTemplates reads every template in files, by name.
func readSourceTemplates(files fs.FS) ([]sourceTemplateFile, error) {
	names, err := fs.Glob(files, "templates/*.yaml")
	if err != nil {
		return nil, fmt.Errorf("list the source templates: %w", err)
	}
	var out []sourceTemplateFile
	for _, name := range names {
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("read a source template: %w", err)
		}
		var t sourceTemplateFile
		if err := yaml.UnmarshalStrict(raw, &t); err != nil {
			return nil, fmt.Errorf("source template %s: %w", name, err)
		}
		t.ID = strings.TrimSuffix(path.Base(name), ".yaml")
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b sourceTemplateFile) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// check refuses a template that would not work as it is written: a source or a
// trigger the API would refuse, or a slot nobody fills.
func (t SourceTemplate) check(r *Registry) error {
	if err := t.checkAbout(); err != nil {
		return err
	}
	if err := t.Source.check(r); err != nil {
		return err
	}
	if err := checkSteps(t.Steps, t.Source.takesOwnSecret(r)); err != nil {
		return err
	}
	if len(t.Triggers) == 0 {
		return errors.New("it has no trigger to start from")
	}
	for i, trigger := range t.Triggers {
		if trigger.Name == "" || slices.ContainsFunc(t.Triggers[:i], func(o SourceTemplateTrigger) bool { return o.Name == trigger.Name }) {
			return errors.New("each trigger needs a name of its own")
		}
		if err := trigger.check(r, t.Source.Provider); err != nil {
			return fmt.Errorf("trigger %q: %w", trigger.Name, err)
		}
	}
	return nil
}

func (t SourceTemplateTrigger) check(r *Registry, provider string) error {
	if types := r.Catalog(provider).EventTypes(); len(types) > 0 && !slices.Contains(types, t.EventType) {
		return fmt.Errorf("%q is no event of %s", t.EventType, provider)
	}
	if err := validateFieldKeys(t.Prompt, t.MatchCondition); err != nil {
		return err
	}
	if err := (AdmissionSettings{MaxParallel: t.MaxParallel}).Validate(); err != nil {
		return err
	}
	return validateAlertOver(r, provider, &Trigger{EventType: t.EventType, AlertOver: t.AlertOver, Overflow: OverflowWait})
}

func (t SourceTemplate) checkAbout() error {
	if t.Name == "" || t.Icon == "" || t.Description == "" || !strings.HasPrefix(t.Docs, "https://") {
		return errors.New("name, icon, description and an https docs page are required")
	}
	if t.MCPDocs != "" && !strings.HasPrefix(t.MCPDocs, "https://") {
		return errors.New("mcp_docs must be an https page")
	}
	for _, day := range []string{t.Checked, cmp.Or(t.Tried, t.Checked)} {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return fmt.Errorf("checked and tried are days such as 2026-12-27: %w", err)
		}
	}
	return nil
}

func (s SourceTemplateSource) check(r *Registry) error {
	adapter, ok := r.Get(s.Provider)
	if !ok || r.IntegrationOnly(s.Provider) {
		return fmt.Errorf("provider %q has no sources to create", s.Provider)
	}
	if c, ok := adapter.(sourceConfigured); ok {
		return c.ValidateConfig(s.Config)
	}
	if len(s.Config) > 0 {
		return fmt.Errorf("provider %q takes no config", s.Provider)
	}
	return nil
}

// takesOwnSecret reports whether the source can take a secret that the tool made.
func (s SourceTemplateSource) takesOwnSecret(r *Registry) bool {
	adapter, err := r.ForSource(WebhookSource{Provider: s.Provider, Config: s.Config})
	if err != nil {
		return false
	}
	_, ok := adapter.(suppliedSecretChecker)
	return ok
}

func checkSteps(steps []SourceTemplateStep, takesOwnSecret bool) error {
	used, asked := map[string]bool{}, false
	for _, step := range steps {
		asked = asked || step.TakesSecret
		if strings.TrimSpace(step.Text) == "" {
			return errors.New("a step has no text")
		}
		for _, c := range step.Copy {
			for _, m := range templateSlotPattern.FindAllStringSubmatch(c.Text, -1) {
				if !slices.Contains(templateSlots, m[1]) {
					return fmt.Errorf("%s stands for nothing", m[0])
				}
				used[m[1]] = true
			}
		}
	}
	switch {
	case !used["address"]:
		return errors.New("its steps must use [[address]]")
	case used["secret"] == asked:
		return errors.New("its steps must use [[secret]], or ask for the secret of the tool with takes_secret")
	case asked && !takesOwnSecret:
		return errors.New("its source makes its own secret and takes none")
	}
	return nil
}

// addTemplates reads and checks the templates. One that does not hold fails startup, as a schema does.
func (r *Registry) addTemplates(files fs.FS) error {
	read, err := readSourceTemplates(files)
	if err != nil {
		return err
	}
	for _, t := range read {
		if err := t.check(r); err != nil {
			return fmt.Errorf("source template %s: %w", t.ID, err)
		}
		r.templates = append(r.templates, t.SourceTemplate)
	}
	return nil
}

// SourceTemplates returns how to connect each known tool, by name.
func (s *SourceService) SourceTemplates() SourceTemplatesResponse {
	return SourceTemplatesResponse{Templates: s.registry.templates}
}
