package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

func testSourceState(tenant, slug string, blobs map[string][]byte) SourceState {
	now := time.Now().UTC().Truncate(time.Microsecond)
	var files []manifestFile
	for _, name := range []string{skillFileName, "a.txt"} {
		data := []byte(name + " content")
		blobs[gitblob.SHA(data)] = data
		files = append(files, manifestFile{SkillFileInfo: SkillFileInfo{Path: name, Size: int64(len(data))}, SHA: gitblob.SHA(data)})
	}
	return SourceState{
		Source: Source{
			ID: uuid.NewString(), TenantID: tenant, Slug: slug, Kind: kindRepository, Name: "Tools", Origin: originExternal,
			Owner: "acme", Repo: "tools", Commit: "c1", LatestCommit: "c1", ContentVersion: "v1", Version: 1,
			CreatedBy: "alice", CreatedAt: now, UpdatedBy: "alice", UpdatedAt: now,
		},
		Plugins: []SourcePlugin{{Name: "tools", Whole: true, Owner: "acme", Repo: "tools", Commit: "c1", LatestCommit: "c1"}},
		Skills: []SourceSkill{{
			Path: "skills/a", Plugins: []string{"tools"}, Name: "a", Title: "A", Description: "d", UpdatedBy: "alice", UpdatedAt: now, Files: files,
		}},
	}
}

func TestPostgres_SkillSources(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, bundles *BundlePostgres, pool *storage.Pool, tenant string) {
		r := NewSourcePostgres(pool)
		other := tenant + "-other"
		blobs := map[string][]byte{}
		state := testSourceState(tenant, "tools", blobs)
		second := testSourceState(other, "tools", blobs)
		save := func(s SourceState, limit int64) error {
			// A refused save must not end the transaction of the test.
			return storage.WithSavepoint(ctx, func(ctx context.Context) error {
				return r.Write(ctx, s.TenantID, func(ctx context.Context) error { return r.SaveSource(ctx, s, blobs, limit) })
			})
		}
		if err := errors.Join(save(state, 1<<20), save(second, 0)); err != nil {
			t.Fatal(err)
		}
		if err := save(testSourceState(tenant, "tools", blobs), 0); !errors.Is(err, ErrSourceConflict) {
			t.Errorf("a taken slug = %v", err)
		}
		if err := save(testSourceState(tenant, "big", blobs), 1); !errors.Is(err, ErrMarketplaceTooLarge) {
			t.Errorf("over the budget = %v", err)
		}
		got, err := r.GetSource(ctx, tenant, "tools")
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Skills) != 1 || got.SkillCount != 1 || got.UpdateAvailable || got.Skills[0].Files[0].Path != skillFileName || len(got.Plugins) != 1 {
			t.Errorf("state = %+v", got)
		}
		if _, err := r.GetSource(ctx, tenant+"-none", "tools"); !errors.Is(err, ErrSourceNotFound) {
			t.Errorf("another tenant = %v", err)
		}

		got.LatestCommit, got.Plugins[0].LatestCommit, got.CheckError = "c2", "c2", "x"
		if err := r.RecordCheck(ctx, got); err != nil {
			t.Fatal(err)
		}
		if list, err := r.ListSources(ctx, tenant); err != nil || len(list) != 1 || !list[0].UpdateAvailable || list[0].CheckError != "x" || list[0].Version != 1 {
			t.Errorf("list = %+v %v", list, err)
		}

		// A bundle of the source holds it and names it.
		err = r.Write(ctx, tenant, func(ctx context.Context) error {
			return r.CreateSourceBundle(ctx, Bundle{TenantID: tenant, Slug: "tools", Name: "Tools", SourceID: got.ID, Plugin: "tools", Skills: []SkillRef{{Marketplace: "tools", Path: "skills/a"}}})
		})
		if err != nil {
			t.Fatal(err)
		}
		held, err := r.SourceBundles(ctx, tenant, "tools", got.ID)
		if err != nil || len(held) != 1 || held[0].SourceSlug != "tools" || held[0].Plugin != "tools" || held[0].Edited {
			t.Fatalf("bundles = %+v %v", held, err)
		}
		edited, err := bundles.UpdateBundle(ctx, tenant, "tools", func(b *Bundle) error { b.Name = "Mine"; return nil })
		if err != nil || !edited.Edited {
			t.Errorf("a changed bundle = %+v %v, want it marked edited", edited, err)
		}

		// The blobs go with their last reference, per tenant.
		shas := []string{got.Skills[0].Files[0].SHA, got.Skills[0].Files[1].SHA}
		if err := r.Write(ctx, tenant, func(ctx context.Context) error { return r.DeleteSource(ctx, tenant, got.ID) }); err != nil {
			t.Fatal(err)
		}
		if left, err := r.Blobs(ctx, tenant, shas); err != nil || len(left) != 0 {
			t.Errorf("blobs after delete = %d %v", len(left), err)
		}
		if kept, err := r.Blobs(ctx, other, shas); err != nil || len(kept) != 2 {
			t.Errorf("the other tenant's blobs = %d %v", len(kept), err)
		}

		err = r.Publish(ctx, sourceEvent(events.SkillSourceDeleted, tenant, sourceEntity(got), nil))
		if types := outboxTypes(t, ctx, pool, tenant); err != nil || !slices.Contains(types, string(events.SkillSourceDeleted)) {
			t.Errorf("events = %v %v", types, err)
		}
	})
}

