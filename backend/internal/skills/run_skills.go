package skills

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The run resolution API (docs/adr/2026-11-26-skill-bundles.md, Decision 5).

// Why a skill is not delivered to a run: its Marketplace could not be read, its
// own files could not be read, or it would take the run past runSkillBytes.
const (
	skillMarketplaceUnavailable = codeMarketplaceUnavailable
	skillUnavailable            = "skill_unavailable"
	skillTooLarge               = "too_large"
)

// RunSkillsRequest is the body of POST /internal/v1/runs/skills.
type RunSkillsRequest struct {
	TenantID string   `json:"tenant_id"`
	Bundles  []string `json:"bundles"`
	// Harness is the agent's, which decides the parts of a plugin it gets.
	Harness string `json:"harness"`
}

// RunSkillsResponse lists each bundle of the request that exists, with its
// skills, each distinct skill once with its manifest, and each plugin.
type RunSkillsResponse struct {
	Bundles []RunBundle              `json:"bundles"`
	Skills  []RunSkill               `json:"skills"`
	Plugins []skillsclient.RunPlugin `json:"plugins"`
}

// RunBundle is one bundle a run starts with and the skills of it that resolved.
type RunBundle = skillsclient.RunBundle

// RunSkill is one skill a run starts with. Files is its manifest: each file of
// the skill folder, SKILL.md first, with its size, mode and Git blob SHA. A
// skill not delivered carries Error and no files.
type RunSkill struct {
	Marketplace string         `json:"marketplace"`
	Path        string         `json:"path"`
	Name        string         `json:"name,omitempty"`
	Commit      string         `json:"commit,omitempty"`
	Bundles     []string       `json:"bundles"`
	Files       []manifestFile `json:"files,omitempty"`
	Error       string         `json:"error,omitempty"`
	// Plugin and PluginSource name the plugin the skill came with.
	Plugin       string `json:"plugin,omitempty"`
	PluginSource string `json:"pluginSource,omitempty"`
}

// ServeRun resolves the bundles of a run and passes the result to write within
// one of runResolutions slots, so the response is held in memory by at most
// that many requests at once.
func (s *BundleService) ServeRun(ctx context.Context, tenantID, harness string, slugs []string, write func(RunSkillsResponse)) error {
	if s.runSlots != nil {
		if err := s.runSlots.Acquire(ctx, 1); err != nil {
			return err
		}
		defer s.runSlots.Release(1)
	}
	out, err := s.ResolveRun(ctx, tenantID, harness, slugs)
	if err != nil {
		return err
	}
	write(out)
	return nil
}

// ResolveRun resolves the bundles of a run to their skills and plugins. A
// missing bundle, a removed Marketplace and a skill the Marketplace no longer
// serves are left out. Skills count against runSkillBytes in bundle then item
// order, then the other files of the plugins. harness decides the parts of a
// plugin the run gets, and is claude-code when empty.
func (s *BundleService) ResolveRun(ctx context.Context, tenantID, harness string, slugs []string) (RunSkillsResponse, error) {
	all, err := s.store.BundlesBySlug(ctx, tenantID, slugs)
	if err != nil {
		return RunSkillsResponse{}, err
	}
	var bundles []Bundle
	for _, slug := range slugs {
		if i := slices.IndexFunc(all, func(b Bundle) bool { return b.Slug == slug }); i >= 0 && !slices.ContainsFunc(bundles, func(b Bundle) bool { return b.Slug == slug }) {
			bundles = append(bundles, all[i])
		}
	}
	items, err := s.runItems(ctx, tenantID, cmp.Or(harness, harnesses.Default), bundles)
	if err != nil {
		return RunSkillsResponse{}, err
	}
	resolved, err := s.catalog.resolveRun(ctx, tenantID, items.refs, s.runs.SkillBytes)
	if err != nil {
		return RunSkillsResponse{}, err
	}
	out := RunSkillsResponse{Bundles: []RunBundle{}, Skills: []RunSkill{}, Plugins: items.plugins}
	for _, ref := range items.refs {
		if skill, ok := resolved[ref]; ok {
			skill.Bundles = items.holders[ref]
			if p, ok := items.pluginOf[ref]; ok {
				skill.Plugin, skill.PluginSource = p.Name, p.Source
			}
			out.Skills = append(out.Skills, skill)
		}
	}
	capPlugins(out.Plugins, out.Skills, s.runs.SkillBytes)
	for _, b := range bundles {
		rb := RunBundle{Slug: b.Slug, Name: b.Name, Skills: []SkillRef{}}
		for _, ref := range items.ofBundle[b.Slug] {
			if _, ok := resolved[ref]; ok {
				rb.Skills = append(rb.Skills, ref)
			}
		}
		out.Bundles = append(out.Bundles, rb)
	}
	return out, nil
}

