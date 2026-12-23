package identity

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// A file waits a day for a theme that names it, stays while one does, and its upload rolls back with its event.
func TestPostgres_ThemeAssets(t *testing.T) {
	raw, _, _, _ := testSwitchRepos(t)
	repo := NewPostgresThemeAssetRepository(storage.NewPool(raw))
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := raw.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM theme_assets`)
	t.Cleanup(func() { exec(`DELETE FROM theme_assets`) })
	later := func() { exec(`UPDATE theme_assets SET unused_since = unused_since - INTERVAL '25 hours 1 minute'`) }

	events := 0
	record := func(context.Context) error { events++; return nil }
	logo := ThemeAsset{Name: "logo.svg", ContentType: contentTypeSVG, Content: []byte(goodSVG)}
	font := ThemeAsset{Name: "font.woff2", ContentType: contentTypeWOFF2, Content: testFont(64)}

	broken := errors.New("no event")
	if err := repo.Save(ctx, logo, "u", func(context.Context) error { return broken }); !errors.Is(err, broken) {
		t.Fatalf("Save() with a failed event = %v", err)
	}
	if _, err := repo.Asset(ctx, logo.Name); !errors.Is(err, ErrThemeAssetUnknown) {
		t.Errorf("after a failed event: %v, want no file", err)
	}
	for _, asset := range []ThemeAsset{logo, font, logo} {
		if err := repo.Save(ctx, asset, "u", record); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := repo.Asset(ctx, logo.Name); err != nil || string(got.Content) != goodSVG || got.ContentType != contentTypeSVG || events != 2 {
		t.Errorf("Asset() = %+v, %v, %d events", got, err, events)
	}

	if err := repo.Use(ctx, []string{logo.Name}); err != nil {
		t.Fatal(err)
	}
	later()
	if err := repo.Use(ctx, []string{logo.Name}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Asset(ctx, font.Name); !errors.Is(err, ErrThemeAssetUnknown) {
		t.Errorf("a file unused for a day: %v, want it removed", err)
	}

	// The default was restored: the file stays for a day, so that this can be taken back.
	if err := repo.Use(ctx, []string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Asset(ctx, logo.Name); err != nil {
		t.Errorf("right after the theme dropped it: %v", err)
	}

	exec(`INSERT INTO theme_assets (name, content, content_type) SELECT 'x' || n, '', '' FROM generate_series(1, $1::int) n`, maxUnusedThemeAssets)
	if err := repo.Save(ctx, font, "u", record); !errors.Is(err, ErrThemeAssetsFull) {
		t.Errorf("one file too many = %v, want ErrThemeAssetsFull", err)
	}
	if err := repo.Save(ctx, logo, "u", record); err != nil {
		t.Errorf("a stored file again = %v", err)
	}
	later()
	if err := repo.Save(ctx, font, "u", record); err != nil {
		t.Errorf("a day later = %v", err)
	}

	// Nobody sees a file after its day, and it is there for an hour more: a theme that was checked just before is saved.
	exec(`UPDATE theme_assets SET unused_since = NOW() - INTERVAL '24 hours 1 minute'`)
	if _, err := repo.Asset(ctx, font.Name); !errors.Is(err, ErrThemeAssetUnknown) {
		t.Errorf("a file after its day = %v, want ErrThemeAssetUnknown", err)
	}
	if err := repo.Save(ctx, logo, "u", record); err != nil {
		t.Fatal(err)
	}
	if err := repo.Use(ctx, []string{font.Name}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Asset(ctx, font.Name); err != nil {
		t.Errorf("a file the theme was saved with in that hour: %v", err)
	}
}

// Uploads and saves of the theme at the same time neither fail each other nor pass the limit.
func TestPostgres_ThemeAssetsAtOnce(t *testing.T) {
	raw, _, _, _ := testSwitchRepos(t)
	pool := storage.NewPool(raw)
	repo := NewPostgresThemeAssetRepository(pool)
	ctx := context.Background()
	if _, err := raw.Exec(ctx, `DELETE FROM theme_assets`); err != nil {
		t.Fatal(err)
	}
	const waiting = maxUnusedThemeAssets - 5
	if _, err := raw.Exec(ctx, `
		INSERT INTO theme_assets (name, content, content_type) SELECT 'x' || n, '', '' FROM generate_series(1, $1::int) n`, waiting); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = raw.Exec(context.Background(), `DELETE FROM theme_assets`) })

	var g errgroup.Group
	for i := range 20 {
		name := fmt.Sprintf("%d.svg", i)
		g.Go(func() error {
			err := repo.Save(ctx, ThemeAsset{Name: name, ContentType: contentTypeSVG, Content: []byte(goodSVG)}, "u",
				func(context.Context) error { return nil })
			if errors.Is(err, ErrThemeAssetsFull) {
				return nil
			}
			return err
		})
		g.Go(func() error {
			return storage.WithTransaction(ctx, pool, func(ctx context.Context, _ pgx.Tx) error { return repo.Use(ctx, []string{}) })
		})
	}
	if err := g.Wait(); err != nil {
		t.Errorf("at the same time: %v", err)
	}
	var stored int
	if err := raw.QueryRow(ctx, `SELECT COUNT(*) FROM theme_assets`).Scan(&stored); err != nil || stored != maxUnusedThemeAssets {
		t.Errorf("%d files are stored, %v, want %d", stored, err, maxUnusedThemeAssets)
	}
}
