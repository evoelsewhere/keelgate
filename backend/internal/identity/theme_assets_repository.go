package identity

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// PostgresThemeAssetRepository stores theme_assets.
type PostgresThemeAssetRepository struct {
	pool *storage.Pool
}

// NewPostgresThemeAssetRepository returns the repository on pool.
func NewPostgresThemeAssetRepository(pool *storage.Pool) *PostgresThemeAssetRepository {
	return &PostgresThemeAssetRepository{pool: pool}
}

// lock lets one transaction at a time change the files. Each changes many rows, in no order, and an upload counts them.
func (r *PostgresThemeAssetRepository) lock(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('theme-assets', 0))`); err != nil {
		return fmt.Errorf("lock theme assets: %w", err)
	}
	return nil
}

// sweep removes the files no saved theme has named for a day. A person uploads before they save, and can take back a
// return to the default theme. Asset hides a file after the day, and its row stays for an hour more: the console looks
// for the files of a theme and then saves it, and a file it found must not go in between.
func (r *PostgresThemeAssetRepository) sweep(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM theme_assets WHERE unused_since < NOW() - INTERVAL '25 hours'`); err != nil {
		return fmt.Errorf("remove unused theme assets: %w", err)
	}
	return nil
}

// Save stores a file and calls record in the same transaction. A file that is stored already waits a day more and
// records nothing.
func (r *PostgresThemeAssetRepository) Save(ctx context.Context, asset ThemeAsset, actor string, record func(ctx context.Context) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := r.lock(ctx); err != nil {
			return err
		}
		if err := r.sweep(ctx); err != nil {
			return err
		}
		tag, err := r.pool.Exec(ctx, `
			UPDATE theme_assets SET unused_since = CASE WHEN unused_since IS NULL THEN NULL ELSE NOW() END WHERE name = $1`, asset.Name)
		if err != nil {
			return fmt.Errorf("keep theme asset: %w", err)
		}
		if tag.RowsAffected() > 0 {
			return nil
		}
		var unused int
		if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM theme_assets WHERE unused_since IS NOT NULL`).Scan(&unused); err != nil {
			return fmt.Errorf("count unused theme assets: %w", err)
		}
		if unused >= maxUnusedThemeAssets {
			return ErrThemeAssetsFull
		}
		if _, err := r.pool.Exec(ctx, `
			INSERT INTO theme_assets (name, content, content_type, uploaded_by)
			VALUES ($1, $2, $3, $4)`, asset.Name, asset.Content, asset.ContentType, actor); err != nil {
			return fmt.Errorf("store theme asset: %w", err)
		}
		return record(ctx)
	})
}

// Use marks the files the saved theme names, starts the wait of the others, and removes those that waited long enough.
// It runs in the transaction of ctx, which saves the theme.
func (r *PostgresThemeAssetRepository) Use(ctx context.Context, names []string) error {
	if err := r.lock(ctx); err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `
		UPDATE theme_assets
		SET unused_since = CASE WHEN name = ANY($1) THEN NULL ELSE COALESCE(unused_since, NOW()) END`, names); err != nil {
		return fmt.Errorf("mark theme assets: %w", err)
	}
	return r.sweep(ctx)
}

// Asset returns a stored file, unless no saved theme has named it for a day.
func (r *PostgresThemeAssetRepository) Asset(ctx context.Context, name string) (ThemeAsset, error) {
	asset := ThemeAsset{Name: name}
	err := r.pool.QueryRow(ctx, `
		SELECT content, content_type FROM theme_assets
		WHERE name = $1 AND (unused_since IS NULL OR unused_since >= NOW() - INTERVAL '24 hours')`, name).Scan(&asset.Content, &asset.ContentType)
	if errors.Is(err, pgx.ErrNoRows) {
		return ThemeAsset{}, ErrThemeAssetUnknown
	}
	if err != nil {
		return ThemeAsset{}, fmt.Errorf("read theme asset: %w", err)
	}
	return asset, nil
}
