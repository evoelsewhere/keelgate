package software

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// MaxUsage is the longest usage text of an entry, in characters.
const MaxUsage = 300

// CustomPrefix starts the name of a service of the team's own.
const CustomPrefix = "custom/"

// ErrInvalid reports a catalogue the package refuses.
var ErrInvalid = errors.New("software catalogue")

var (
	//go:embed services.yaml
	servicesYAML []byte
	//go:embed tools.yaml
	toolsYAML []byte
	//go:embed templates.yaml
	templatesYAML []byte

	labelPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	digestPattern   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	variablePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// A variable of a service's own container may hold dots, as settings of some servers do.
	settingPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
	userPattern    = regexp.MustCompile(`^[1-9][0-9]*:[1-9][0-9]*$`)
)

// Catalog is the set of entries an environment can name.
type Catalog struct {
	entries   map[string]Entry
	order     []string
	templates []Template
}

var builtin = sync.OnceValues(func() (Catalog, error) { return Load(servicesYAML, toolsYAML, templatesYAML) })

// Default is the catalogue of this release. The files are part of the binary and their test loads them, so it
// panics only on a build that test did not see.
func Default() Catalog {
	c, err := builtin()
	if err != nil {
		panic(err)
	}
	return c
}

// Load reads a catalogue. It refuses unknown fields and any entry that could not run or be explained.
func Load(services, tools, templates []byte) (Catalog, error) {
	c := Catalog{entries: map[string]Entry{}}
	for _, f := range []struct {
		kind Kind
		data []byte
	}{{KindService, services}, {KindTool, tools}} {
		var entries []Entry
		if err := yaml.UnmarshalStrict(f.data, &entries); err != nil {
			return Catalog{}, fmt.Errorf("%w: %ss: %w", ErrInvalid, f.kind, err)
		}
		for _, e := range entries {
			e.Kind = f.kind
			if strings.HasPrefix(e.Name, CustomPrefix) {
				return Catalog{}, fmt.Errorf("%w: %q: the prefix %q is for the services of a team", ErrInvalid, e.Name, CustomPrefix)
			}
			if err := c.add(e); err != nil {
				return Catalog{}, err
			}
		}
	}
	if err := c.checkUses(); err != nil {
		return Catalog{}, err
	}
	if err := yaml.UnmarshalStrict(templates, &c.templates); err != nil {
		return Catalog{}, fmt.Errorf("%w: templates: %w", ErrInvalid, err)
	}
	seen := map[string]bool{}
	for _, t := range c.templates {
		if !labelPattern.MatchString(t.Name) || t.Label == "" || t.Image == "" || t.Size == "" || seen[t.Name] {
			return Catalog{}, fmt.Errorf("%w: template %q needs a unique name, a label, an image and a size", ErrInvalid, t.Name)
		}
		seen[t.Name] = true
		r, err := c.Resolve(t.Software)
		if err != nil {
			return Catalog{}, fmt.Errorf("%w: template %q: %w", ErrInvalid, t.Name, err)
		}
		for _, i := range slices.Concat(r.Tools, r.Services) {
			if i.RequestedVersion != "" {
				return Catalog{}, fmt.Errorf("%w: template %q: %s has no version %q", ErrInvalid, t.Name, i.Name, i.RequestedVersion)
			}
		}
	}
	return c, nil
}

// Extend returns the catalogue with the services of a team added. Their names start with CustomPrefix, and they are
// held to the rules of a built-in service except that they need no tag and digest of a public registry's form.
func (c Catalog) Extend(services ...Entry) (Catalog, error) {
	out := Catalog{entries: map[string]Entry{}, templates: c.templates}
	for _, name := range c.order {
		out.entries[name] = c.entries[name]
		out.order = append(out.order, name)
	}
	for _, e := range services {
		e.Kind = KindService
		if !strings.HasPrefix(e.Name, CustomPrefix) {
			return Catalog{}, fmt.Errorf("%w: %q: the name of a team's service starts with %q", ErrInvalid, e.Name, CustomPrefix)
		}
		if err := out.add(e); err != nil {
			return Catalog{}, err
		}
	}
	if err := out.checkUses(); err != nil {
		return Catalog{}, err
	}
	return out, nil
}

// Entry returns the entry named name.
func (c Catalog) Entry(name string) (Entry, bool) {
	e, ok := c.entries[name]
	return e, ok
}

