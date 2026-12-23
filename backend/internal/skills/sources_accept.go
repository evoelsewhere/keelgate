package skills

// Accepting a draft merges what was chosen into the source in one
// transaction, with its bundles and events.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// AcceptRequest is the body of POST /v1/skill-drafts/{id}/accept. An update
// draft takes no choice: it is accepted whole.
type AcceptRequest struct {
	// Slug and Name apply to a new source.
	Slug   string `json:"slug,omitempty"`
	Name   string `json:"name,omitempty"`
	Origin string `json:"origin,omitempty"`
	Follow *bool  `json:"follow,omitempty"`
	// Plugins is what was chosen. A preview without plugins may leave it out.
	Plugins []PluginChoice `json:"plugins,omitempty"`
	// Bundle makes one bundle of every chosen skill.
	Bundle *BundleChoice `json:"bundle,omitempty"`
}

// PluginChoice takes a plugin whole, or the skills at these paths.
type PluginChoice struct {
	Name   string   `json:"name"`
	Skills []string `json:"skills,omitempty"`
	// Bundle false makes no bundle of a plugin taken whole.
	Bundle *bool `json:"bundle,omitempty"`
}

// BundleChoice names a bundle to make.
type BundleChoice struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// AcceptedBundle is a bundle an accept made.
type AcceptedBundle struct {
	Slug   string `json:"slug"`
	Plugin string `json:"plugin,omitempty"`
	Skills int    `json:"skills"`
}

// AcceptResponse is the response of an accept.
type AcceptResponse struct {
	Source SourceDetail `json:"source"`
	// Bundles lists the bundles made. Bundles that were updated are in Source.
	Bundles  []AcceptedBundle `json:"bundles"`
	Warnings []string         `json:"warnings"`
}

// chosenUnit is a unit of a draft with the choice made of it.
type chosenUnit struct {
	draftUnit
	whole  bool
	bundle bool
	skills []draftSkill
}

// choose applies the request to the draft.
func choose(data draftData, req AcceptRequest) ([]chosenUnit, error) {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalidSource}, args...)...)
	}
	choices := req.Plugins
	switch {
	case data.Update:
		choices = nil
		for _, u := range data.Units {
			choices = append(choices, PluginChoice{Name: u.Name})
		}
	case len(choices) == 0 && len(data.Units) == 1:
		choices = []PluginChoice{{Name: data.Units[0].Name}}
	case len(choices) == 0:
		return nil, invalid("choose at least one plugin")
	}
	var out []chosenUnit
	external := 0
	seen := map[string]bool{}
	for _, c := range choices {
		i := slices.IndexFunc(data.Units, func(u draftUnit) bool { return u.Name == c.Name })
		if i < 0 || seen[c.Name] {
			return nil, invalid("the preview has no plugin %q, or it is chosen twice", c.Name)
		}
		seen[c.Name] = true
		u := data.Units[i]
		if u.Reason != "" {
			return nil, invalid("plugin %q cannot be imported: %s", u.Name, u.Reason)
		}
		// Only what was previewed is stored.
		if !u.Read {
			return nil, invalid("open plugin %q before importing it", u.Name)
		}
		if !data.sameRepository(u) {
			external++
		}
		cu := chosenUnit{draftUnit: u, whole: c.Skills == nil, bundle: u.Plugin && c.Skills == nil && !data.Update && (c.Bundle == nil || *c.Bundle)}
		for _, k := range u.Skills {
			if k.importable() && (c.Skills == nil || slices.Contains(c.Skills, k.Path)) {
				cu.skills = append(cu.skills, k)
			}
		}
		for _, p := range c.Skills {
			if !slices.ContainsFunc(cu.skills, func(k draftSkill) bool { return k.Path == p }) {
				return nil, invalid("plugin %q has no importable skill at %q", u.Name, p)
			}
		}
		if len(cu.skills) == 0 && !data.Update {
			return nil, invalid("plugin %q has no skill that can be imported", u.Name)
		}
		out = append(out, cu)
	}
	if external > maxExternalPlugins && !data.Update {
		return nil, invalid("one import takes up to %d plugins from other repositories", maxExternalPlugins)
	}
	return out, nil
}

