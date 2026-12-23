package skills

// Changing, removing and checking sources.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// UpdateSourceRequest is the body of PUT /v1/skill-sources/{slug}. Version is
// the version the change was made against. A nil field is left unchanged.
type UpdateSourceRequest struct {
	Version int64   `json:"version"`
	Name    *string `json:"name,omitempty"`
	Origin  *string `json:"origin,omitempty"`
	Ref     *string `json:"ref,omitempty"`
	Follow  *bool   `json:"follow,omitempty"`
}

// stored returns ErrDeclaredSource for a slug that files declare.
func (s *SourceService) stored(tenantID, slug string) error {
	if _, ok := s.declared.Find(tenantID, slug); ok {
		return ErrDeclaredSource
	}
	return nil
}

// Update changes the name, origin, reference or follow of a source.
func (s *SourceService) Update(ctx context.Context, tenantID string, actor Actor, slug string, req UpdateSourceRequest) (SourceDetail, error) {
	if err := s.writable(tenantID); err != nil {
		return SourceDetail{}, err
	}
	if err := s.stored(tenantID, slug); err != nil {
		return SourceDetail{}, err
	}
	// The reference is resolved before the lock: it is a call to GitHub.
	var latest string
	if req.Ref != nil {
		state, err := s.store.GetSource(ctx, tenantID, slug)
		if err != nil {
			return SourceDetail{}, err
		}
		if state.Kind == kindUpload {
			return SourceDetail{}, fmt.Errorf("%w: uploads have no reference", ErrInvalidSource)
		}
		token, err := s.token(ctx, tenantID, state.Integration, state.Owner, state.Repo)
		if err != nil {
			return SourceDetail{}, err
		}
		refs, err := s.refs(ctx, token, state.Owner, state.Repo)
		if err != nil {
			return SourceDetail{}, err
		}
		var ok bool
		if latest, ok = refs.Commit(*req.Ref); !ok {
			return SourceDetail{}, fmt.Errorf("%w: no branch, tag or commit %q", ErrRepositoryNotFound, *req.Ref)
		}
	}
	err := s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, err := s.store.GetSource(ctx, tenantID, slug)
		if err != nil {
			return err
		}
		if state.Version != req.Version {
			return fmt.Errorf("%w: the source changed, read it again", ErrSourceConflict)
		}
		before := sourceEntity(state)
		if req.Name != nil {
			if *req.Name == "" || len([]rune(*req.Name)) > maxBundleName {
				return fmt.Errorf("%w: name must be 1 to %d characters", ErrInvalidSource, maxBundleName)
			}
			state.Name = *req.Name
		}
		if req.Origin != nil {
			if *req.Origin != originInternal && *req.Origin != originExternal {
				return fmt.Errorf("%w: origin is internal or external", ErrInvalidSource)
			}
			state.Origin = *req.Origin
		}
		if req.Ref != nil {
			// The plugins of the repository follow the new reference.
			for i, p := range state.Plugins {
				if strings.EqualFold(p.Owner, state.Owner) && strings.EqualFold(p.Repo, state.Repo) && !p.Pinned {
					state.Plugins[i].Ref, state.Plugins[i].LatestCommit = *req.Ref, latest
				}
			}
			state.Ref, state.LatestCommit = *req.Ref, latest
		}
		if req.Follow != nil {
			state.Follow = *req.Follow
		}
		if state.Follow && (state.Origin != originInternal || state.Kind == kindUpload) {
			return fmt.Errorf("%w: only a source that belongs to your organization can follow its branch", ErrInvalidSource)
		}
		changed := events.Changed(before, sourceEntity(state))
		if len(changed) == 0 {
			return nil
		}
		state.Version++
		state.UpdatedBy, state.UpdatedByName, state.UpdatedAt = actor.ID, actor.Name, time.Now().UTC()
		if err := s.store.SaveSource(ctx, state, nil, 0); err != nil {
			return err
		}
		return s.store.Publish(ctx, sourceEvent(events.SkillSourceUpdated, tenantID, sourceEntity(state), changed))
	})
	if err != nil {
		return SourceDetail{}, err
	}
	return s.Get(ctx, tenantID, slug)
}

// inUse refuses a removal of skills that match while a bundle holds one.
func (s *SourceService) inUse(ctx context.Context, state SourceState, match func(path string) bool) error {
	bundles, err := s.store.SourceBundles(ctx, state.TenantID, state.Slug, state.ID)
	if err != nil {
		return err
	}
	var holders []string
	for _, b := range bundles {
		if slices.ContainsFunc(b.Skills, func(r SkillRef) bool { return r.Marketplace == state.Slug && match(r.Path) }) {
			holders = append(holders, b.Slug)
		}
	}
	if len(holders) > 0 {
		return &SourceInUseError{Bundles: holders}
	}
	return nil
}