// runItems is what the bundles of a run hold.
type runItems struct {
	// refs is each distinct skill, in bundle then item order.
	refs     []SkillRef
	holders  map[SkillRef][]string
	pluginOf map[SkillRef]PluginRef
	ofBundle map[string][]SkillRef
	plugins  []skillsclient.RunPlugin
}

func (s *BundleService) runItems(ctx context.Context, tenantID, harness string, bundles []Bundle) (runItems, error) {
	out := runItems{
		holders: map[SkillRef][]string{}, pluginOf: map[SkillRef]PluginRef{}, ofBundle: map[string][]SkillRef{},
		plugins: []skillsclient.RunPlugin{},
	}
	add := func(b Bundle, ref SkillRef) {
		if slices.Contains(out.ofBundle[b.Slug], ref) {
			return
		}
		out.ofBundle[b.Slug] = append(out.ofBundle[b.Slug], ref)
		if out.holders[ref] == nil {
			out.refs = append(out.refs, ref)
		}
		out.holders[ref] = append(out.holders[ref], b.Slug)
	}
	set := newPluginSet(s.plugins, tenantID)
	index := map[PluginRef]int{}
	for _, b := range bundles {
		for _, ref := range b.Skills {
			add(b, ref)
		}
		for _, ref := range b.Plugins {
			state, p, ok, err := set.find(ctx, ref)
			if err != nil {
				return runItems{}, err
			}
			i, seen := index[ref]
			if !seen {
				i = len(out.plugins)
				index[ref] = i
				if ok {
					out.plugins = append(out.plugins, runPlugin(state, p, harness))
				} else {
					s.logMissingPlugin(ctx, tenantID, ref)
					out.plugins = append(out.plugins, skillsclient.RunPlugin{
						Source: ref.Source, Name: ref.Name, Bundles: []string{}, Parts: []skillsclient.RunPart{}, Error: pluginUnavailable,
					})
				}
			}
			out.plugins[i].Bundles = append(out.plugins[i].Bundles, b.Slug)
			if !ok {
				continue
			}
			for _, k := range pluginSkills(state, p.Name) {
				skill := SkillRef{Marketplace: ref.Source, Path: k.Path}
				if _, has := out.pluginOf[skill]; !has {
					out.pluginOf[skill] = ref
				}
				add(b, skill)
			}
		}
	}
	return out, nil
}

// errManifestMissing is a skill whose manifest was evicted before its commit's summaries.
var errManifestMissing = errors.New("skill manifest not cached")