// merge adds the chosen units to state. An update, and a plugin taken whole
// from a repository, also remove the skills the plugin no longer has; those
// are marked and kept until no bundle holds them. It returns the content of
// the chosen files by SHA.
func merge(state *SourceState, data draftData, chosen []chosenUnit, actor Actor, now time.Time) error {
	for _, u := range chosen {
		prev, existed := state.plugin(u.Name)
		// A later update keeps the choice: a plugin taken whole stays whole.
		whole := u.whole
		if data.Update {
			whole = prev.Whole
		} else if existed {
			whole = whole || prev.Whole
		}
		p := SourcePlugin{
			Name: u.Name, Description: u.Description, IsPlugin: u.Plugin, Whole: whole,
			Owner: u.Owner, Repo: u.Repo, Folder: u.Folder, Ref: u.Ref, Pinned: u.Pinned,
			Commit: u.Commit, LatestCommit: u.Commit, LeftOut: u.LeftOut,
		}
		if existed {
			state.Plugins[slices.IndexFunc(state.Plugins, func(o SourcePlugin) bool { return o.Name == u.Name })] = p
		} else {
			state.Plugins = append(state.Plugins, p)
		}

		kept := u.skills
		if data.Update && !prev.Whole {
			kept = slices.DeleteFunc(slices.Clone(kept), func(k draftSkill) bool {
				old, ok := state.skill(k.Path)
				return !ok || !slices.Contains(old.Plugins, u.Name)
			})
		}
		present := map[string]bool{}
		for _, k := range kept {
			present[k.Path] = true
		}
		if data.Kind != kindUpload && (data.Update || u.whole) {
			for i := range state.Skills {
				old := &state.Skills[i]
				if present[old.Path] || !slices.Contains(old.Plugins, u.Name) {
					continue
				}
				old.Plugins = slices.DeleteFunc(slices.Clone(old.Plugins), func(n string) bool { return n == u.Name })
				old.Removed = len(old.Plugins) == 0
			}
		}
		repository := ""
		if u.Owner != "" {
			repository = u.Owner + "/" + u.Repo
		}
		for _, k := range kept {
			next := SourceSkill{
				Path: k.Path, Plugins: []string{u.Name}, Name: k.Name, Title: k.Title, Description: k.Description, Version: k.Version,
				Tags: k.Tags, Tools: k.Tools, ManualOnly: k.ManualOnly, BodyStart: k.BodyStart,
				Repository: repository, Commit: u.Commit, UpdatedBy: actor.ID, UpdatedByName: actor.Name, UpdatedAt: now, Files: k.Files,
			}
			i := slices.IndexFunc(state.Skills, func(o SourceSkill) bool { return o.Path == k.Path })
			if i < 0 {
				state.Skills = append(state.Skills, next)
				continue
			}
			old := state.Skills[i]
			// One path names one skill. Another repository cannot take it over,
			// except an upload, which replaces by name.
			if data.Kind != kindUpload && old.Repository != repository && !old.Removed && !slices.Contains(old.Plugins, u.Name) {
				return fmt.Errorf("%w: %q is already a skill of %s", ErrSourceConflict, k.Path, old.Repository)
			}
			for _, n := range old.Plugins {
				if !slices.Contains(next.Plugins, n) {
					next.Plugins = append(next.Plugins, n)
				}
			}
			// An unchanged skill keeps who accepted it and when.
			if len(fileChanges(old.Files, next.Files)) == 0 {
				next.UpdatedBy, next.UpdatedByName, next.UpdatedAt = old.UpdatedBy, old.UpdatedByName, old.UpdatedAt
			}
			state.Skills[i] = next
		}
	}
	slices.SortFunc(state.Skills, func(a, b SourceSkill) int { return strings.Compare(a.Path, b.Path) })
	return nil
}

// members are the paths of the current skills of a plugin, up to what a bundle holds.
func members(state SourceState, plugin string) []SkillRef {
	var out []SkillRef
	for _, k := range state.Skills {
		if !k.Removed && slices.Contains(k.Plugins, plugin) && len(out) < maxBundleSkills {
			out = append(out, SkillRef{Marketplace: state.Slug, Path: k.Path})
		}
	}
	return out
}

