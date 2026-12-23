package skills

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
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