// Delete removes a source that no bundle holds a skill of.
func (s *SourceService) Delete(ctx context.Context, tenantID, slug string) error {
	if err := s.writable(tenantID); err != nil {
		return err
	}
	if err := s.stored(tenantID, slug); err != nil {
		return err
	}
	return s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, err := s.store.GetSource(ctx, tenantID, slug)
		if err != nil {
			return err
		}
		if err := s.inUse(ctx, state, func(string) bool { return true }); err != nil {
			return err
		}
		if err := s.store.DeleteSource(ctx, tenantID, state.ID); err != nil {
			return err
		}
		return s.store.Publish(ctx, sourceEvent(events.SkillSourceDeleted, tenantID, sourceEntity(state), nil))
	})
}

// DeleteUpload removes one uploaded skill, and the uploads source with the last.
func (s *SourceService) DeleteUpload(ctx context.Context, tenantID string, actor Actor, name string) error {
	if err := s.writable(tenantID); err != nil {
		return err
	}
	if err := s.stored(tenantID, UploadsSlug); err != nil {
		return err
	}
	return s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, err := s.store.GetSource(ctx, tenantID, UploadsSlug)
		if err != nil {
			return err
		}
		if _, ok := state.skill(name); !ok {
			return ErrSkillNotFound
		}
		if err := s.inUse(ctx, state, func(p string) bool { return p == name }); err != nil {
			return err
		}
		before := sourceEntity(state)
		state.Skills = slices.DeleteFunc(state.Skills, func(k SourceSkill) bool { return k.Path == name })
		if len(state.Skills) == 0 {
			if err := s.store.DeleteSource(ctx, tenantID, state.ID); err != nil {
				return err
			}
			return s.store.Publish(ctx, sourceEvent(events.SkillSourceDeleted, tenantID, before, nil))
		}
		state.Version++
		state.UpdatedBy, state.UpdatedByName, state.UpdatedAt = actor.ID, actor.Name, time.Now().UTC()
		state.ContentVersion = contentVersion(state.Skills)
		if err := s.store.SaveSource(ctx, state, nil, 0); err != nil {
			return err
		}
		after := sourceEntity(state)
		return s.store.Publish(ctx, sourceEvent(events.SkillSourceUpdated, tenantID, after, events.Changed(before, after)))
	})
}

// CheckResponse is the response of POST /v1/skill-sources/{slug}/check. Draft
// is the preview of the update, null when the source is up to date.
type CheckResponse struct {
	Source SourceSummary `json:"source"`
	Draft  *DraftView    `json:"draft"`
}

// Check looks for a newer version of a source and starts its preview.
func (s *SourceService) Check(ctx context.Context, tenantID string, actor Actor, slug string) (CheckResponse, error) {
	if err := s.writable(tenantID); err != nil {
		return CheckResponse{}, err
	}
	if err := s.stored(tenantID, slug); err != nil {
		return CheckResponse{}, err
	}
	state, err := s.look(ctx, tenantID, slug)
	// One repository that cannot be read does not hold back the others.
	if err != nil && !state.UpdateAvailable {
		return CheckResponse{}, err
	}
	out := CheckResponse{Source: summaryOf(state.Source)}
	// The summary was read before the check.
	out.Source.UpdateAvailable, out.Source.LatestCommit = state.UpdateAvailable, state.LatestCommit
	out.Source.CheckedAt, out.Source.CheckError = state.CheckedAt, state.CheckError
	if !state.UpdateAvailable {
		return out, nil
	}
	view, err := s.updateDraft(ctx, actor, state)
	if err != nil {
		return CheckResponse{}, err
	}
	out.Draft = &view
	return out, nil
}

