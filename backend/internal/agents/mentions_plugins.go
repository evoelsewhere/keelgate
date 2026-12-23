package agents

import (
	"cmp"
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// The commands and subagents of a run's plugins. Their id is <source>/<plugin>/<name>.

// pluginMentions serves the parts of one component kind.
type pluginMentions struct {
	// skills reads the run's record, which holds its plugins too.
	skills *skillMentions
	kind   string
}

const (
	pluginNotDelivered = "This plugin cannot be given to a run"
	partNotDelivered   = "The run does not get this part of the plugin"
	partNotAccepted    = "Someone has to accept this part of the plugin first"
	partUnused         = "The agent's harness does not use this"
)

// pendingRunID stands for the ID of a run that has none yet, in the paths of
// the block. No value from outside can hold it: cleaning drops control characters.
const pendingRunID = "\x01run\x01"

// withRunID puts a new run's ID into the paths of the block written before it.
func withRunID(tagged, runID string) string { return strings.ReplaceAll(tagged, pendingRunID, runID) }

func pluginTitle(p skillsclient.RunPlugin) string {
	return sessionmanager.CleanField(cmp.Or(p.Title, p.Name))
}

// pluginPart is one part of a run's plugin with why the run cannot use it, "" when it can.
type pluginPart struct {
	plugin      skillsclient.RunPlugin
	part        skillsclient.RunPart
	unavailable string
}

func (p pluginPart) id() string { return p.plugin.Source + "/" + p.plugin.Name + "/" + p.part.Name }

func (m *pluginMentions) parts(ctx context.Context, q *mentionQuery) ([]pluginPart, error) {
	run, err := m.skills.skills(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []pluginPart
	for _, p := range run.Plugins {
		for _, part := range p.Parts {
			if part.Kind != m.kind {
				continue
			}
			item := pluginPart{plugin: p, part: part}
			switch {
			case p.Error != "":
				item.unavailable = pluginNotDelivered
			case part.Status == skillsclient.PartNotAccepted:
				item.unavailable = partNotAccepted
			// The note names the option without a value.
			case part.Status == skillsclient.PartBlocked:
				item.unavailable = cmp.Or(sessionmanager.CleanField(part.Note), partNotDelivered)
			case part.Status == skillsclient.PartUnused:
				item.unavailable = partUnused
			// A command is carried out from its file, so it needs one inside the plugin.
			case part.Status != skillsclient.PartDelivered || m.kind == skillsclient.KindCommand && !filepath.IsLocal(part.File):
				item.unavailable = partNotDelivered
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func (m *pluginMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	parts, err := m.parts(ctx, q)
	if err != nil {
		return taggedThing{}, err
	}
	i := slices.IndexFunc(parts, func(p pluginPart) bool { return p.id() == id })
	if i < 0 {
		return taggedThing{}, errMentionNotFound
	}
	p := parts[i]
	if p.unavailable != "" {
		return taggedThing{unavailable: p.unavailable}, nil
	}
	name := sessionmanager.PluginPartName(string(q.at.Framework), m.kind, sessionmanager.PluginFolder(p.plugin.Name), sessionmanager.PluginFolder(p.part.Name))
	thing := taggedThing{name: name, what: pluginTitle(p.plugin)}
	if m.kind == skillsclient.KindCommand {
		// Codex starts a command with $, the others with /.
		if q.at.Framework == AgentFrameworkCodex {
			thing.name = "$" + thing.name
		} else {
			thing.name = "/" + thing.name
		}
		runID := pendingRunID
		if q.run != nil {
			runID = q.run.ID
		}
		// Where session-manager writes the plugin's files, the same for every harness.
		thing.root = path.Join(filepath.ToSlash(runfs.SkillsDir(runWorkspaceDir(runID))), "plugins", sessionmanager.PluginFolder(p.plugin.Name))
		thing.path = thing.root + "/" + oneLine(p.part.File)
	}
	return thing, nil
}

func (m *pluginMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	parts, err := m.parts(ctx, q)
	if err != nil {
		return nil, "", err
	}
	kind := MentionCommand
	if m.kind == skillsclient.KindAgent {
		kind = MentionSubagent
	}
	var out []Mentionable
	for _, p := range parts {
		name, title := sessionmanager.CleanField(p.part.Name), pluginTitle(p.plugin)
		if !matches(text, name, title, p.id()) {
			continue
		}
		out = append(out, Mentionable{Kind: kind, ID: p.id(), Label: name, Detail: title, Unavailable: p.unavailable})
	}
	return out, "", nil
}