func TestPostgres_SkillDrafts(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, _ *BundlePostgres, pool *storage.Pool, tenant string) {
		r := NewSourcePostgres(pool)
		d := draft{ID: uuid.NewString(), TenantID: tenant, CreatedBy: "alice", Data: draftData{Slug: "s"}, ExpiresAt: time.Now().Add(time.Hour)}
		if err := r.InsertDraft(ctx, d, map[string][]byte{"sha1": []byte("x"), "empty": nil}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.GetDraft(ctx, tenant, "bob", d.ID); !errors.Is(err, ErrDraftNotFound) {
			t.Errorf("another person = %v", err)
		}
		if _, err := r.GetDraft(ctx, tenant, "alice", "not-an-id"); !errors.Is(err, ErrDraftNotFound) {
			t.Errorf("a bad id = %v", err)
		}
		updated, err := r.UpdateDraft(ctx, tenant, "alice", d.ID, func(data *draftData) (map[string][]byte, error) {
			data.Name = "n"
			return map[string][]byte{"sha2": []byte("y")}, nil
		})
		if err != nil || updated.Data.Name != "n" {
			t.Fatalf("update = %+v %v", updated, err)
		}
		if blobs, err := r.DraftBlobs(ctx, d.ID, []string{"sha1", "sha2", "empty"}); err != nil || len(blobs) != 3 {
			t.Errorf("blobs = %d %v", len(blobs), err)
		}
		old := draft{ID: uuid.NewString(), TenantID: tenant, CreatedBy: "carol", ExpiresAt: time.Now().Add(-time.Minute)}
		if err := r.InsertDraft(ctx, old, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := r.GetDraft(ctx, tenant, "carol", old.ID); !errors.Is(err, ErrDraftNotFound) {
			t.Errorf("an expired draft = %v", err)
		}
		if err := errors.Join(r.DeleteExpiredDrafts(ctx), r.DeleteDraft(ctx, d.ID)); err != nil {
			t.Fatal(err)
		}
		if _, err := r.GetDraft(ctx, tenant, "alice", d.ID); !errors.Is(err, ErrDraftNotFound) {
			t.Errorf("a deleted draft = %v", err)
		}
	})
}