// Accept imports the choice of a draft, or accepts its update.
func (s *SourceService) Accept(ctx context.Context, tenantID string, actor Actor, id string, req AcceptRequest) (AcceptResponse, error) {
	if err := s.writable(tenantID); err != nil {
		return AcceptResponse{}, err
	}
	out := AcceptResponse{Bundles: []AcceptedBundle{}, Warnings: []string{}}
	var slug string
	err := s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		d, err := s.store.GetDraft(ctx, tenantID, actor.ID, id)
		if err != nil {
			return err
		}
		slug, err = s.accept(ctx, tenantID, actor, d, req, &out)
		if err != nil {
			return err
		}
		return s.store.DeleteDraft(ctx, id)
	})
	if err != nil {
		return AcceptResponse{}, err
	}
	// The accept is committed, so a failed read must not answer as a failure.
	if out.Source, err = s.Get(ctx, tenantID, slug); err != nil {
		s.logger.Warn(ctx, "failed to read an accepted skill source", logging.Field{Key: "slug", Value: slug}, logging.Field{Key: "error", Value: err.Error()})
		out.Source = SourceDetail{SourceSummary: s.linked(SourceSummary{Slug: slug}), Plugins: []SourcePluginView{}, Skills: []SourceSkillView{}, Bundles: []SourceBundleView{}}
	}
	return out, nil
}

// base returns the source an accept starts from, which must be as the preview saw it.
func (s *SourceService) base(ctx context.Context, tenantID string, actor Actor, data draftData, req AcceptRequest, now time.Time) (SourceState, bool, error) {
	slug := data.Slug
	if data.SourceVersion == 0 && data.Kind != kindUpload && req.Slug != "" {
		slug = req.Slug
	}
	if _, declared := s.declared.Find(tenantID, slug); declared {
		return SourceState{}, false, fmt.Errorf("%w: a declared Marketplace has the slug %q", ErrSourceConflict, slug)
	}
	state, err := s.store.GetSource(ctx, tenantID, slug)
	switch {
	case errors.Is(err, ErrSourceNotFound):
		if data.SourceVersion > 0 {
			return SourceState{}, false, fmt.Errorf("%w: the source was removed, start the preview again", ErrSourceConflict)
		}
	case err != nil:
		return SourceState{}, false, err
	case data.SourceVersion == 0:
		return SourceState{}, false, fmt.Errorf("%w: the slug %q is taken", ErrSourceConflict, slug)
	case state.Version != data.SourceVersion:
		return SourceState{}, false, fmt.Errorf("%w: the source changed, start the preview again", ErrSourceConflict)
	default:
		return state, false, nil
	}
	if !slugPattern.MatchString(slug) {
		return SourceState{}, false, fmt.Errorf("%w: slug must be a lowercase DNS label", ErrInvalidSource)
	}
	if reservedSlug(slug) && data.Kind != kindUpload {
		return SourceState{}, false, fmt.Errorf("%w: the slug %q is reserved for the console, choose another", ErrInvalidSource, slug)
	}
	name := data.Name
	if req.Name != "" && data.Kind != kindUpload {
		name = req.Name
	}
	return SourceState{Source: Source{
		ID: uuid.NewString(), TenantID: tenantID, Slug: slug, Kind: data.Kind, Name: clipRunes(name, maxBundleName), Origin: data.Origin,
		Owner: data.Owner, Repo: data.Repo, Folder: data.Folder, Ref: data.Ref, Integration: data.Integration, Catalog: data.Catalog,
		CreatedBy: actor.ID, CreatedByName: actor.Name, CreatedAt: now,
	}}, true, nil
}

