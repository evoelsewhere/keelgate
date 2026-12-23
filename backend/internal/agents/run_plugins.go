package agents

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Run plugins (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, Decision 6).
// A plugin's servers reach the harness through session-manager only: they never
// join the agent's MCP servers or its grant.

// pluginRef names the plugin a skill came with.
func pluginRef(s skillsclient.RunSkill) skillsclient.PluginRef {
	return skillsclient.PluginRef{Source: s.PluginSource, Name: s.Plugin}
}

// acceptRunPlugins picks the plugins session-manager gets and turns resolved's
// plugins into their record form, without files and components. The first of
// two plugins whose names give one folder, in bundle order, wins. It also returns why each
// refused plugin was refused, so that its skills are left out with it.
func (s *RunService) acceptRunPlugins(ctx context.Context, runID string, resolved *skillsclient.RunSkills) (deliver []sessionmanager.SessionPlugin, keys []string, refused map[skillsclient.PluginRef]string) {
	names := map[string]bool{}
	refused = map[skillsclient.PluginRef]string{}
	for i, p := range resolved.Plugins {
		if p.Error == "" {
			session := sessionmanager.SessionPlugin{Source: p.Source, Name: p.Name, Version: p.Version, Commit: p.Commit,
				Origin: p.Origin, Repository: p.Repository, Bundles: p.Bundles, Files: sessionFiles(p.Files), Components: p.Components, Options: p.Options}
			if p.Error = pluginRejection(session, names); p.Error == "" {
				names[sessionmanager.PluginFolder(p.Name)] = true
				p.Digest = manifestDigest(session.Files)
				files := session.PartFiles()
				for j, part := range p.Parts {
					if c := slices.IndexFunc(p.Components, func(c skillsclient.Component) bool { return c.ID == part.ID }); c >= 0 {
						p.Parts[j].File = cmp.Or(files[sessionmanager.PartKey(p.Components[c])], p.Components[c].File)
					}
				}
				deliver = append(deliver, session)
				keys = append(keys, pluginKey(p))
			} else {
				refused[skillsclient.PluginRef{Source: p.Source, Name: p.Name}] = p.Error
				s.logger.Warn(ctx, "bundle plugin left out of the run", logging.Field{Key: "run_id", Value: runID},
					logging.Field{Key: "source", Value: p.Source}, logging.Field{Key: "plugin", Value: p.Name},
					logging.Field{Key: "reason", Value: p.Error})
			}
		}
		if p.Error != "" {
			// The service's parts say what it offered, not what the run got.
			for j := range p.Parts {
				p.Parts[j].Status, p.Parts[j].Note = skillsclient.PartUnused, "The plugin was not given to the run."
			}
		}
		if p.Parts == nil {
			p.Parts = []skillsclient.RunPart{}
		}
		p.Files, p.Components, p.Options = nil, nil, nil
		resolved.Plugins[i] = p
	}
	return deliver, keys, refused
}

// pluginRejection is the reason code session-manager would not write p for, or "".
func pluginRejection(p sessionmanager.SessionPlugin, names map[string]bool) string {
	if reason := checkReason(p.Check()); reason != "" {
		return reason
	}
	if names[sessionmanager.PluginFolder(p.Name)] {
		return skillDuplicateName
	}
	return ""
}

// pluginKey is a delivered plugin in the agent config digest. It names what the
// run gets: the files, the components with their accepted programs, the option
// values, and what became of each part for this harness. It is read before p loses its components.
func pluginKey(p skillsclient.RunPlugin) string {
	components := slices.SortedFunc(slices.Values(p.Components), func(a, b skillsclient.Component) int { return cmp.Compare(a.ID, b.ID) })
	parts := make([][2]string, len(p.Parts))
	for i, part := range p.Parts {
		parts[i] = [2]string{part.ID, part.Status}
	}
	slices.SortFunc(parts, func(a, b [2]string) int { return cmp.Compare(a[0], b[0]) })
	// Marshal cannot fail: components and parts hold only strings, numbers, bools and slices of them.
	content, _ := json.Marshal([]any{p.Digest, components, parts, p.Options})
	sum := sha256.Sum256(content)
	return "plugin:" + p.Source + "/" + p.Name + "@" + hex.EncodeToString(sum[:])
}
