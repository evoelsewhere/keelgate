package skills

// Accepting the programs of a plugin
// (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, decision 5).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// Program is one acceptance of a hook or a local server.
type Program struct {
	Plugin         string
	Component      string
	Digest         string
	AcceptedBy     string
	AcceptedByName string
	AcceptedAt     time.Time
	// Ended is set once the plugin changed, so that changing it back does not
	// bring the acceptance back.
	Ended bool
}

// ProgramChoice accepts the program id that was seen with this digest.
type ProgramChoice struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

// programDigest names what a program can run: its definition, the option
// values it uses, and every file of its plugin, as its command can run any of
// them.
func programDigest(c source.Component, values map[string]string, files []manifestFile) string {
	type entry struct {
		Path, SHA, Mode string
	}
	entries := make([]entry, len(files))
	for i, f := range files {
		mode := "100644"
		if f.Executable {
			mode = "100755"
		}
		entries[i] = entry{Path: f.Path, SHA: f.SHA, Mode: mode}
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.Path, b.Path) })
	used := map[string]string{}
	for _, key := range usedOptions(c) {
		used[key] = values[key]
	}
	data, _ := json.Marshal(struct {
		Component source.Component
		Files     []entry
		Options   map[string]string `json:",omitempty"`
	}{c, entries, used}) // strings, bools and ints only
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Acceptance is what the API says about a program.
type Acceptance struct {
	Digest     string      `json:"digest"`
	Accepted   bool        `json:"accepted"`
	AcceptedBy *PersonView `json:"acceptedBy,omitempty"`
	AcceptedAt *time.Time  `json:"acceptedAt,omitempty"`
	// Outdated means an acceptance is for an earlier version of the plugin.
	Outdated bool `json:"outdated,omitempty"`
}

// digest is the digest of the program c of p as it is now.
func (s *SourceState) digest(p SourcePlugin, c source.Component) string {
	return programDigest(c, optionValues(s, p), p.Files)
}

// acceptance is the state of the program c of p.
func acceptance(state *SourceState, p SourcePlugin, c source.Component) Acceptance {
	out := Acceptance{Digest: state.digest(p, c)}
	i := slices.IndexFunc(state.Programs, func(a Program) bool { return a.Plugin == p.Name && a.Component == c.ID })
	if i < 0 {
		return out
	}
	a := state.Programs[i]
	if a.Ended || a.Digest != out.Digest {
		out.Outdated = true
		return out
	}
	out.Accepted, out.AcceptedBy, out.AcceptedAt = true, &PersonView{ID: a.AcceptedBy, Name: a.AcceptedByName}, &a.AcceptedAt
	return out
}

// programCounts counts the programs of p and those accepted now.
func programCounts(state *SourceState, p SourcePlugin) ProgramCounts {
	var out ProgramCounts
	for _, c := range p.Components {
		if !isProgram(c) {
			continue
		}
		out.Total++
		if acceptance(state, p, c).Accepted {
			out.Accepted++
		}
	}
	return out
}

// endAcceptances ends the acceptances whose program changed or is gone.
func endAcceptances(state *SourceState) {
	for i := range state.Programs {
		a := &state.Programs[i]
		p, ok := state.plugin(a.Plugin)
		if !ok {
			continue
		}
		j := slices.IndexFunc(p.Components, func(c source.Component) bool { return c.ID == a.Component })
		if j < 0 || state.digest(p, p.Components[j]) != a.Digest {
			a.Ended = true
		}
	}
	// A plugin that left the source takes its acceptances with it.
	state.Programs = slices.DeleteFunc(state.Programs, func(a Program) bool {
		_, ok := state.plugin(a.Plugin)
		return !ok
	})
}