// resolveRun reads every file of each ref at its Marketplace's served commit,
// from the cache or else from GitHub. A ref whose Marketplace or own read
// fails is marked marketplace_unavailable or skill_unavailable. Sizes come from
// the manifests, so a ref that would take the run past limit bytes, in refs
// order, is too_large before any file is read. Redis failing fails the call.
func (s *Service) resolveRun(ctx context.Context, tenantID string, refs []SkillRef, limit int64) (map[SkillRef]RunSkill, error) {
	ms, byMarketplace, err := s.bundleMarketplaces(ctx, tenantID, refs)
	if err != nil {
		return nil, err
	}
	indexes, errs := s.readIndexes(ctx, ms)
	out := make(map[SkillRef]RunSkill, len(refs))
	manifests := make(map[SkillRef]*skillManifest, len(refs))
	for i, m := range ms {
		var paths []string
		var got []*skillManifest
		if errs[i] == nil {
			for _, ref := range byMarketplace[m.Slug] {
				if _, ok := indexes[i].cat.find(ref.Path); ok {
					paths = append(paths, ref.Path)
				}
			}
			indexes[i], got, errs[i] = s.readManifests(ctx, m, indexes[i], paths)
		}
		if err := errs[i]; err != nil {
			if !isMarketplaceFailure(err) {
				return nil, err
			}
			for _, ref := range byMarketplace[m.Slug] {
				out[ref] = RunSkill{Marketplace: ref.Marketplace, Path: ref.Path, Error: skillMarketplaceUnavailable}
			}
			continue
		}
		for j, p := range paths {
			ref := SkillRef{Marketplace: m.Slug, Path: p}
			summary, _ := indexes[i].cat.find(p)
			out[ref] = RunSkill{Marketplace: m.Slug, Path: p, Name: summary.Name, Commit: indexes[i].head.SHA}
			manifests[ref] = got[j]
		}
	}

	s.capRun(ctx, tenantID, refs, manifests, limit, out)
	for ref, skill := range out {
		if skill.Error == "" {
			skill.Files = manifests[ref].Files
			out[ref] = skill
		}
	}
	return out, nil
}

// capRun marks, in refs order, each resolved skill whose manifest is missing
// skill_unavailable and each that would take the run past limit bytes too_large.
func (s *Service) capRun(ctx context.Context, tenantID string, refs []SkillRef, manifests map[SkillRef]*skillManifest, limit int64, out map[SkillRef]RunSkill) {
	var total int64
	for _, ref := range refs {
		skill, ok := out[ref]
		if !ok || skill.Error != "" {
			continue
		}
		switch man := manifests[ref]; {
		case man == nil:
			s.logger.Warn(ctx, "failed to read a skill for a run", logging.Field{Key: "tenant", Value: tenantID},
				logging.Field{Key: "marketplace", Value: ref.Marketplace}, logging.Field{Key: "path", Value: ref.Path},
				logging.Field{Key: "error", Value: errManifestMissing.Error()})
			skill.Commit, skill.Error = "", skillUnavailable
		case over(total+man.size(), limit):
			skill.Commit, skill.Error = "", skillTooLarge
		default:
			total += man.size()
			continue
		}
		out[ref] = skill
	}
}

// BlobsRequest is the body of POST /internal/v1/blobs: the bundles a run
// starts with and, per skill of them, the commit and folder its manifest was
// resolved at and the blob SHAs wanted. A skill may want no SHAs: the request
// still checks the run may use it.
type BlobsRequest = skillsclient.BlobsRequest

// BlobSkill names the files wanted of one skill by blob SHA.
type BlobSkill = skillsclient.BlobSkill

// BlobsResponse maps each requested blob SHA to its content: text as it is, and
// content that is not UTF-8 in base64, which a JSON string cannot hold.
type BlobsResponse struct {
	Blobs   map[string]string `json:"blobs"`
	Encoded map[string][]byte `json:"encoded,omitempty"`
}

var (
	// ErrBlobsTooLarge is a blob request past runSkillBytes, maxBlobSkills or
	// the bundles one agent holds.
	ErrBlobsTooLarge = errors.New("the request names more files, skills or bundles than one run holds")
	// ErrInvalidBlobsRequest is a blob request that names one skill at one commit twice.
	ErrInvalidBlobsRequest = errors.New("the request names a skill twice")
	// ErrBundleForbidden is a blob request naming a bundle the caller may not use.
	ErrBundleForbidden = errors.New("the agent may not use this skill bundle")
)

const (
	// A run may need multiple requests.
	maxBlobSkills = skillsclient.MaxBlobSkills
	// maxBlobsBody bounds the body of a blob request.
	maxBlobsBody = skillsclient.MaxBlobsBody
)