func TestPostgres_ClaimDueSkillSources(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, _ *BundlePostgres, pool *storage.Pool, tenant string) {
		r := NewSourcePostgres(pool)
		blobs := map[string][]byte{}
		state := testSourceState(tenant, "tools", blobs)
		if err := r.Write(ctx, tenant, func(ctx context.Context) error { return r.SaveSource(ctx, state, blobs, 0) }); err != nil {
			t.Fatal(err)
		}
		claimed := func() bool {
			due, err := r.ClaimDueSources(ctx, time.Hour, 1000)
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(due, func(s Source) bool { return s.TenantID == tenant && s.Slug == "tools" })
		}
		if !claimed() || claimed() {
			t.Error("a new source is due once")
		}
	})
}

// A plugin's parts, files and settings round trip, its files count as
// references of blobs, and rewriting its rows keeps the settings.
func TestPostgres_SkillPlugins(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, bundles *BundlePostgres, pool *storage.Pool, tenant string) {
		r := NewSourcePostgres(pool)
		now := time.Now().UTC().Truncate(time.Microsecond)
		blobs := map[string][]byte{}
		state := testSourceState(tenant, "tools", blobs)
		binary := []byte{0, 0xff, 1}
		sha := gitblob.SHA(binary)
		blobs[sha] = binary
		state.Plugins = []SourcePlugin{{
			Name: "tools", IsPlugin: true, Whole: true, Complete: true, Title: "Tools", LeftOut: []source.Part{}, Version: "1.0.0", Format: "claude",
			AuthorName: "A", AuthorURL: "https://a.example", License: "MIT", Homepage: "h", Keywords: []string{"k"},
			ManifestPath: ".claude-plugin/plugin.json", Manifest: `{"name":"tools"}`, Readme: "README.md",
			Components: []source.Component{{ID: "command:pr", Kind: "command", Name: "pr", Command: &source.CommandPart{BodyStart: 3}}},
			Files:      []manifestFile{{SkillFileInfo: SkillFileInfo{Path: "font.bin", Size: 3, Executable: true}, SHA: sha, Binary: true}},
			Omitted:    []source.OmittedFile{{Path: "l", Reason: source.OmittedLink}},
			Options:    []source.Option{{Key: "site", Type: "string"}}, Dependencies: []source.Dependency{{Name: "other"}},
			Network: json.RawMessage(`["a.example"]`), Warnings: []string{"w"}, UpdatedBy: "alice", UpdatedByName: "Alice", UpdatedAt: now,
		}}
		state.Skills[0].Folder, state.Skills[0].Omitted = "skills/a", []source.OmittedFile{{Path: "x", Reason: "why"}}
		state.Programs = []Program{{Plugin: "tools", Component: "hook:Stop-1", Digest: "d", AcceptedBy: "alice", AcceptedByName: "Alice", AcceptedAt: now, Ended: true}}
		state.Options = []OptionValue{{Plugin: "tools", Key: "site", Value: json.RawMessage(`"eu"`), UpdatedBy: "alice", UpdatedByName: "Alice", UpdatedAt: now}}
		state.Servers = []ServerLink{{
			Plugin: "tools", Component: "mcp_server:r", Server: "linear", Digest: "d", Definition: ServerDefinition{URL: "https://a.example"},
			ConnectedBy: "alice", ConnectedByName: "Alice", ConnectedAt: now,
		}}
		save := func() {
			t.Helper()
			if err := r.Write(ctx, tenant, func(ctx context.Context) error { return r.SaveSource(ctx, state, blobs, 0) }); err != nil {
				t.Fatal(err)
			}
		}
		save()
		// A second write replaces the plugin rows.
		save()
		got, err := r.GetSource(ctx, tenant, "tools")
		if err != nil {
			t.Fatal(err)
		}
		for name, pair := range map[string][2]any{
			"plugins": {state.Plugins, got.Plugins}, "programs": {state.Programs, got.Programs}, "servers": {state.Servers, got.Servers},
			"files": {state.Skills[0].Files, got.Skills[0].Files}, "omitted": {state.Skills[0].Omitted, got.Skills[0].Omitted},
		} {
			want, _ := json.Marshal(pair[0])
			read, _ := json.Marshal(pair[1])
			if name == "plugins" || name == "programs" || name == "servers" {
				// The database answers times in its own zone.
				want, read = utcTimes(want), utcTimes(read)
			}
			if string(want) != string(read) {
				t.Errorf("%s = %s, want %s", name, read, want)
			}
		}
		if len(got.Options) != 1 || string(got.Options[0].Value) != `"eu"` || got.Skills[0].Folder != "skills/a" {
			t.Errorf("options = %+v, folder %q", got.Options, got.Skills[0].Folder)
		}
		if held, err := r.Blobs(ctx, tenant, []string{sha}); err != nil || !bytes.Equal(held[sha], binary) {
			t.Errorf("binary blob = %v %v", held, err)
		}

		if _, err := bundles.CreateBundle(ctx, Bundle{TenantID: tenant, Slug: "p", Name: "P", Skills: []SkillRef{}, Plugins: []PluginRef{{Source: "tools", Name: "tools"}}}); err != nil {
			t.Fatal(err)
		}
		held, err := r.SourceBundles(ctx, tenant, "tools", got.ID)
		if err != nil || len(held) != 1 || len(held[0].Plugins) != 1 {
			t.Errorf("bundles = %+v %v", held, err)
		}

		// The plugin's file goes with the plugin, and the settings stay until written.
		state.Plugins[0].Files = nil
		save()
		if left, err := r.Blobs(ctx, tenant, []string{sha}); err != nil || len(left) != 0 {
			t.Errorf("blob without a reference = %d %v", len(left), err)
		}
		state.Programs, state.Options, state.Servers = nil, nil, nil
		if err := r.Write(ctx, tenant, func(ctx context.Context) error { return r.SaveSettings(ctx, state) }); err != nil {
			t.Fatal(err)
		}
		if got, err = r.GetSource(ctx, tenant, "tools"); err != nil || len(got.Programs)+len(got.Options)+len(got.Servers) != 0 || len(got.Plugins) != 1 {
			t.Errorf("without settings = %+v %v", got, err)
		}
	})
}

