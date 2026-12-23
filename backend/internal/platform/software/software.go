// Package software is the catalog of what an environment can hold besides its image: tools, which are folders
// mounted read-only into a sandbox, and services, which are containers beside it
// (docs/adr/2026-12-23-environment-software-and-sizes.md). The catalog is data: services.yaml, tools.yaml and
// templates.yaml. The package resolves the choice of an environment and writes what the agent is told about it.
package software

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Root is the folder of a sandbox that holds its tools, one folder each.
const Root = "/opt/keelgate/software"

// PathVariable is the sandbox variable whose folders sandbox-exec puts before PATH for every command.
const PathVariable = "KEELGATE_SOFTWARE_PATH"

// passwordMark stands for the password made up for each sandbox.
const passwordMark = "{{password}}"

// Kind tells a tool from a service.
type Kind string

// Kinds of an entry.
const (
	KindTool    Kind = "tool"
	KindService Kind = "service"
)

// CustomGroup is the group of the services of a team's own.
const CustomGroup = "custom"

// Groups are the groups of the catalog, in the order the form shows them.
var Groups = []string{
	"databases", "search", "queues", "stand-ins", "browsers", "languages", "quality", "infrastructure", "documents",
	CustomGroup,
}

// Version is one version of an entry.
type Version struct {
	Version string `json:"version"`
	// Tag and Digest name the upstream image of a service version. The tag carries the repository.
	Tag    string `json:"tag,omitempty"`
	Digest string `json:"digest,omitempty"`
	// Platforms lists the architectures of the image when it does not exist for both, such as "linux/amd64".
	Platforms []string `json:"platforms,omitempty"`
	// DownloadMB is what the first use of a tool version or a service version downloads.
	DownloadMB int `json:"download_mb,omitempty"`
}

// Entry is one tool or service of the catalog.
type Entry struct {
	// Name is the key of the entry in an environment: a DNS label, or "custom/<label>" for a service of the team.
	Name        string `json:"name"`
	Label       string `json:"label"`
	Group       string `json:"group"`
	Description string `json:"description"`
	Homepage    string `json:"homepage,omitempty"`
	// Terms is the address of the terms an administrator has to accept before the entry is offered. Empty means none.
	Terms    string    `json:"terms,omitempty"`
	Default  string    `json:"default"`
	Versions []Version `json:"versions"`
	// Uses names the tools that come with the entry.
	Uses []string `json:"uses,omitempty"`
	// Variables are set in the sandbox. A value may hold "{{password}}".
	Variables map[string]string `json:"variables,omitempty"`
	// Usage is what the agent is told, at most MaxUsage characters.
	Usage string `json:"usage"`

	// Commands are the commands a tool puts on the PATH.
	Commands []string `json:"commands,omitempty"`

	// Port is the port of a service, and AlsoPorts the other ports it listens on. All of them bind 127.0.0.1.
	Port      int   `json:"port,omitempty"`
	AlsoPorts []int `json:"also_ports,omitempty"`
	// User is the "uid:gid" the service runs as, never root.
	User       string   `json:"user,omitempty"`
	Entrypoint []string `json:"entrypoint,omitempty"`
	Command    []string `json:"command,omitempty"`
	// Env is the environment of the service's container. A value may hold "{{password}}".
	Env map[string]string `json:"env,omitempty"`
	// Volumes are folders of the service that get an anonymous volume, and Tmpfs folders that get memory.
	Volumes []string `json:"volumes,omitempty"`
	Tmpfs   []string `json:"tmpfs,omitempty"`
	// Memory is the default memory limit of a service, which an environment can raise, such as "512Mi".
	Memory string `json:"memory,omitempty"`
	// StartSeconds is how long a service may take to answer.
	StartSeconds int `json:"start_seconds,omitempty"`

	// Kind is set by the loader from the file that holds the entry.
	Kind Kind `json:"-"`
}

// Ports lists every port a service listens on.
func (e Entry) Ports() []int {
	if e.Port == 0 {
		return nil
	}
	return append([]int{e.Port}, e.AlsoPorts...)
}

// Version returns the version named name, and whether the entry has it.
func (e Entry) Version(name string) (Version, bool) {
	i := slices.IndexFunc(e.Versions, func(v Version) bool { return v.Version == name })
	if i < 0 {
		return Version{}, false
	}
	return e.Versions[i], true
}