func (s *SourceService) accept(ctx context.Context, tenantID string, actor Actor, d draft, req AcceptRequest, out *AcceptResponse) (string, error) {
	data := d.Data
	now := time.Now().UTC().Truncate(time.Microsecond)
	chosen, err := choose(data, req)
	if err != nil {
		return "", err
	}
	state, created, err := s.base(ctx, tenantID, actor, data, req, now)
	if err != nil {
		return "", err
	}
	before := sourceEntity(state)
	switch req.Origin {
	case "":
	case originInternal, originExternal:
		state.Origin = req.Origin
	default:
		return "", fmt.Errorf("%w: origin is internal or external", ErrInvalidSource)
	}
	if req.Follow != nil {
		state.Follow = *req.Follow
	}
	if state.Follow && (state.Origin != originInternal || state.Kind == kindUpload) {
		return "", fmt.Errorf("%w: only a source that belongs to your organization can follow its branch", ErrInvalidSource)
	}
	if data.Integration != "" {
		state.Integration = data.Integration
	}
	if err := merge(&state, data, chosen, actor, now); err != nil {
		return "", err
	}

	bundles, err := s.store.SourceBundles(ctx, tenantID, state.Slug, state.ID)
	if err != nil {
		return "", err
	}
	// The bundles made from a plugin follow it, unless a person edited them.
	next := map[string][]SkillRef{}
	for _, b := range bundles {
		if b.SourceID != state.ID || b.Plugin == "" || b.Edited {
			continue
		}
		if p, ok := state.plugin(b.Plugin); ok && p.Whole {
			// A bundle holds at least one skill, so an emptied plugin leaves it.
			if m := members(state, b.Plugin); len(m) > 0 {
				next[b.ID] = m
			}
		}
	}
	held := map[string]bool{}
	for _, b := range bundles {
		refs, ok := next[b.ID]
		if !ok {
			refs = b.Skills
		}
		for _, ref := range refs {
			if ref.Marketplace == state.Slug {
				held[ref.Path] = true
			}
		}
	}
	state.Skills = slices.DeleteFunc(state.Skills, func(k SourceSkill) bool { return k.Removed && !held[k.Path] })

	current := 0
	var mdBytes int64
	for _, k := range state.Skills {
		if !k.Removed {
			current++
		}
		if len(k.Files) > 0 {
			mdBytes += k.Files[0].Size
		}
	}
	if over(current, s.limits.SkillsPerMarketplace) {
		return "", fmt.Errorf("%w: %d skills, over skillsPerMarketplace (%d)", ErrInvalidSource, current, s.limits.SkillsPerMarketplace)
	}
	if over(mdBytes, s.limits.SkillMdBytesPerMarketplace) {
		return "", fmt.Errorf("%w: the SKILL.md files are over skillMdBytesPerMarketplace (%d)", ErrInvalidSource, s.limits.SkillMdBytesPerMarketplace)
	}

	if data.Commit != "" {
		state.Commit, state.LatestCommit, state.CheckError = data.Commit, data.Commit, ""
		for i, p := range state.Plugins {
			if slices.ContainsFunc(chosen, func(u chosenUnit) bool { return u.Name == p.Name }) {
				continue
			}
			own := strings.EqualFold(p.Owner, state.Owner) && strings.EqualFold(p.Repo, state.Repo) && !p.Pinned && p.Ref == state.Ref
			switch {
			// An update leaves a plugin it could not read as it is, and is done with it.
			case data.Update && own:
				state.Plugins[i].Commit, state.Plugins[i].LatestCommit = data.Commit, data.Commit
			case data.Update:
				state.Plugins[i].LatestCommit = p.Commit
			// A plugin that was not taken now stays at its commit, with an update waiting.
			case own:
				state.Plugins[i].LatestCommit = data.Commit
			}
		}
	}
	// A plugin the catalog dropped is no longer checked once it has no skill left.
	if data.Update && state.Catalog != "" {
		state.Plugins = slices.DeleteFunc(state.Plugins, func(p SourcePlugin) bool {
			return !slices.ContainsFunc(state.Skills, func(k SourceSkill) bool { return slices.Contains(k.Plugins, p.Name) })
		})
	}
	state.UpdatedBy, state.UpdatedByName, state.UpdatedAt = actor.ID, actor.Name, now
	state.Version++
	state.ContentVersion = contentVersion(state.Skills)

	blobs, err := s.chosenBlobs(ctx, d.ID, chosen)
	if err != nil {
		return "", err
	}
	if err := s.store.SaveSource(ctx, state, blobs, s.tenantBytes); err != nil {
		return "", err
	}
	for _, b := range bundles {
		if refs, ok := next[b.ID]; ok {
			if err := s.store.SetBundleSkills(ctx, b, refs); err != nil {
				return "", err
			}
		}
	}
	if err := s.createBundles(ctx, state, chosen, bundles, req.Bundle, out); err != nil {
		return "", err
	}

	after := sourceEntity(state)
	if created {
		return state.Slug, s.store.Publish(ctx, sourceEvent(events.SkillSourceCreated, tenantID, after, nil))
	}
	changed := events.Changed(before, after)
	if len(changed) == 0 {
		return state.Slug, nil
	}
	return state.Slug, s.store.Publish(ctx, sourceEvent(events.SkillSourceUpdated, tenantID, after, changed))
}