// look reads the newest commits of a source, records them and the failure of
// the read, and records an event for a newly waiting update.
func (s *SourceService) look(ctx context.Context, tenantID, slug string) (SourceState, error) {
	state, err := s.store.GetSource(ctx, tenantID, slug)
	if err != nil {
		return SourceState{}, err
	}
	if state.Kind == kindUpload {
		return SourceState{}, fmt.Errorf("%w: uploads have no newer version", ErrInvalidSource)
	}
	before := waiting(state)
	lookErr := s.latest(ctx, &state)
	state.CheckError = ""
	if lookErr != nil {
		state.CheckError = checkMessage(lookErr)
	}
	now := time.Now().UTC()
	state.CheckedAt = &now
	state.UpdateAvailable = updateAvailable(state.Source, state.Plugins)
	err = s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		if err := s.store.RecordCheck(ctx, state); err != nil {
			return err
		}
		after := waiting(state)
		if after == "" || after == before {
			return nil
		}
		return s.store.PublishOnce(ctx, state.ID+" "+after, sourceEvent(events.SkillSourceUpdateAvailable, tenantID, sourceEntity(state), nil))
	})
	if err != nil {
		return SourceState{}, err
	}
	return state, lookErr
}

// waiting names the commits that wait to be accepted, "" for none.
func waiting(state SourceState) string {
	var out []string
	if state.LatestCommit != state.Commit {
		out = append(out, state.LatestCommit)
	}
	for _, p := range state.Plugins {
		if p.LatestCommit != p.Commit {
			out = append(out, p.Name+"@"+p.LatestCommit)
		}
	}
	return strings.Join(out, " ")
}

// latest sets the newest commit of the source and of each plugin.
func (s *SourceService) latest(ctx context.Context, state *SourceState) error {
	listed := map[string]source.Refs{}
	commit := func(owner, repo, ref, token string) (string, error) {
		key := strings.ToLower(owner + "/" + repo)
		refs, ok := listed[key]
		if !ok {
			var err error
			if refs, err = s.refs(ctx, token, owner, repo); err != nil {
				return "", err
			}
			listed[key] = refs
		}
		sha, ok := refs.Commit(ref)
		if !ok {
			return "", fmt.Errorf("%w: %s/%s has no %q", ErrRepositoryNotFound, owner, repo, ref)
		}
		return sha, nil
	}
	token, err := s.token(ctx, state.TenantID, state.Integration, state.Owner, state.Repo)
	if err != nil {
		return err
	}
	latest, err := commit(state.Owner, state.Repo, state.Ref, token)
	if err != nil {
		return err
	}
	state.LatestCommit = latest
	var failed error
	for i, p := range state.Plugins {
		own := strings.EqualFold(p.Owner, state.Owner) && strings.EqualFold(p.Repo, state.Repo)
		switch {
		case p.Pinned:
		case own && p.Ref == state.Ref:
			state.Plugins[i].LatestCommit = latest
		default:
			var with string
			if own {
				with = token
			}
			sha, err := commit(p.Owner, p.Repo, p.Ref, with)
			if err != nil {
				failed = errors.Join(failed, err)
				continue
			}
			state.Plugins[i].LatestCommit = sha
		}
	}
	return failed
}

// checkMessage is what a source's page says about a failed check. It carries no
// upstream text.
func checkMessage(err error) string {
	if e := apiError(err); e.StatusCode < 500 || e.Code != "internal_error" {
		return e.Message
	}
	return "The check failed."
}

