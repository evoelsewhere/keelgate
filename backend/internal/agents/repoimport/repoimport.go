// Package repoimport reads the agents, environments and triggers that a repository holds. keelgate.yml at its root says
// where they are. It runs nothing and writes nothing.
package repoimport

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/suggest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

const (
	// FileName is the file at the root of a repository that says what to import.
	FileName = "keelgate.yml"
	// Version is the version of the file's format that this keelgate reads.
	Version = 1

	maxFileBytes  = 512 << 10
	maxTotalBytes = 4 << 20
	maxFiles      = 200
	maxResources  = 50
	maxItems      = 300
	maxName       = 80
)

// fileNames are the names FileName may have. The first is the one to recommend.
var fileNames = []string{FileName, "keelgate.yaml"}

var (
	// ErrNoFile is a repository without FileName.
	ErrNoFile = errors.New("the repository has no keelgate.yml at its root")
	// ErrInvalid is a repository whose files cannot be imported. Its text is for the person who wrote them.
	ErrInvalid = errors.New("the repository cannot be imported")
)

// File is the content of keelgate.yml.
type File struct {
	Version int `json:"version"`
	// Name is what the import is called, "" for the name of the repository.
	Name string `json:"name"`
	// Description says in one sentence what the agents do together.
	Description string `json:"description,omitempty"`
	// Resources are the folders and files that hold the resources, from the root of the repository.
	Resources []string `json:"resources"`
	// Flow is how the work goes through the agents, nil when the file does not say.
	Flow *Flow `json:"flow,omitempty"`
}

// Item is one resource of the repository.
type Item struct {
	// Kind is the declarative kind, such as declarative.KindAgents.
	Kind     string
	Resource *manifest.Resource
	// Needs are the environments and agents of the repository that the resource names, each as Key writes it.
	Needs []string
}

// Key names an item among the items of a repository.
func Key(kind, name string) string { return kind + "/" + name }

// Bundle is everything a commit holds to import.
type Bundle struct {
	Name        string
	Description string
	Flow        *Flow
	// Items are the environments, then the agents, then the triggers: the order to apply them in.
	Items []Item
	// Fingerprint changes when keelgate.yml or a file it names does.
	Fingerprint string
}

// kinds are what a repository can hold, in the order to apply.
var kinds = []struct{ manifest, declared string }{
	{v1.KindEnvironment, declarative.KindEnvironments},
	{v1.KindAgent, declarative.KindAgents},
	{v1.KindTrigger, declarative.KindTriggers},
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Open streams the archive of the commit to read. Each call starts a new one.
type Open func(read func(io.Reader) error) error

// Read reads the commit's resources for the tenant. The archive is read twice, since keelgate.yml may come after the
// files it names.
func Read(open Open, tenant string) (*Bundle, error) {
	raw, err := readFile(open)
	if err != nil {
		return nil, err
	}
	file, err := parseFile(raw)
	if err != nil {
		return nil, err
	}
	files, err := readResources(open, file.Resources)
	if err != nil {
		return nil, err
	}
	return parse(raw, file, files, tenant)
}

// parse checks the resources of files, which file names, and how they fit together.
func parse(raw []byte, file File, files map[string][]byte, tenant string) (*Bundle, error) {
	set, err := manifest.LoadRepository(files, tenant, kinds[0].manifest, kinds[1].manifest, kinds[2].manifest)
	if err != nil {
		return nil, invalid("%s", err)
	}
	b := &Bundle{Name: file.Name, Description: file.Description, Flow: file.Flow, Fingerprint: fingerprint(raw, files)}
	for _, k := range kinds {
		for _, r := range set.OfKind(k.manifest) {
			b.Items = append(b.Items, Item{Kind: k.declared, Resource: r, Needs: needs(r)})
		}
	}
	// An empty import would delete everything the one before it made.
	if len(b.Items) == 0 {
		return nil, invalid("%s names no environment, agent or trigger", FileName)
	}
	if len(b.Items) > maxItems {
		return nil, invalid("it holds %d items, and an import takes at most %d", len(b.Items), maxItems)
	}
	if err := checkReferences(b.Items); err != nil {
		return nil, err
	}
	return b, checkFlow(b.Flow, b.Items)
}

// readFile returns the content of keelgate.yml.
func readFile(open Open) ([]byte, error) {
	found := map[string][]byte{}
	err := open(func(r io.Reader) error {
		return suggest.Walk(r, suggest.DefaultArchiveLimits, func(name string, h *tar.Header, content io.Reader) error {
			if h.Typeflag != tar.TypeReg || !slices.Contains(fileNames, name) {
				return nil
			}
			data, err := readLimited(name, content)
			found[name] = data
			return err
		})
	})
	if err != nil {
		return nil, err
	}
	switch len(found) {
	case 0:
		return nil, ErrNoFile
	case 1:
		return slices.Collect(maps.Values(found))[0], nil
	}
	return nil, invalid("it has both %s. Keep one", strings.Join(fileNames, " and "))
}

func parseFile(raw []byte) (File, error) {
	var f File
	if err := yaml.UnmarshalStrict(raw, &f); err != nil {
		return File{}, invalid("%s: %s", FileName, err)
	}
	if f.Version != Version {
		return File{}, invalid("%s has version %d, and only version %d can be read", FileName, f.Version, Version)
	}
	f.Name = strings.TrimSpace(f.Name)
	if len(f.Name) > maxName {
		return File{}, invalid("%s: name has more than %d characters", FileName, maxName)
	}
	tidy(&f.Description)
	if utf8.RuneCountInString(f.Description) > maxDescription {
		return File{}, invalid("%s: description has more than %d characters", FileName, maxDescription)
	}
	if f.Flow != nil {
		f.Flow.tidy()
	}
	if len(f.Resources) == 0 {
		return File{}, invalid("%s lists no resources. Name the folders that hold your agents, environments and triggers", FileName)
	}
	if len(f.Resources) > maxResources {
		return File{}, invalid("%s lists more than %d resources", FileName, maxResources)
	}
	for i, p := range f.Resources {
		clean := path.Clean(strings.TrimSuffix(strings.TrimSpace(p), "/"))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
			return File{}, invalid("%s: %q is not a folder or a file below the root of the repository", FileName, p)
		}
		f.Resources[i] = clean
	}
	return f, nil
}