// chosenBlobs reads from the draft the files of the chosen skills. Every SHA
// must be there: a file is never taken from anywhere else.
func (s *SourceService) chosenBlobs(ctx context.Context, draftID string, chosen []chosenUnit) (map[string][]byte, error) {
	want := map[string]bool{}
	for _, u := range chosen {
		for _, k := range u.skills {
			for _, f := range k.Files {
				want[f.SHA] = true
			}
		}
	}
	shas := make([]string, 0, len(want))
	for sha := range want {
		shas = append(shas, sha)
	}
	blobs, err := s.store.DraftBlobs(ctx, draftID, shas)
	if err != nil {
		return nil, err
	}
	if len(blobs) != len(shas) {
		return nil, fmt.Errorf("the draft holds %d of %d files", len(blobs), len(shas))
	}
	return blobs, nil
}

// createBundles makes a bundle of each plugin taken whole that has none yet,
// and the one the request names.
func (s *SourceService) createBundles(ctx context.Context, state SourceState, chosen []chosenUnit, existing []Bundle, asked *BundleChoice, out *AcceptResponse) error {
	create := func(b Bundle, plugin string) error {
		if err := validateBundle(b); err != nil {
			return err
		}
		if err := s.store.CreateSourceBundle(ctx, b); err != nil {
			return err
		}
		out.Bundles = append(out.Bundles, AcceptedBundle{Slug: b.Slug, Plugin: plugin, Skills: len(b.Skills)})
		return nil
	}
	for _, u := range chosen {
		if !u.bundle || slices.ContainsFunc(existing, func(b Bundle) bool { return b.SourceID == state.ID && b.Plugin == u.Name }) {
			continue
		}
		slug, err := s.bundleSlug(ctx, state.TenantID, state.Slug, u.Name)
		if err != nil {
			return err
		}
		refs := members(state, u.Name)
		if len(u.skills) > maxBundleSkills {
			out.Warnings = append(out.Warnings, fmt.Sprintf("the bundle of %s holds its first %d skills", u.Name, maxBundleSkills))
		}
		if err := create(Bundle{
			TenantID: state.TenantID, Slug: slug, Name: clipRunes(u.Name, maxBundleName), Description: clipRunes(u.Description, maxBundleDescription),
			Skills: refs, Source: declarative.SourceAPI, SourceID: state.ID, Plugin: u.Name,
		}, u.Name); err != nil {
			return err
		}
	}
	if asked == nil {
		return nil
	}
	b := Bundle{TenantID: state.TenantID, Slug: asked.Slug, Name: asked.Name, Skills: []SkillRef{}, Source: declarative.SourceAPI}
	for _, u := range chosen {
		for _, k := range u.skills {
			if ref := (SkillRef{Marketplace: state.Slug, Path: k.Path}); !slices.Contains(b.Skills, ref) {
				b.Skills = append(b.Skills, ref)
			}
		}
	}
	return create(b, "")
}

// bundleSlug is the plugin's name, with the source's slug in front when that
// is taken.
func (s *SourceService) bundleSlug(ctx context.Context, tenantID, source, plugin string) (string, error) {
	base := slugOf(plugin)
	candidates := []string{base, slugOf(source + "-" + plugin)}
	for n := 2; n < 100; n++ {
		candidates = append(candidates, fmt.Sprintf("%s-%d", slugOf(source+"-"+plugin), n))
	}
	for _, slug := range candidates {
		taken, err := s.store.BundleSlugTaken(ctx, tenantID, slug)
		if err != nil || !taken {
			return slug, err
		}
	}
	return "", fmt.Errorf("%w: no bundle slug is free for %q", ErrSourceConflict, plugin)
}

func sourceEntity(s SourceState) events.SkillSourcePayload {
	p := events.SkillSourcePayload{
		ID: s.ID, Slug: s.Slug, Name: s.Name, Kind: s.Kind, Origin: s.Origin, Repository: s.Repository(), Ref: s.Ref,
		Commit: s.Commit, LatestCommit: s.LatestCommit, ContentVersion: s.ContentVersion, Follow: s.Follow, Skills: []string{},
	}
	for _, k := range s.Skills {
		if !k.Removed {
			p.Skills = append(p.Skills, k.Name)
		}
	}
	return p
}

func sourceEvent(t events.Type, tenantID string, p events.SkillSourcePayload, changed []string) events.Event {
	return events.Event{Type: t, Tenant: tenantID, Subject: "skill-sources/" + p.Slug, Entity: p, Changed: changed}
}