var zonedTime = regexp.MustCompile(`"\d{4}-\d\d-\d\dT[^"]+"`)

func utcTimes(data []byte) []byte {
	return zonedTime.ReplaceAllFunc(data, func(v []byte) []byte {
		at, err := time.Parse(`"`+time.RFC3339Nano+`"`, string(v))
		if err != nil {
			return v
		}
		return []byte(at.UTC().Format(`"` + time.RFC3339Nano + `"`))
	})
}

// Postgres refuses NUL characters, and an escape in a manifest or a frontmatter
// can hold one. The import works without them.
func TestPostgres_ImportWithNULCharacters(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, _ *BundlePostgres, pool *storage.Pool, tenant string) {
		repos := newFakeRepos()
		repos.push("acme/nul", "main", map[string]string{
			".claude-plugin/plugin.json": `{"name":"nul","displayName":"N\u0000UL","description":"a\u0000b"}`,
			"commands/x.md":              "---\ndescription: \"c\\0d\"\n---\nbody",
			"hooks/hooks.json":           `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo \u0000 hi"}]}]}}`,
		})
		s := NewSourceService(NewSourcePostgres(pool), repos, fakeRepositoryTokens{}, fakeDeclared{}, fakeTenants{}, Limits{}, 0, discard())
		d, err := s.CreateDraft(ctx, tenant, alice, CreateDraftRequest{Address: "acme/nul"})
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.GetDraftPlugin(ctx, tenant, alice, d.ID, "nul")
		if err != nil {
			t.Fatal(err)
		}
		var hook ProgramChoice
		for _, c := range v.Components {
			if c.Acceptance != nil {
				hook = ProgramChoice{ID: c.ID, Digest: c.Acceptance.Digest}
			}
		}
		if _, err := s.Accept(ctx, tenant, alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "nul", Programs: []ProgramChoice{hook}}}}); err != nil {
			t.Error(err)
		}
	})
}