// updateDraft previews the newest version of what a source holds.
func (s *SourceService) updateDraft(ctx context.Context, actor Actor, state SourceState) (DraftView, error) {
	data := draftData{
		Kind: state.Kind, Slug: state.Slug, Name: state.Name, Origin: state.Origin, Owner: state.Owner, Repo: state.Repo,
		Folder: state.Folder, Ref: state.Ref, Integration: state.Integration, Commit: state.LatestCommit, Catalog: state.Catalog,
		SourceVersion: state.Version, Update: true,
	}
	token, err := s.token(ctx, state.TenantID, state.Integration, state.Owner, state.Repo)
	if err != nil {
		return DraftView{}, err
	}
	tree, err := s.tree(ctx, token, state.Owner, state.Repo, data.Commit, state.Folder)
	if err != nil {
		return DraftView{}, err
	}
	blobs := map[string][]byte{}
	if state.Catalog == "" {
		var keep string
		if len(state.Plugins) > 0 {
			// The unit keeps its name, whatever the folder or manifest says now.
			keep = state.Plugins[0].Name
		}
		unit, err := s.repositoryUnit(ctx, state.TenantID, data, tree, blobs, keep)
		if err != nil {
			return DraftView{}, err
		}
		data.Units = []draftUnit{unit}
		return s.insertDraft(ctx, state.TenantID, actor, data, blobs)
	}
	catalogs := source.Catalogs(tree, s.repos.Host())
	i := slices.IndexFunc(catalogs, func(c source.Catalog) bool { return c.Path == state.Catalog })
	if i < 0 {
		return DraftView{}, fmt.Errorf("%w: the repository no longer has the catalog %s", ErrInvalidSource, state.Catalog)
	}
	data.Format = catalogs[i].Format
	for _, p := range state.Plugins {
		j := slices.IndexFunc(catalogs[i].Plugins, func(e source.Entry) bool { return e.Name == p.Name })
		if j < 0 {
			// The catalog dropped the plugin, so its skills are removed.
			unit := draftUnit{Name: p.Name, Description: p.Description, Plugin: p.IsPlugin, Owner: p.Owner, Repo: p.Repo, Folder: p.Folder, Ref: p.Ref, Commit: data.Commit, Read: true}
			if err := s.compare(ctx, state.TenantID, data, &unit); err != nil {
				return DraftView{}, err
			}
			data.Units = append(data.Units, unit)
			continue
		}
		unit := catalogUnit(data, catalogs[i].Plugins[j])
		if unit.Reason != "" {
			// An entry that cannot be read any more leaves the plugin as it is.
			continue
		}
		if !data.sameRepository(unit) && !unit.Pinned && strings.EqualFold(unit.Owner, p.Owner) && strings.EqualFold(unit.Repo, p.Repo) && unit.Ref == p.Ref {
			unit.Commit = p.LatestCommit
		}
		read, err := s.readUnit(ctx, state.TenantID, data, unit, tree, blobs)
		if err != nil {
			// A plugin whose own repository is gone stays as it was accepted.
			if !data.sameRepository(unit) && errors.Is(err, ErrRepositoryNotFound) {
				continue
			}
			return DraftView{}, err
		}
		data.Units = append(data.Units, read)
	}
	return s.insertDraft(ctx, state.TenantID, actor, data, blobs)
}

const (
	// sourceCheckInterval is how often a source is checked, with a fifth of spread.
	sourceCheckInterval = 6 * time.Hour
	sourceCheckTick     = time.Minute
	sourceChecksPerTick = 20
)

// systemActor is who accepts the update of a source that follows its branch.
var systemActor = Actor{ID: "skills-service", Name: "skills-service"}

// Run checks the sources that are due and drops expired drafts until ctx ends.
func (s *SourceService) Run(ctx context.Context) {
	// A spread start, so replicas do not tick together.
	timer := time.NewTimer(rand.N(sourceCheckTick)) // #nosec G404 -- check jitter is not security-sensitive
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.tick(ctx)
		timer.Reset(sourceCheckTick)
	}
}

func (s *SourceService) tick(ctx context.Context) {
	if err := s.store.DeleteExpiredDrafts(ctx); err != nil {
		s.logger.Warn(ctx, "failed to delete expired skill drafts", logging.Field{Key: "error", Value: err.Error()})
	}
	due, err := s.store.ClaimDueSources(ctx, sourceCheckInterval, sourceChecksPerTick)
	if err != nil {
		s.logger.Warn(ctx, "failed to claim skill sources to check", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	// A plain group: one source that fails does not cancel the others.
	var g errgroup.Group
	g.SetLimit(sourceReads)
	for _, src := range due {
		g.Go(func() error {
			checkCtx, cancel := context.WithTimeout(ctx, crawlTimeout)
			defer cancel()
			if err := s.scheduled(checkCtx, src.TenantID, src.Slug); err != nil {
				s.logger.Warn(checkCtx, "skill source check failed", logging.Field{Key: "tenant", Value: src.TenantID},
					logging.Field{Key: "source", Value: src.Slug}, logging.Field{Key: "error", Value: err.Error()})
			}
			return nil
		})
	}
	_ = g.Wait()
}

// scheduled checks one source and accepts the update of one that follows its branch.
func (s *SourceService) scheduled(ctx context.Context, tenantID, slug string) error {
	if _, declared := s.declared.Find(tenantID, slug); declared {
		return nil
	}
	state, err := s.look(ctx, tenantID, slug)
	if err != nil && !state.UpdateAvailable {
		return err
	}
	if !state.UpdateAvailable || !state.Follow || state.Origin != originInternal || s.writable(tenantID) != nil {
		return nil
	}
	view, err := s.updateDraft(ctx, systemActor, state)
	if err == nil {
		_, err = s.Accept(ctx, tenantID, systemActor, view.ID, AcceptRequest{})
	}
	if err != nil {
		state.CheckError = checkMessage(err)
		return errors.Join(err, s.store.RecordCheck(ctx, state))
	}
	return nil
}
