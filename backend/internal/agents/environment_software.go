package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// The software, variables and setup script of an environment
// (docs/adr/2026-12-23-environment-software-and-sizes.md, D6).

// The bounds of what an environment stores.
const (
	maxVariables        = 100
	maxVariableBytes    = 32 << 10
	maxSetupScriptBytes = 64 << 10
)

// guidePassword stands for the password of a sandbox in the text a person reads.
const guidePassword = "<password>"

// platformVariables are the sandbox variables the platform sets, in upper case. software.PathVariable and every other
// variable of the platform's prefix are refused with the loader variables.
var platformVariables = []string{
	"SANDBOX_EXEC_PORT", "WORKSPACE", "TMPDIR", "GH_TOKEN",
	"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_SSL_CAINFO",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
	"SSL_CERT_FILE", "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE", "PIP_CERT",
}

// knownKeys matches the public shape of common kinds of keys. A variable is not a secret.
var knownKeys = regexp.MustCompile(strings.Join([]string{
	`-----BEGIN [A-Z ]*PRIVATE KEY`,
	`\b(AKIA|ASIA)[0-9A-Z]{16}\b`,
	`\bgh[pousr]_[A-Za-z0-9]{36}`,
	`\bgithub_pat_[A-Za-z0-9_]{40}`,
	`\bglpat-[A-Za-z0-9_-]{20}`,
	`\bsk-(ant-|proj-)?[A-Za-z0-9_-]{32}`,
	`\bxox[abprs]-[0-9A-Za-z-]{20}`,
	`\bAIza[0-9A-Za-z_-]{35}`,
	`\bnpm_[A-Za-z0-9]{36}`,
	`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`,
}, "|"))

// SoftwarePolicy is what the administrator decided about the catalogue.
type SoftwarePolicy struct {
	// Disabled names the entries turned off, and AcceptedTerms the entries whose terms were accepted.
	Disabled      []string
	AcceptedTerms []string
}

// Enabled reports whether an environment may name the entry. An entry with terms is off until they are accepted.
func (p SoftwarePolicy) Enabled(e software.Entry) bool {
	return !slices.Contains(p.Disabled, e.Name) && (e.Terms == "" || slices.Contains(p.AcceptedTerms, e.Name))
}

// checkSoftware resolves the software of a new or changed environment and writes the version of each choice into it,
// so that a later default does not move it. It refuses what the catalogue lacks and what is turned off.
func checkSoftware(env *Environment, catalog software.Catalog, policy SoftwarePolicy) (software.Resolved, error) {
	resolved, err := catalog.Resolve(env.Software)
	if err != nil {
		return software.Resolved{}, err
	}
	chosen := map[string]software.Item{}
	for _, i := range slices.Concat(resolved.Services, resolved.Tools) {
		chosen[i.Name] = i
	}
	pinned := make([]software.Selection, len(env.Software))
	for n, s := range env.Software {
		item := chosen[s.Name]
		if item.RequestedVersion != "" {
			return software.Resolved{}, fmt.Errorf("%s has no version %q", item.Label, item.RequestedVersion)
		}
		if !policy.Enabled(item.Entry) {
			return software.Resolved{}, fmt.Errorf("%s is turned off", item.Label)
		}
		s.Version = item.Chosen.Version
		pinned[n] = s
	}
	env.Software = pinned
	return resolved, nil
}