// readResources returns the YAML files that the listed paths name, by path. Every path has to hold one.
func readResources(open Open, listed []string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := open(func(r io.Reader) error {
		total := 0
		clear(files)
		return suggest.Walk(r, suggest.DefaultArchiveLimits, func(name string, h *tar.Header, content io.Reader) error {
			if h.Typeflag != tar.TypeReg || !isResource(name) || !slices.ContainsFunc(listed, func(p string) bool { return holds(p, name) }) {
				return nil
			}
			data, err := readLimited(name, content)
			if err != nil {
				return err
			}
			if total += len(data); total > maxTotalBytes || len(files) == maxFiles {
				return invalid("the resources are more than %d files or %d MiB", maxFiles, maxTotalBytes>>20)
			}
			files[name] = data
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	for _, p := range listed {
		if !hasFile(files, p) {
			return nil, invalid("%s names %q, which holds no .yaml or .yml file", FileName, p)
		}
	}
	return files, nil
}

func hasFile(files map[string][]byte, listed string) bool {
	for name := range files {
		if holds(listed, name) {
			return true
		}
	}
	return false
}

// holds reports whether the listed path is the file or a folder above it.
func holds(listed, name string) bool { return name == listed || strings.HasPrefix(name, listed+"/") }

// isResource reports whether a file can hold resources. A name that starts with a dot is not configuration.
func isResource(name string) bool {
	ext := path.Ext(name)
	return (ext == ".yaml" || ext == ".yml") && !strings.HasPrefix(path.Base(name), ".") && !slices.Contains(fileNames, name)
}

func readLimited(name string, content io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(content, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	if len(data) > maxFileBytes {
		return nil, invalid("%s is larger than %d KiB", name, maxFileBytes>>10)
	}
	return data, nil
}

// needs returns the items of the repository that r names.
func needs(r *manifest.Resource) []string {
	var out []string
	switch t := r.Typed.(type) {
	case *v1.Agent:
		for _, e := range t.Spec.Environments {
			out = append(out, Key(declarative.KindEnvironments, e.Name))
		}
	case *v1.Trigger:
		names := []string{t.Spec.Agent}
		if t.Spec.Routing != nil {
			names = append(slices.Clone(t.Spec.Routing.Candidates), t.Spec.Agent, t.Spec.Routing.Fallback)
		}
		for _, name := range names {
			if name != "" {
				out = append(out, Key(declarative.KindAgents, name))
			}
		}
	}
	return out
}

// checkReferences refuses a resource that names an environment or an agent the repository does not hold, and a trigger of
// a delegated agent.
func checkReferences(items []Item) error {
	held, delegated := map[string]bool{}, map[string]bool{}
	for _, item := range items {
		held[Key(item.Kind, item.Resource.Name)] = true
		if a, ok := item.Resource.Typed.(*v1.Agent); ok && a.Spec.IdentityMode == "delegated" {
			delegated[Key(item.Kind, item.Resource.Name)] = true
		}
	}
	var problems []string
	for _, item := range items {
		for _, need := range item.Needs {
			if kind, name, _ := strings.Cut(need, "/"); !held[need] {
				problems = append(problems, fmt.Sprintf("%s: %s %q names %q of the %s, which the repository does not hold",
					item.Resource.File, item.Resource.Kind, item.Resource.Name, name, kind))
			} else if delegated[need] {
				problems = append(problems, fmt.Sprintf("%s: %s %q starts %q, a delegated agent. Only a person can start its runs",
					item.Resource.File, item.Resource.Kind, item.Resource.Name, name))
			}
		}
	}
	if len(problems) > 0 {
		return invalid("%s", strings.Join(problems, "\n"))
	}
	return nil
}

func fingerprint(raw []byte, files map[string][]byte) string {
	h := sha256.New()
	part := func(name string, data []byte) { fmt.Fprintf(h, "%s\x00%d\x00%s", name, len(data), data) }
	part(FileName, raw)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		part(name, files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}