// Template fills the software step of an environment.
type Template struct {
	Name        string      `json:"name"`
	Label       string      `json:"label"`
	Description string      `json:"description"`
	Image       string      `json:"image"`
	Software    []Selection `json:"software"`
	// Size is a preset: small, medium, large or x-large.
	Size string `json:"size"`
}

// Selection is one entry an environment names.
type Selection struct {
	Name string `json:"name"`
	// Version is empty for the default version.
	Version string `json:"version,omitempty"`
	// Memory raises the memory limit of a service, as a quantity such as "1Gi". Empty keeps the default.
	Memory string `json:"memory,omitempty"`
}

// Variable is one variable of a sandbox.
type Variable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Item is an entry of a resolved choice.
type Item struct {
	Entry

	// Chosen is the version that runs.
	Chosen Version
	// MemoryBytes is the memory limit of a service, zero for a tool.
	MemoryBytes int64
	// RequestedVersion is the version the environment names when the catalog no longer has it, and the default
	// runs in its place. Empty otherwise.
	RequestedVersion string
	// Implicit reports a tool that came with another entry.
	Implicit bool
}

// Title is the label with the version that runs. A service of the team has one version, which says nothing.
func (i Item) Title() string {
	if strings.HasPrefix(i.Name, CustomPrefix) {
		return i.Label
	}
	return i.Label + " " + i.Chosen.Version
}

// Resolved is the software of an environment, ready to run. The zero value holds none.
type Resolved struct {
	Tools    []Item
	Services []Item
}

// Empty reports a choice of no software.
func (r Resolved) Empty() bool { return len(r.Tools) == 0 && len(r.Services) == 0 }

// Memory sums the memory limits of the services.
func (r Resolved) Memory() int64 {
	var total int64
	for _, s := range r.Services {
		total += s.MemoryBytes
	}
	return total
}

// Selection is the choice that resolves to r again, without the tools that came with another entry.
func (r Resolved) Selection() []Selection {
	var out []Selection
	for _, items := range [][]Item{r.Services, r.Tools} {
		for _, i := range items {
			if i.Implicit {
				continue
			}
			s := Selection{Name: i.Name, Version: i.Chosen.Version}
			if i.Kind == KindService {
				s.Memory = strconv.FormatInt(i.MemoryBytes, 10)
				if i.MemoryBytes%(1<<20) == 0 {
					s.Memory = strconv.FormatInt(i.MemoryBytes>>20, 10) + "Mi"
				}
			}
			out = append(out, s)
		}
	}
	return out
}

// Variables are the variables the entries set in the sandbox, sorted by name, with password in place of the mark.
func (r Resolved) Variables(password string) []Variable {
	var out []Variable
	for _, items := range [][]Item{r.Services, r.Tools} {
		for _, i := range items {
			out = append(out, fill(i.Variables, password)...)
		}
	}
	slices.SortFunc(out, func(a, b Variable) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// ContainerEnv is the environment of a service's container, "NAME=value" sorted by name.
func (i Item) ContainerEnv(password string) []string {
	var out []string
	for _, v := range fill(i.Env, password) {
		out = append(out, v.Name+"="+v.Value)
	}
	return out
}

// Path is the value of PathVariable: the exports folders of the tools. Empty without tools.
func (r Resolved) Path() string {
	dirs := make([]string, len(r.Tools))
	for n, t := range r.Tools {
		dirs[n] = t.Folder() + "/exports"
	}
	return strings.Join(dirs, ":")
}

// ToolPath is the folders of every tool of the catalogue, mounted or not, for a PATH made before a sandbox is known.
// A folder a sandbox does not have is passed over.
func (c Catalog) ToolPath() string {
	var tools []Item
	for _, e := range c.Entries() {
		if e.Kind == KindTool {
			tools = append(tools, Item{Entry: e})
		}
	}
	return Resolved{Tools: tools}.Path()
}

// Folder is where a tool is mounted in a sandbox.
func (i Item) Folder() string { return Root + "/" + i.Name }

// fill returns the variables of values sorted by name, with password in place of the mark.
func fill(values map[string]string, password string) []Variable {
	var out []Variable
	for _, name := range slices.Sorted(maps.Keys(values)) {
		out = append(out, Variable{Name: name, Value: strings.ReplaceAll(values[name], passwordMark, password)})
	}
	return out
}
