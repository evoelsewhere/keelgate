// Package harnesses is the single list of supported agent harnesses (the CLI
// frameworks that run in session-manager containers). It holds data only and imports no
// feature package, so agents, sessionmanager, keelgatemcp and declarative can all
// read it.
//
// Adding a harness: add an entry to all, add an ACP profile and a profileFor
// case in sessionmanager, then add the image stage. The tests fail in CI when a
// piece is missing.
package harnesses

import "slices"

// Harness is one supported agent harness.
type Harness struct {
	// ID is the framework value stored on agent types and sent to the session-manager.
	ID string
	// Label is the one display name used everywhere in the UI.
	Label string
	// Description is the one-line summary shown on the harness picker card.
	Description string
}

// IDs identify a harness in agent configuration and tool events.
const (
	ClaudeCode = "claude-code"
	Codex      = "codex"
	OpenCode   = "opencode"
	Evo        = "evo"
	// Default is the harness an agent type gets when none is given on create.
	Default = ClaudeCode
)

// Evidence kinds distinguish native skill calls from observed manifest reads.
const (
	SkillLoadNative       = "native"
	SkillLoadManifestRead = "manifest_read"
)

var all = []Harness{
	{ID: ClaudeCode, Label: "Claude Code", Description: "Anthropic's agentic coding harness."},
	{ID: Codex, Label: "Codex", Description: "OpenAI's coding agent runtime."},
	{ID: OpenCode, Label: "OpenCode", Description: "Open-source, model-agnostic agent."},
	{ID: Evo, Label: "Evo", Description: "Evo's coding agent, for any model."},
}

// All returns the supported harnesses in display order.
func All() []Harness { return slices.Clone(all) }

// IDs returns the supported harness IDs in display order.
func IDs() []string {
	ids := make([]string, len(all))
	for i, h := range all {
		ids[i] = h.ID
	}
	return ids
}

// FlatSkills reports whether the harness knows a plugin's skill by its name
// alone, with no namespace, so that two plugins' skills can collide.
func FlatSkills(id string) bool { return id == OpenCode || id == Evo }

// Valid reports whether id is a supported harness.
func Valid(id string) bool {
	return slices.ContainsFunc(all, func(h Harness) bool { return h.ID == id })
}
