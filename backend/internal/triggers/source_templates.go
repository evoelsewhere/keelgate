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
	Checked string                `json:"checked"`
	Tried   string                `json:"tried,omitempty"`
	Source  SourceTemplateSource  `json:"source"`
	Steps   []SourceTemplateStep  `json:"steps"`
	Trigger SourceTemplateTrigger `json:"trigger"`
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
}

// SourceTemplateCopy is a text to paste into the tool. [[address]] and [[secret]]
// in it stand for the address and the secret of the new source.
type SourceTemplateCopy struct {
	Label string `json:"label"`
	Text  string `json:"text"`
	// Payload marks the text that the tool fills in and sends.
	Payload bool `json:"payload,omitempty"`
}

// SourceTemplateTrigger is the trigger to start from.
type SourceTemplateTrigger struct {
	EventType string `json:"event_type"`
	AlertOver string `json:"alert_over,omitempty"`
	Prompt    string `json:"prompt"`
}

// sourceTemplateExample is one delivery of the tool, which the test of the template sends.
type sourceTemplateExample struct {
	Name string `json:"name"`
	// Values are what the tool puts in the place of its variables in the pasted
	// payload, over the values of the example before. Body is the whole body of a tool that sends its own.
	Values    map[string]string `json:"values"`
	Body      string            `json:"body"`
	EventType string            `json:"event_type"`
	// Starts and Tells say what the template's trigger does: a new run, or a message to the open one.
	Starts bool `json:"starts"`
	Tells  bool `json:"tells"`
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
	if err := checkSteps(t.Steps); err != nil {
		return err
	}
	if types := r.Catalog(t.Source.Provider).EventTypes(); len(types) > 0 && !slices.Contains(types, t.Trigger.EventType) {
		return fmt.Errorf("%q is no event of %s", t.Trigger.EventType, t.Source.Provider)
	}
	if err := validateFieldKeys(t.Trigger.Prompt, nil); err != nil {
		return err
	}
	return validateAlertOver(r, t.Source.Provider, &Trigger{EventType: t.Trigger.EventType, AlertOver: t.Trigger.AlertOver, Overflow: OverflowWait})
}

func (t SourceTemplate) checkAbout() error {
	if t.Name == "" || t.Icon == "" || t.Description == "" || !strings.HasPrefix(t.Docs, "https://") {
		return errors.New("name, icon, description and an https docs page are required")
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

func checkSteps(steps []SourceTemplateStep) error {
	used := map[string]bool{}
	for _, step := range steps {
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
	if !used["address"] || !used["secret"] {
		return errors.New("its steps must use [[address]] and [[secret]]")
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