// checkBlobsRequest refuses a request past maxBlobSkills or the bundles one
// agent holds, or that names one skill at one commit twice.
func checkBlobsRequest(req BlobsRequest) error {
	if len(req.Skills)+len(req.Plugins) > maxBlobSkills || len(req.Bundles) > v1alpha1.MaxAgentBundles {
		return fmt.Errorf("%w: %d skills, %d plugins, %d bundles", ErrBlobsTooLarge, len(req.Skills), len(req.Plugins), len(req.Bundles))
	}
	held := map[[3]string]bool{}
	for _, want := range req.Plugins {
		key := [3]string{want.Source, want.Commit, want.Name}
		if held[key] {
			return fmt.Errorf("%w: plugin %s at %s", ErrInvalidBlobsRequest, want.Name, want.Commit)
		}
		held[key] = true
	}
	seen := map[[3]string]bool{}
	for _, want := range req.Skills {
		key := [3]string{want.Marketplace, want.Commit, want.Path}
		if seen[key] {
			return fmt.Errorf("%w: %s at %s", ErrInvalidBlobsRequest, want.Path, want.Commit)
		}
		seen[key] = true
	}
	return nil
}

// blobs returns the content of each SHA req names of the tenant. A SHA is
// served only when the tenant's manifest of that skill at that commit lists
// it; any other, another tenant's included, is ErrFileNotFound. A Marketplace
// that fails closed fails the request. The files together stay within limit.
func (s *Service) blobs(ctx context.Context, tenantID string, req BlobsRequest, limit int64) (map[string]string, error) {
	if err := checkBlobsRequest(req); err != nil {
		return nil, err
	}
	out := map[string]string{}
	checked := map[string]bool{}
	var total int64
	for _, want := range req.Skills {
		m, ok, err := s.registry.Find(ctx, tenantID, want.Marketplace)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrFileNotFound
		}
		if !checked[m.Slug] {
			if _, err = s.head(ctx, m); err != nil {
				return nil, err
			}
			checked[m.Slug] = true
		}
		files, err := s.listedFiles(ctx, m, want)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if total += f.Size; over(total, limit) {
				return nil, ErrBlobsTooLarge
			}
		}
		contents, errs, err := s.readFiles(ctx, m, files)
		if err != nil {
			return nil, err
		}
		for i, f := range files {
			if errs[i] != nil {
				return nil, errs[i]
			}
			out[f.SHA] = contents[i]
		}
	}
	return out, nil
}

// listedFiles returns the files want names, each of which the tenant's
// manifest of that skill at that commit must list.
func (s *Service) listedFiles(ctx context.Context, m *Marketplace, want BlobSkill) ([]manifestFile, error) {
	manifests, err := s.cache.GetManifests(ctx, m, want.Commit, []string{want.Path})
	if err != nil {
		return nil, err
	}
	if manifests[0] == nil {
		return nil, fmt.Errorf("%w: no manifest of %s at %s", ErrFileNotFound, want.Path, want.Commit)
	}
	listed := map[string]manifestFile{}
	for _, f := range manifests[0].Files {
		listed[f.SHA] = f
	}
	files := make([]manifestFile, 0, len(want.SHAs))
	for _, sha := range want.SHAs {
		f, ok := listed[sha]
		if !ok {
			return nil, fmt.Errorf("%w: %s is not in the manifest", ErrFileNotFound, sha)
		}
		files = append(files, f)
	}
	return files, nil
}

// ServeBlobs reads the files req names of the tenant and passes them to write
// within one of runResolutions slots, so at most that many requests hold
// their files at once. The caller has checked the run may use each bundle req
// names; a skill or plugin none of them holds is ErrFileNotFound.
func (s *BundleService) ServeBlobs(ctx context.Context, reader BlobReader, req BlobsRequest, write func(BlobsResponse)) error {
	tenantID := reader.TenantID
	if s.runSlots != nil {
		if err := s.runSlots.Acquire(ctx, 1); err != nil {
			return err
		}
		defer s.runSlots.Release(1)
	}
	set := newPluginSet(s.plugins, tenantID)
	snapshot := map[string]string{}
	req, err := s.snapshotFiles(ctx, reader, req, snapshot)
	if err != nil {
		return err
	}
	if err = s.checkHeld(ctx, set, tenantID, req); err != nil {
		return err
	}
	contents, err := s.catalog.blobs(ctx, tenantID, req, s.runs.SkillBytes)
	if err != nil {
		return err
	}
	maps.Copy(contents, snapshot)
	if err := s.pluginBlobs(ctx, set, tenantID, req, contents); err != nil {
		return err
	}
	out := BlobsResponse{Blobs: map[string]string{}}
	for sha, content := range contents {
		if utf8.ValidString(content) {
			out.Blobs[sha] = content
			continue
		}
		if out.Encoded == nil {
			out.Encoded = map[string][]byte{}
		}
		out.Encoded[sha] = []byte(content)
	}
	write(out)
	return nil
}

