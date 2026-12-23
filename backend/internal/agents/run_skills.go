package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Run skills (docs/adr/2026-11-26-skill-bundles.md, Decisions 5, 6 and 8).

// runSkillResolver resolves an agent's bundles to the skills a run starts with.
// The skills-service client implements it.
type runSkillResolver interface {
	ResolveRunSkills(ctx context.Context, tenantID, harness string, bundles []string) (skillsclient.RunSkills, error)
}

// SetSkillResolver starts each run with the skills of its agent's bundles.
func (s *RunService) SetSkillResolver(r runSkillResolver) { s.skills = r }

// runSkills is what a run starts with: the manifests to deliver, the record
// kept on the run without manifests, and the digest key of each delivered skill
// and plugin.
type runSkills struct {
	deliver []sessionmanager.SessionSkill
	plugins []sessionmanager.SessionPlugin
	record  json.RawMessage
	keys    []string
}

// Why keelgate-agents records a run's skills as not delivered: skills-service did
// not answer, or a skill holds a name an earlier skill holds.
const (
	skillsUnavailable  = "skills_unavailable"
	skillDuplicateName = "duplicate_name"
)

// resolveRunSkills resolves at's bundles and what repos hold. A failed call starts the run with no
// skills and records skills_unavailable. A skill session-manager would not
// write, for its name or a file path, or for a name an earlier skill holds, is
// recorded as not delivered with why.
func (s *RunService) resolveRunSkills(ctx context.Context, at AgentType, runID string, repos ...skillsclient.RepositoryRef) runSkills {
	out := runSkills{keys: []string{}}
	if s.skills == nil || len(at.Bundles) == 0 && len(repos) == 0 {
		return out
	}
	resolved := skillsclient.RunSkills{Bundles: []skillsclient.RunBundle{}, Skills: []skillsclient.RunSkill{}}
	var err error
	if len(at.Bundles) > 0 {
		resolved, err = s.skills.ResolveRunSkills(ctx, at.TenantID, string(at.Framework), at.Bundles)
	}
	if err != nil {
		s.logger.Warn(ctx, "skill resolution failed, the run starts without skills",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		resolved = skillsclient.RunSkills{Bundles: []skillsclient.RunBundle{}, Skills: []skillsclient.RunSkill{}, Error: skillsUnavailable}
		for _, slug := range at.Bundles {
			resolved.Bundles = append(resolved.Bundles, skillsclient.RunBundle{Slug: slug, Skills: []skillsclient.SkillRef{}})
		}
		out.keys = []string{skillsUnavailable}
	}
	s.addRepositoryPlugins(ctx, at, runID, &resolved, repos)
	delivered := s.acceptRunSkills(ctx, runID, at, &resolved)
	out.deliver, out.plugins = delivered.deliver, delivered.plugins
	out.keys = append(out.keys, delivered.keys...)
	slices.Sort(out.keys)
	// Marshal cannot fail: the record holds only strings, numbers and slices of them.
	out.record, _ = json.Marshal(resolved)
	return out
}

// acceptRunSkills picks what session-manager gets of resolved and turns resolved
// into the run's record. The composer's list reads the same form before a run.
func (s *RunService) acceptRunSkills(ctx context.Context, runID string, at AgentType, resolved *skillsclient.RunSkills) runSkills {
	var out runSkills
	plugins, pluginKeys, refused := s.acceptRunPlugins(ctx, runID, resolved)
	out.plugins, out.keys = plugins, pluginKeys
	names := newSkillNames(string(at.Framework), plugins, resolved.Skills)
	if !at.repositoryContentOn() {
		names.wrapLoose(plugins)
	}
	for i, skill := range resolved.Skills {
		// A skill of a refused plugin would read the files of another one.
		if skill.Error == "" && skill.Plugin != "" {
			skill.Error = refused[pluginRef(skill)]
		}
		if skill.Error == "" {
			deliver := sessionmanager.SessionSkill{Name: skill.Name, Marketplace: skill.Marketplace, Path: skill.Path, Commit: skill.Commit,
				Bundles: skill.Bundles, Plugin: skill.Plugin, Files: sessionFiles(skill.Files)}
			if skill.Error = names.reject(deliver); skill.Error == "" {
				skill.Load = names.take(deliver)
				skill.Digest = manifestDigest(deliver.Files)
				out.deliver = append(out.deliver, deliver)
				out.keys = append(out.keys, skill.Marketplace+":"+skill.Path+"@"+skill.Commit)
			} else {
				s.logger.Warn(ctx, "bundle skill left out of the run", logging.Field{Key: "run_id", Value: runID},
					logging.Field{Key: "marketplace", Value: skill.Marketplace}, logging.Field{Key: "path", Value: skill.Path},
					logging.Field{Key: "reason", Value: skill.Error})
			}
		}
		skill.Files = nil
		resolved.Skills[i] = skill
	}
	return out
}

// sessionFiles is a manifest in session-manager's wire form.
func sessionFiles(files []skillsclient.SkillFile) []sessionmanager.SkillFile {
	out := make([]sessionmanager.SkillFile, len(files))
	for i, f := range files {
		out[i] = sessionmanager.SkillFile{Path: f.Path, Size: f.Size, SHA: f.SHA, Executable: f.Executable}
	}
	return out
}

// manifestDigest names a manifest by the SHA-256 of its files in path order.
func manifestDigest(files []sessionmanager.SkillFile) string {
	lines := make([]string, len(files))
	for i, f := range files {
		lines[i] = fmt.Sprintf("%s\x00%s\x00%t", f.Path, f.SHA, f.Executable)
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// checkReason is the reason code of an error of a session-manager Check, or "".
func checkReason(err error) string {
	switch {
	case errors.Is(err, sessionmanager.ErrSkillName):
		return sessionmanager.ErrSkillName.Error()
	case errors.Is(err, sessionmanager.ErrSkillPath):
		return sessionmanager.ErrSkillPath.Error()
	}
	return ""
}