// checkVariables refuses variables the platform or the software sets, and values that look like a key. No error
// repeats a value.
func checkVariables(variables []software.Variable, resolved software.Resolved) error {
	if len(variables) > maxVariables {
		return fmt.Errorf("an environment has at most %d variables", maxVariables)
	}
	seen := map[string]bool{}
	for _, v := range variables {
		upper := strings.ToUpper(v.Name)
		switch {
		case !variableName.MatchString(v.Name):
			return fmt.Errorf("%q is not a variable name", v.Name)
		case seen[v.Name]:
			return fmt.Errorf("variable %s is set twice", v.Name)
		case !platformconns.ValidPlaceholderEnvName(v.Name), slices.Contains(platformVariables, upper):
			return fmt.Errorf("variable %s is set by the platform", v.Name)
		case len(v.Value) > maxVariableBytes:
			return fmt.Errorf("variable %s is longer than %d bytes", v.Name, maxVariableBytes)
		case !utf8.ValidString(v.Value), strings.ContainsRune(v.Value, 0):
			return fmt.Errorf("variable %s is not text", v.Name)
		case knownKeys.MatchString(v.Value):
			return fmt.Errorf("variable %s looks like a key. A variable is not a secret: add the key as a connection", v.Name)
		}
		for _, i := range slices.Concat(resolved.Services, resolved.Tools) {
			if _, set := i.Variables[v.Name]; set {
				return fmt.Errorf("variable %s is set by %s", v.Name, i.Label)
			}
		}
		seen[v.Name] = true
	}
	return nil
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// checkSetupScript refuses a script that is no text or is too long.
func checkSetupScript(script string) error {
	if len(script) > maxSetupScriptBytes {
		return fmt.Errorf("the setup script is longer than %d bytes", maxSetupScriptBytes)
	}
	if !utf8.ValidString(script) || strings.ContainsRune(script, 0) {
		return errors.New("the setup script is not text")
	}
	return nil
}

// catalog is the software catalogue in force.
func (s *EnvironmentService) catalog() software.Catalog {
	if s.cfg.Catalog != nil {
		return *s.cfg.Catalog
	}
	return software.Default()
}

func (s *EnvironmentService) softwarePolicy() SoftwarePolicy {
	if s.cfg.SoftwarePolicy == nil {
		return SoftwarePolicy{}
	}
	return s.cfg.SoftwarePolicy()
}

// teamCatalog adds the services of a tenant to the catalogue and gives the credentials of their images.
type teamCatalog interface {
	Catalog(ctx context.Context, tenantID string, base software.Catalog) (software.Catalog, error)
	PullAuths(ctx context.Context, tenantID string, resolved software.Resolved) PullAuths
}

// tenantCatalog is the catalogue of the tenant: that of the release and the services of its own. When those cannot be
// read it is the release's alone, with the error.
func (s *EnvironmentService) tenantCatalog(ctx context.Context, tenantID string) (software.Catalog, error) {
	if s.cfg.TeamServices == nil {
		return s.catalog(), nil
	}
	return s.cfg.TeamServices.Catalog(ctx, tenantID, s.catalog())
}

// listCatalog is tenantCatalog for a read, which goes on without the team's services when they cannot be read.
func (s *EnvironmentService) listCatalog(ctx context.Context, tenantID string) software.Catalog {
	catalog, err := s.tenantCatalog(ctx, tenantID)
	if err != nil {
		s.logger.Warn(ctx, "cannot read the services of the team", logging.Field{Key: "error", Value: err.Error()})
	}
	return catalog
}

// checkExtras checks the software, variables and script of env, and that it fits with its software.
func (s *EnvironmentService) checkExtras(ctx context.Context, env *Environment) error {
	catalog, err := s.tenantCatalog(ctx, env.TenantID)
	if err != nil {
		return err
	}
	resolved, err := checkSoftware(env, catalog, s.softwarePolicy())
	if err != nil {
		return err
	}
	if err = checkVariables(env.Variables, resolved); err != nil {
		return err
	}
	if err = checkSetupScript(env.SetupScript); err != nil {
		return err
	}
	if resolved.Memory() == 0 {
		return nil
	}
	if fit := fitOf(env.Size, resolved.Memory(), s.Sizes(), s.server()); !fit.OK {
		return errors.New(fit.Reason)
	}
	return nil
}

// describe fills the fields of an environment that are read from the catalogue and the server, not stored.
func (s *EnvironmentService) describe(env *Environment, catalog software.Catalog) {
	resolved, err := catalog.Resolve(env.Software)
	if err != nil {
		env.Fit = &Fit{Reason: fmt.Sprintf("Its software cannot run: %v.", err)}
		return
	}
	fit := fitOf(env.Size, resolved.Memory(), s.Sizes(), s.server())
	env.Fit = &fit
	env.SoftwareMemory = resolved.Memory()
	env.AgentGuide = resolved.Guide(guidePassword, nil)
	env.OutdatedSoftware = nil
	for _, i := range slices.Concat(resolved.Services, resolved.Tools) {
		if i.RequestedVersion != "" {
			env.OutdatedSoftware = append(env.OutdatedSoftware,
				OutdatedSoftware{Name: i.Name, Version: i.RequestedVersion, RunsVersion: i.Chosen.Version})
		}
	}
}

// softwareSummary names the software of an environment in one line, empty without any or when it cannot be resolved.
func softwareSummary(catalog software.Catalog, selection []software.Selection) string {
	resolved, err := catalog.Resolve(selection)
	if err != nil {
		return ""
	}
	return resolved.Summary()
}

// OutdatedSoftware is a choice whose version the catalogue no longer has.
type OutdatedSoftware struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	RunsVersion string `json:"runs_version"`
}

// ── Catalogue ──────────────────────────────────────────────────────────────

// softwareHost tells whether the server holds what a version of an entry downloads. known is false when it cannot tell.
type softwareHost interface {
	SoftwareOnHost(ctx context.Context, entry software.Entry, version software.Version) (onHost, known bool)
}