// pluginBlobs adds to contents the plugin files req names. A SHA is served only
// when the accepted version of that plugin at that commit lists it.
func (s *BundleService) pluginBlobs(ctx context.Context, set *pluginSet, tenantID string, req BlobsRequest, contents map[string]string) error {
	var total int64
	for _, c := range contents {
		total += int64(len(c))
	}
	var shas []string
	for _, want := range req.Plugins {
		state, p, ok, err := set.find(ctx, PluginRef{Source: want.Source, Name: want.Name})
		if err != nil {
			return err
		}
		if !ok || state.ContentVersion != want.Commit {
			return fmt.Errorf("%w: no plugin %s at %s", ErrFileNotFound, want.Name, want.Commit)
		}
		for _, sha := range want.SHAs {
			size, ok := fileSize(p.Files, sha)
			if !ok {
				return fmt.Errorf("%w: %s is not a file of %s", ErrFileNotFound, sha, want.Name)
			}
			if _, have := contents[sha]; have || slices.Contains(shas, sha) {
				continue
			}
			if total += size; over(total, s.runs.SkillBytes) {
				return ErrBlobsTooLarge
			}
			shas = append(shas, sha)
		}
	}
	if len(shas) == 0 {
		return nil
	}
	blobs, err := s.plugins.Blobs(ctx, tenantID, shas)
	if err != nil {
		return err
	}
	for _, sha := range shas {
		data, ok := blobs[sha]
		if !ok {
			return fmt.Errorf("%w: %s is no longer stored", ErrFileNotFound, sha)
		}
		contents[sha] = string(data)
	}
	return nil
}

// fileSize is the size of the file with this SHA, ok false when none has it.
func fileSize(files []manifestFile, sha string) (int64, bool) {
	i := slices.IndexFunc(files, func(f manifestFile) bool { return f.SHA == sha })
	if i < 0 {
		return 0, false
	}
	return files[i].Size, true
}

// checkHeld refuses a skill or plugin that no bundle req names holds.
func (s *BundleService) checkHeld(ctx context.Context, set *pluginSet, tenantID string, req BlobsRequest) error {
	all, err := s.store.BundlesBySlug(ctx, tenantID, req.Bundles)
	if err != nil {
		return err
	}
	bundles := slices.DeleteFunc(all, func(b Bundle) bool { return !slices.Contains(req.Bundles, b.Slug) })
	held := map[SkillRef]bool{}
	plugins := map[PluginRef]bool{}
	for _, b := range bundles {
		for _, ref := range b.Skills {
			held[ref] = true
		}
		for _, ref := range b.Plugins {
			plugins[ref] = true
		}
	}
	refs, err := pluginRefs(ctx, set, bundles)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		held[ref] = true
	}
	for _, want := range req.Skills {
		if !held[SkillRef{Marketplace: want.Marketplace, Path: want.Path}] {
			return fmt.Errorf("%w: no bundle of the request holds %s", ErrFileNotFound, want.Path)
		}
	}
	for _, want := range req.Plugins {
		if !plugins[PluginRef{Source: want.Source, Name: want.Name}] {
			return fmt.Errorf("%w: no bundle of the request holds plugin %s", ErrFileNotFound, want.Name)
		}
	}
	return nil
}

// runSkillResolver resolves a run's bundles. *BundleService implements it.
type runSkillResolver interface {
	ServeRun(ctx context.Context, tenantID, harness string, slugs []string, write func(RunSkillsResponse)) error
}