// Entries lists every entry, services first, each in the order of its file.
func (c Catalog) Entries() []Entry {
	out := make([]Entry, len(c.order))
	for n, name := range c.order {
		out[n] = c.entries[name]
	}
	return out
}

// Templates lists the templates.
func (c Catalog) Templates() []Template { return slices.Clone(c.templates) }

// add validates an entry and puts it into the catalogue.
func (c *Catalog) add(e Entry) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %q: %s", ErrInvalid, e.Name, fmt.Sprintf(format, args...))
	}
	if _, dup := c.entries[e.Name]; dup {
		return bad("named twice")
	}
	if !labelPattern.MatchString(strings.TrimPrefix(e.Name, CustomPrefix)) {
		return bad("the name must be a DNS label of at most 40 characters")
	}
	if e.Label == "" || e.Description == "" {
		return bad("a label and a description are required")
	}
	if !slices.Contains(Groups, e.Group) {
		return bad("unknown group %q", e.Group)
	}
	if n := utf8.RuneCountInString(e.Usage); n == 0 || n > MaxUsage {
		return bad("usage is required and has at most %d characters, not %d", MaxUsage, n)
	}
	seen := map[string]bool{}
	for _, v := range e.Versions {
		if v.Version == "" || seen[v.Version] {
			return bad("each version needs its own name")
		}
		seen[v.Version] = true
		if e.Kind == KindService {
			if v.Tag == "" || !digestPattern.MatchString(v.Digest) {
				return bad("version %s needs a tag and a sha256 digest", v.Version)
			}
			if strings.HasSuffix(v.Tag, ":latest") {
				return bad("version %s: pin a version tag, not latest", v.Version)
			}
		}
	}
	if !seen[e.Default] {
		return bad("the default %q is not one of its versions", e.Default)
	}
	for name := range e.Variables {
		if !variablePattern.MatchString(name) {
			return bad("%q is not a variable name", name)
		}
	}
	var err error
	if e.Kind == KindService {
		err = validateService(e)
	} else {
		err = validateTool(e)
	}
	if err != nil {
		return bad("%s", err)
	}
	c.entries[e.Name] = e
	c.order = append(c.order, e.Name)
	return nil
}

func validateService(e Entry) error {
	if len(e.Commands) > 0 {
		return errors.New("a service has no commands")
	}
	ports := e.Ports()
	if len(ports) == 0 {
		return errors.New("a port is required")
	}
	for n, p := range ports {
		if p < 1 || p > 65535 || slices.Contains(ports[:n], p) {
			return fmt.Errorf("port %d is out of range or named twice", p)
		}
	}
	if !userPattern.MatchString(e.User) {
		return fmt.Errorf("user %q must be a uid:gid other than root", e.User)
	}
	for _, dir := range slices.Concat(e.Volumes, e.Tmpfs) {
		if !strings.HasPrefix(dir, "/") {
			return fmt.Errorf("folder %q must be absolute", dir)
		}
	}
	for name := range e.Env {
		if !settingPattern.MatchString(name) {
			return fmt.Errorf("%q is not a variable name", name)
		}
	}
	if m, err := quantity.Parse(e.Memory); err != nil || m <= 0 {
		return fmt.Errorf("memory %q must be a quantity such as 512Mi", e.Memory)
	}
	if e.StartSeconds <= 0 {
		return errors.New("start_seconds is required")
	}
	return nil
}

func validateTool(e Entry) error {
	if e.Port != 0 || len(e.AlsoPorts)+len(e.Command)+len(e.Entrypoint)+len(e.Env)+len(e.Volumes)+len(e.Tmpfs) > 0 ||
		e.User != "" || e.Memory != "" || e.StartSeconds != 0 {
		return errors.New("a tool has none of the fields of a service")
	}
	if strings.Contains(e.Name, "/") {
		return errors.New("a tool's name is a DNS label")
	}
	return nil
}

// checkUses refuses a uses that names no tool.
func (c Catalog) checkUses() error {
	for _, name := range c.order {
		for _, use := range c.entries[name].Uses {
			if u, ok := c.entries[use]; !ok || u.Kind != KindTool {
				return fmt.Errorf("%w: %q uses %q, which is no tool", ErrInvalid, name, use)
			}
		}
	}
	return nil
}