// SoftwareVersionView is one version of a catalogue entry.
type SoftwareVersionView struct {
	Version string `json:"version"`
	// DownloadMB is what the first use downloads, zero when not stated.
	DownloadMB int `json:"download_mb"`
	// OnHost is null when the server cannot tell.
	OnHost *bool `json:"on_host"`
}

// SoftwareView is one entry of the catalogue as the console reads it.
type SoftwareView struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Group       string `json:"group"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Homepage    string `json:"homepage"`
	Terms       string `json:"terms"`
	// TermsAccepted is true for an entry without terms. TurnedOff is the administrator's choice, and Enabled is
	// whether an environment may name the entry.
	TermsAccepted  bool                  `json:"terms_accepted"`
	TurnedOff      bool                  `json:"turned_off"`
	Enabled        bool                  `json:"enabled"`
	DefaultVersion string                `json:"default_version"`
	Versions       []SoftwareVersionView `json:"versions"`
	// MemoryBytes is the default memory limit of a service, zero for a tool.
	MemoryBytes int64    `json:"memory_bytes"`
	Port        int      `json:"port"`
	Variables   []string `json:"variables"`
	Commands    []string `json:"commands"`
	Uses        []string `json:"uses"`
	Usage       string   `json:"usage"`
}

// TemplateView fills the software step with one click.
type TemplateView struct {
	Name         string               `json:"name"`
	Label        string               `json:"label"`
	Description  string               `json:"description"`
	SandboxImage string               `json:"sandbox_image"`
	Size         string               `json:"size"`
	Software     []software.Selection `json:"software"`
}

// SoftwareCatalogView is what GET /api/v1/environment-software answers.
type SoftwareCatalogView struct {
	Groups    []string       `json:"groups"`
	Software  []SoftwareView `json:"software"`
	Templates []TemplateView `json:"templates"`
}

// templateImage is the sandbox image a template names: "base", or the key of a bundled image.
func templateImage(key string) string {
	for _, b := range si.Bundled {
		if b.Key == key {
			return b.Name
		}
	}
	if key == "base" {
		return si.BaseName
	}
	return key
}

// SoftwareCatalog lists the catalogue with what the administrator decided and what the server holds.
func (s *EnvironmentService) SoftwareCatalog(ctx context.Context) SoftwareCatalogView {
	catalog, policy := s.listCatalog(ctx, tenantFromContext(ctx)), s.softwarePolicy()
	out := SoftwareCatalogView{Groups: software.Groups, Software: []SoftwareView{}, Templates: []TemplateView{}}
	for _, e := range catalog.Entries() {
		view := SoftwareView{
			Name: e.Name, Label: e.Label, Group: e.Group, Kind: string(e.Kind), Description: e.Description,
			Homepage: e.Homepage, Terms: e.Terms,
			TermsAccepted: e.Terms == "" || slices.Contains(policy.AcceptedTerms, e.Name),
			TurnedOff:     slices.Contains(policy.Disabled, e.Name), Enabled: policy.Enabled(e),
			DefaultVersion: e.Default, Port: e.Port, Usage: e.Usage,
			Variables: []string{}, Commands: append([]string{}, e.Commands...), Uses: append([]string{}, e.Uses...),
		}
		if resolved, err := catalog.Resolve([]software.Selection{{Name: e.Name}}); err == nil {
			view.MemoryBytes = resolved.Memory()
		}
		view.Variables = append(view.Variables, slices.Sorted(maps.Keys(e.Variables))...)
		for _, v := range e.Versions {
			version := SoftwareVersionView{Version: v.Version, DownloadMB: v.DownloadMB}
			if s.softwareHost != nil {
				if on, known := s.softwareHost.SoftwareOnHost(ctx, e, v); known {
					version.OnHost = &on
				}
			}
			view.Versions = append(view.Versions, version)
		}
		out.Software = append(out.Software, view)
	}
	for _, t := range catalog.Templates() {
		out.Templates = append(out.Templates, TemplateView{
			Name: t.Name, Label: t.Label, Description: t.Description, SandboxImage: templateImage(t.Image),
			Size: t.Size, Software: append([]software.Selection{}, t.Software...),
		})
	}
	return out
}

// catalog is the software catalogue of the run service.
func (c RunServiceConfig) catalog() software.Catalog {
	if c.Catalog != nil {
		return *c.Catalog
	}
	return software.Default()
}

// tenantCatalog is the catalogue of the run service with the services of the tenant.
func (c RunServiceConfig) tenantCatalog(ctx context.Context, tenantID string) (software.Catalog, error) {
	if c.TeamServices == nil {
		return c.catalog(), nil
	}
	return c.TeamServices.Catalog(ctx, tenantID, c.catalog())
}