// handleRunSkills resolves the bundles of a run that keelgate-agents is starting.
func (c *InternalController) handleRunSkills(w http.ResponseWriter, r *http.Request) {
	var req RunSkillsRequest
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	if req.TenantID == "" {
		api.ErrorResponse(r.Context(), w, c.logger, api.ValidationError(api.ErrCodeMissingField, "tenant_id is required.", nil), nil)
		return
	}
	err := c.runs.ServeRun(r.Context(), req.TenantID, req.Harness, req.Bundles, func(out RunSkillsResponse) {
		api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
	})
	if err != nil {
		respondError(w, r, c.logger, err)
	}
}

// blobServer reads the files of a run's skills. *BundleService implements it.
type blobServer interface {
	ServeBlobs(ctx context.Context, reader BlobReader, req BlobsRequest, write func(BlobsResponse)) error
}

// BlobController serves POST /internal/v1/blobs to session-manager at a run's
// start. It verifies the platform token the enforcement proxy injects,
// admits only an agent principal, and checks skills:bundle:<slug>:use
// for each bundle the request names, as the tool-gateway checks an MCP tool's
// scope. The tenant comes from the token, never the request.
type BlobController struct {
	blobs      blobServer
	eval       policy.Evaluator
	middleware mw.MiddlewareHandler
	logger     logging.Logger
}

// NewBlobController verifies the platform token and any delegation with
// verifier and revoked, and checks bundle scopes with eval.
func NewBlobController(blobs blobServer, verifier *token.Verifier, eval policy.Evaluator, revoked mw.RevocationChecker, logger logging.Logger) *BlobController {
	return &BlobController{
		blobs: blobs,
		eval:  eval,
		middleware: mw.MiddlewareChain(
			mw.AuthMiddlewareWithRevocation(verifier, revoked, logger),
			mw.DelegationMiddlewareWithBlocklist(logger, verifier, revoked),
		),
		logger: logger,
	}
}

// GroupedBy leaves paths explicit in Boot.
func (c *BlobController) GroupedBy() string { return "" }

// Middleware verifies the platform token and the run's delegation.
func (c *BlobController) Middleware() mw.MiddlewareHandler { return c.middleware }

// Boot registers the blob route.
func (c *BlobController) Boot(mux *api.Mux) {
	mux.Handle("POST "+blobsPath, c.handleBlobs)
}

func (c *BlobController) handleBlobs(w http.ResponseWriter, r *http.Request) {
	claims, ok := token.ClaimsFromContext(r.Context())
	if !ok || claims.Keelgate.PrincipalType != token.PrincipalTypeAgent || claims.Keelgate.TenantID == "" {
		api.ErrorResponse(r.Context(), w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "Only an agent reads skill files.", nil), nil)
		return
	}
	var req BlobsRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBlobsBody)
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	err := checkBlobsRequest(req)
	if err == nil {
		err = c.authorize(r.Context(), claims, req.Bundles)
	}
	if err == nil {
		reader := BlobReader{TenantID: claims.Keelgate.TenantID, Agent: claims.Subject, RunID: mw.RunIDFromContext(r.Context())}
		err = c.blobs.ServeBlobs(r.Context(), reader, req, func(out BlobsResponse) {
			api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
		})
	}
	if err != nil {
		respondError(w, r, c.logger, err)
	}
}

// authorize checks skills:bundle:<slug>:use for each bundle. A delegated run
// holds a bundle only when its delegator does too.
func (c *BlobController) authorize(ctx context.Context, claims *token.PlatformClaims, bundles []string) error {
	for _, slug := range bundles {
		res, err := c.eval.Check(ctx, policy.CheckInput{
			Claims:       claims,
			Delegation:   policy.DelegationFromContext(ctx),
			ResourceType: "skills",
			PathSegments: []string{"bundle", slug},
			Action:       "use",
			RunID:        mw.RunIDFromContext(ctx),
		})
		if err != nil {
			return fmt.Errorf("check skill bundle %s: %w", slug, err)
		}
		if !res.Allow {
			return fmt.Errorf("%w: %s (%s)", ErrBundleForbidden, slug, res.Reason)
		}
	}
	return nil
}
