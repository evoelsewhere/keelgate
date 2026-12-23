package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// SourcePostgres stores imported and uploaded skills. A write runs inside
// Write, which holds the tenant's lock, so a blob is never deleted while
// another write refers to it.
type SourcePostgres struct {
	pool *storage.Pool
}

// NewSourcePostgres returns the source repository on pool.
func NewSourcePostgres(pool *storage.Pool) *SourcePostgres {
	return &SourcePostgres{pool: pool}
}

const sourceColumns = `s.id, s.tenant_id, s.slug, s.kind, s.name, s.origin, s.owner, s.repo, s.folder, s.ref, s.integration, s.catalog,
	s.follow, s.commit_sha, s.latest_sha, s.content_version, s.checked_at, s.check_error, s.version,
	s.created_by, s.created_by_name, s.created_at, s.updated_by, s.updated_by_name, s.updated_at,
	(SELECT count(*) FROM skill_source_skills k WHERE k.source_id = s.id),
	(s.latest_sha <> '' AND s.latest_sha <> s.commit_sha) OR EXISTS (
		SELECT 1 FROM skill_source_plugins p WHERE p.source_id = s.id AND p.latest_sha <> '' AND p.latest_sha <> p.commit_sha)`

func scanSource(row pgx.Row) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.TenantID, &s.Slug, &s.Kind, &s.Name, &s.Origin, &s.Owner, &s.Repo, &s.Folder, &s.Ref, &s.Integration, &s.Catalog,
		&s.Follow, &s.Commit, &s.LatestCommit, &s.ContentVersion, &s.CheckedAt, &s.CheckError, &s.Version,
		&s.CreatedBy, &s.CreatedByName, &s.CreatedAt, &s.UpdatedBy, &s.UpdatedByName, &s.UpdatedAt,
		&s.SkillCount, &s.UpdateAvailable)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return s, fmt.Errorf("scan skill source: %w", err)
	}
	return s, err
}

// Write runs fn in a transaction that holds the tenant's skill lock.
func (r *SourcePostgres) Write(ctx context.Context, tenantID string, fn func(context.Context) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('skill_sources:' || $1, 0))`, tenantID); err != nil {
			return fmt.Errorf("lock the tenant's skill sources: %w", err)
		}
		return fn(ctx)
	})
}

// ListSources returns the tenant's sources in slug order.
func (r *SourcePostgres) ListSources(ctx context.Context, tenantID string) ([]Source, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+sourceColumns+` FROM skill_sources s WHERE s.tenant_id = $1 ORDER BY s.slug`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query skill sources: %w", err)
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read skill sources: %w", err)
	}
	return out, nil
}

// GetSource returns the tenant's source with its plugins and skills, or
// ErrSourceNotFound. Inside Write the source row stays locked.
func (r *SourcePostgres) GetSource(ctx context.Context, tenantID, slug string) (SourceState, error) {
	var out SourceState
	// One transaction, so the version and the skills read agree.
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		src, err := scanSource(r.pool.QueryRow(ctx, `SELECT `+sourceColumns+` FROM skill_sources s WHERE s.tenant_id = $1 AND s.slug = $2 FOR SHARE OF s`, tenantID, slug))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSourceNotFound
		}
		if err != nil {
			return err
		}
		out.Source = src
		if out.Plugins, err = r.plugins(ctx, src.ID); err != nil {
			return err
		}
		out.Skills, err = r.skills(ctx, src.ID)
		return err
	})
	return out, err
}

func (r *SourcePostgres) plugins(ctx context.Context, sourceID string) ([]SourcePlugin, error) {
	rows, err := r.pool.Query(ctx, `SELECT name, description, is_plugin, whole, owner, repo, folder, ref, pinned, commit_sha, latest_sha, left_out
		FROM skill_source_plugins WHERE source_id = $1 ORDER BY name`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("query skill source plugins: %w", err)
	}
	defer rows.Close()
	var out []SourcePlugin
	for rows.Next() {
		var p SourcePlugin
		var leftOut []byte
		if err := rows.Scan(&p.Name, &p.Description, &p.IsPlugin, &p.Whole, &p.Owner, &p.Repo, &p.Folder, &p.Ref, &p.Pinned, &p.Commit, &p.LatestCommit, &leftOut); err != nil {
			return nil, fmt.Errorf("scan skill source plugin: %w", err)
		}
		if err := json.Unmarshal(leftOut, &p.LeftOut); err != nil {
			return nil, fmt.Errorf("decode left out parts: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read skill source plugins: %w", err)
	}
	return out, nil
}

func (r *SourcePostgres) skills(ctx context.Context, sourceID string) ([]SourceSkill, error) {
	rows, err := r.pool.Query(ctx, `SELECT path, plugins, name, title, description, version, tags, tools, manual_only, body_start,
			repository, commit_sha, removed, updated_by, updated_by_name, updated_at
		FROM skill_source_skills WHERE source_id = $1 ORDER BY path COLLATE "C"`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("query skill source skills: %w", err)
	}
	defer rows.Close()
	var out []SourceSkill
	index := map[string]int{}
	for rows.Next() {
		var s SourceSkill
		var tags, tools []byte
		if err = rows.Scan(&s.Path, &s.Plugins, &s.Name, &s.Title, &s.Description, &s.Version, &tags, &tools, &s.ManualOnly, &s.BodyStart,
			&s.Repository, &s.Commit, &s.Removed, &s.UpdatedBy, &s.UpdatedByName, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan skill source skill: %w", err)
		}
		if err = errors.Join(json.Unmarshal(tags, &s.Tags), json.Unmarshal(tools, &s.Tools)); err != nil {
			return nil, fmt.Errorf("decode skill lists: %w", err)
		}
		index[s.Path] = len(out)
		out = append(out, s)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read skill source skills: %w", err)
	}
	files, err := r.pool.Query(ctx, `SELECT path, file, sha, size, executable FROM skill_source_files
		WHERE source_id = $1 ORDER BY path, file <> 'SKILL.md', file COLLATE "C"`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("query skill source files: %w", err)
	}
	defer files.Close()
	for files.Next() {
		var path string
		var f manifestFile
		if err := files.Scan(&path, &f.Path, &f.SHA, &f.Size, &f.Executable); err != nil {
			return nil, fmt.Errorf("scan skill source file: %w", err)
		}
		if i, ok := index[path]; ok {
			out[i].Files = append(out[i].Files, f)
		}
	}
	if err := files.Err(); err != nil {
		return nil, fmt.Errorf("read skill source files: %w", err)
	}
	return out, nil
}

// SaveSource replaces the stored state of a source and its plugins and skills.
// blobs holds the content of files the tenant may not hold yet. A blob that
// loses its last reference is deleted, and tenantBytes caps what the tenant
// holds. It must run inside Write.
func (r *SourcePostgres) SaveSource(ctx context.Context, state SourceState, blobs map[string][]byte, tenantBytes int64) error {
	old, err := r.shas(ctx, state.ID)
	if err != nil {
		return err
	}
	batch := &pgx.Batch{}
	queueBlobs(batch, state.TenantID, blobs)
	s := state.Source
	batch.Queue(`INSERT INTO skill_sources (id, tenant_id, slug, kind, name, origin, owner, repo, folder, ref, integration, catalog,
			follow, commit_sha, latest_sha, content_version, checked_at, check_error, version,
			created_by, created_by_name, created_at, updated_by, updated_by_name, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, origin = EXCLUDED.origin, ref = EXCLUDED.ref, integration = EXCLUDED.integration,
			catalog = EXCLUDED.catalog, follow = EXCLUDED.follow, commit_sha = EXCLUDED.commit_sha, latest_sha = EXCLUDED.latest_sha,
			content_version = EXCLUDED.content_version, checked_at = EXCLUDED.checked_at, check_error = EXCLUDED.check_error,
			version = EXCLUDED.version, updated_by = EXCLUDED.updated_by, updated_by_name = EXCLUDED.updated_by_name,
			updated_at = EXCLUDED.updated_at`,
		s.ID, s.TenantID, s.Slug, s.Kind, s.Name, s.Origin, s.Owner, s.Repo, s.Folder, s.Ref, s.Integration, s.Catalog,
		s.Follow, s.Commit, s.LatestCommit, s.ContentVersion, s.CheckedAt, s.CheckError, s.Version,
		s.CreatedBy, s.CreatedByName, s.CreatedAt, s.UpdatedBy, s.UpdatedByName, s.UpdatedAt)
	batch.Queue(`DELETE FROM skill_source_plugins WHERE source_id = $1`, s.ID)
	batch.Queue(`DELETE FROM skill_source_skills WHERE source_id = $1`, s.ID)
	if err = queuePlugins(batch, s.ID, state.Plugins); err != nil {
		return err
	}
	if err = queueSkills(batch, s, state.Skills); err != nil {
		return err
	}
	if err = r.send(ctx, batch); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return fmt.Errorf("%w: the slug %q is taken", ErrSourceConflict, s.Slug)
		}
		return fmt.Errorf("write skill source: %w", err)
	}
	if err = r.collect(ctx, s.TenantID, old); err != nil {
		return err
	}
	return r.checkTenantBytes(ctx, s.TenantID, tenantBytes)
}

func queueBlobs(batch *pgx.Batch, tenantID string, blobs map[string][]byte) {
	for sha, data := range blobs {
		if data == nil {
			data = []byte{}
		}
		batch.Queue(`INSERT INTO skill_blobs (tenant_id, sha, size, content) VALUES ($1, $2, $3, $4) ON CONFLICT (tenant_id, sha) DO NOTHING`,
			tenantID, sha, len(data), data)
	}
}

func queuePlugins(batch *pgx.Batch, sourceID string, plugins []SourcePlugin) error {
	for _, p := range plugins {
		leftOut, err := json.Marshal(p.LeftOut)
		if err != nil {
			return fmt.Errorf("encode left out parts: %w", err)
		}
		if p.LeftOut == nil {
			leftOut = []byte("[]")
		}
		batch.Queue(`INSERT INTO skill_source_plugins (source_id, name, description, is_plugin, whole, owner, repo, folder, ref, pinned, commit_sha, latest_sha, left_out)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			sourceID, p.Name, p.Description, p.IsPlugin, p.Whole, p.Owner, p.Repo, p.Folder, p.Ref, p.Pinned, p.Commit, p.LatestCommit, leftOut)
	}
	return nil
}

// queueSkills queues the skills of source s with their files.
func queueSkills(batch *pgx.Batch, s Source, skills []SourceSkill) error {
	for _, k := range skills {
		tags, err := json.Marshal(nonNil(k.Tags))
		if err != nil {
			return fmt.Errorf("encode tags: %w", err)
		}
		tools, err := json.Marshal(nonNil(k.Tools))
		if err != nil {
			return fmt.Errorf("encode tools: %w", err)
		}
		batch.Queue(`INSERT INTO skill_source_skills (source_id, path, plugins, name, title, description, version, tags, tools, manual_only,
				body_start, repository, commit_sha, removed, updated_by, updated_by_name, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
			s.ID, k.Path, nonNil(k.Plugins), k.Name, k.Title, k.Description, k.Version, tags, tools, k.ManualOnly,
			k.BodyStart, k.Repository, k.Commit, k.Removed, k.UpdatedBy, k.UpdatedByName, k.UpdatedAt)
		for _, f := range k.Files {
			batch.Queue(`INSERT INTO skill_source_files (source_id, path, file, tenant_id, sha, size, executable) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				s.ID, k.Path, f.Path, s.TenantID, f.SHA, f.Size, f.Executable)
		}
	}
	return nil
}

// checkTenantBytes refuses a write that leaves the tenant holding more than limit bytes of files, 0 for no limit.
func (r *SourcePostgres) checkTenantBytes(ctx context.Context, tenantID string, limit int64) error {
	if limit <= 0 {
		return nil
	}
	var held int64
	if err := r.pool.QueryRow(ctx, `SELECT COALESCE(sum(size), 0)::bigint FROM skill_blobs WHERE tenant_id = $1`, tenantID).Scan(&held); err != nil {
		return fmt.Errorf("sum the tenant's skill files: %w", err)
	}
	if held > limit {
		return fmt.Errorf("%w: %d bytes of %d", ErrMarketplaceTooLarge, held, limit)
	}
	return nil
}

// send runs batch on the transaction of ctx.
func (r *SourcePostgres) send(ctx context.Context, batch *pgx.Batch) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		return tx.SendBatch(ctx, batch).Close()
	})
}

func (r *SourcePostgres) shas(ctx context.Context, sourceID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT sha FROM skill_source_files WHERE source_id = $1`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("query skill source blobs: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read skill source blobs: %w", err)
	}
	return out, nil
}

// collect deletes the blobs of shas that no skill of the tenant refers to.
func (r *SourcePostgres) collect(ctx context.Context, tenantID string, shas []string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM skill_blobs b WHERE b.tenant_id = $1 AND b.sha = ANY($2)
		AND NOT EXISTS (SELECT 1 FROM skill_source_files f WHERE f.tenant_id = b.tenant_id AND f.sha = b.sha)`, tenantID, shas)
	if err != nil {
		return fmt.Errorf("delete unused skill files: %w", err)
	}
	return nil
}

// DeleteSource deletes a source and the blobs only it referred to. It must run
// inside Write.
func (r *SourcePostgres) DeleteSource(ctx context.Context, tenantID, id string) error {
	old, err := r.shas(ctx, id)
	if err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM skill_sources WHERE tenant_id = $1 AND id = $2`, tenantID, id); err != nil {
		return fmt.Errorf("delete skill source: %w", err)
	}
	return r.collect(ctx, tenantID, old)
}

// Blobs returns the content of the tenant's files by SHA. A SHA the tenant does
// not hold is left out.
func (r *SourcePostgres) Blobs(ctx context.Context, tenantID string, shas []string) (map[string][]byte, error) {
	return r.blobMap(ctx, `SELECT sha, content FROM skill_blobs WHERE tenant_id = $1 AND sha = ANY($2)`, tenantID, shas)
}

func (r *SourcePostgres) blobMap(ctx context.Context, query string, args ...any) (map[string][]byte, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query skill files: %w", err)
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var sha string
		var content []byte
		if err := rows.Scan(&sha, &content); err != nil {
			return nil, fmt.Errorf("scan skill file: %w", err)
		}
		out[sha] = content
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read skill files: %w", err)
	}
	return out, nil
}

// maxDraftsPerPerson bounds the previews one person holds at once, since each
// holds files.
const maxDraftsPerPerson = 5

// InsertDraft stores a new draft and drops the person's oldest ones past the bound.
func (r *SourcePostgres) InsertDraft(ctx context.Context, d draft, blobs map[string][]byte) error {
	data, err := json.Marshal(d.Data)
	if err != nil {
		return fmt.Errorf("encode skill draft: %w", err)
	}
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := r.pool.Exec(ctx, `DELETE FROM skill_drafts WHERE id IN (SELECT id FROM skill_drafts
			WHERE tenant_id = $1 AND created_by = $2 ORDER BY created_at DESC OFFSET $3)`, d.TenantID, d.CreatedBy, maxDraftsPerPerson-1); err != nil {
			return fmt.Errorf("drop old skill drafts: %w", err)
		}
		if _, err := r.pool.Exec(ctx, `INSERT INTO skill_drafts (id, tenant_id, created_by, data, expires_at) VALUES ($1, $2, $3, $4, $5)`,
			d.ID, d.TenantID, d.CreatedBy, data, d.ExpiresAt); err != nil {
			return fmt.Errorf("insert skill draft: %w", err)
		}
		return r.draftBlobs(ctx, d.ID, blobs)
	})
}

func (r *SourcePostgres) draftBlobs(ctx context.Context, id string, blobs map[string][]byte) error {
	batch := &pgx.Batch{}
	for sha, data := range blobs {
		if data == nil {
			data = []byte{}
		}
		batch.Queue(`INSERT INTO skill_draft_blobs (draft_id, sha, content) VALUES ($1, $2, $3) ON CONFLICT (draft_id, sha) DO NOTHING`, id, sha, data)
	}
	if batch.Len() == 0 {
		return nil
	}
	if err := r.send(ctx, batch); err != nil {
		return fmt.Errorf("insert skill draft files: %w", err)
	}
	return nil
}

// GetDraft returns a live draft of the tenant that createdBy started, else
// ErrDraftNotFound. Inside a transaction the row stays locked.
func (r *SourcePostgres) GetDraft(ctx context.Context, tenantID, createdBy, id string) (draft, error) {
	d := draft{ID: id, TenantID: tenantID, CreatedBy: createdBy}
	var data []byte
	err := r.pool.QueryRow(ctx, `SELECT data, expires_at FROM skill_drafts
		WHERE id::text = $1 AND tenant_id = $2 AND created_by = $3 AND expires_at > now() FOR UPDATE`, id, tenantID, createdBy).Scan(&data, &d.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrDraftNotFound
	}
	if err != nil {
		return d, fmt.Errorf("read skill draft: %w", err)
	}
	if err := json.Unmarshal(data, &d.Data); err != nil {
		return d, fmt.Errorf("decode skill draft: %w", err)
	}
	return d, nil
}

// UpdateDraft locks the draft, lets apply change it and add files, and writes it.
func (r *SourcePostgres) UpdateDraft(ctx context.Context, tenantID, createdBy, id string, apply func(*draftData) (map[string][]byte, error)) (draft, error) {
	var out draft
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		d, err := r.GetDraft(ctx, tenantID, createdBy, id)
		if err != nil {
			return err
		}
		blobs, err := apply(&d.Data)
		if err != nil {
			return err
		}
		data, err := json.Marshal(d.Data)
		if err != nil {
			return fmt.Errorf("encode skill draft: %w", err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE skill_drafts SET data = $2 WHERE id = $1`, d.ID, data); err != nil {
			return fmt.Errorf("update skill draft: %w", err)
		}
		out = d
		return r.draftBlobs(ctx, d.ID, blobs)
	})
	return out, err
}

// DraftBlobs returns the files of a draft by SHA.
func (r *SourcePostgres) DraftBlobs(ctx context.Context, id string, shas []string) (map[string][]byte, error) {
	return r.blobMap(ctx, `SELECT sha, content FROM skill_draft_blobs WHERE draft_id::text = $1 AND sha = ANY($2)`, id, shas)
}

// DeleteDraft deletes a draft that was accepted.
func (r *SourcePostgres) DeleteDraft(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM skill_drafts WHERE id::text = $1`, id); err != nil {
		return fmt.Errorf("delete skill draft: %w", err)
	}
	return nil
}

// DeleteExpiredDrafts removes the drafts past their hour.
func (r *SourcePostgres) DeleteExpiredDrafts(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM skill_drafts WHERE expires_at <= now()`); err != nil {
		return fmt.Errorf("delete expired skill drafts: %w", err)
	}
	return nil
}

// ClaimDueSources returns up to limit sources of any tenant due a check, and
// moves each one's next check by interval with a fifth of spread, so one
// replica checks it.
func (r *SourcePostgres) ClaimDueSources(ctx context.Context, interval time.Duration, limit int) ([]Source, error) {
	rows, err := r.pool.Query(ctx, `UPDATE skill_sources SET next_check_at = now() + make_interval(secs => $1 * (0.8 + 0.4 * random()))
		WHERE id IN (SELECT id FROM skill_sources WHERE kind <> 'upload' AND next_check_at <= now()
			ORDER BY next_check_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		RETURNING tenant_id, slug`, interval.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("claim due skill sources: %w", err)
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.TenantID, &s.Slug); err != nil {
			return nil, fmt.Errorf("scan due skill source: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read due skill sources: %w", err)
	}
	return out, nil
}

// RecordCheck stores the outcome of an update check: the newest commits seen
// and the error. It
// changes no accepted file and no version of the source.
func (r *SourcePostgres) RecordCheck(ctx context.Context, state SourceState) error {
	batch := &pgx.Batch{}
	batch.Queue(`UPDATE skill_sources SET latest_sha = $3, checked_at = now(), check_error = $4 WHERE tenant_id = $1 AND id = $2`,
		state.TenantID, state.ID, state.LatestCommit, state.CheckError)
	for _, p := range state.Plugins {
		batch.Queue(`UPDATE skill_source_plugins SET latest_sha = $3 WHERE source_id = $1 AND name = $2`, state.ID, p.Name, p.LatestCommit)
	}
	if err := r.send(ctx, batch); err != nil {
		return fmt.Errorf("record skill source check: %w", err)
	}
	return nil
}

// Publish records e in the transaction of ctx.
func (r *SourcePostgres) Publish(ctx context.Context, e events.Event) error {
	return events.Publish(ctx, r.pool, e)
}

// PublishOnce records e unless key was recorded before.
func (r *SourcePostgres) PublishOnce(ctx context.Context, key string, e events.Event) error {
	return events.PublishOnce(ctx, r.pool, key, e)
}

// SourceBundles returns the tenant's bundles that hold a skill of the source
// with slug or were made from it, locked for the transaction.
func (r *SourcePostgres) SourceBundles(ctx context.Context, tenantID, slug, sourceID string) ([]Bundle, error) {
	ref, err := json.Marshal([]map[string]string{{"marketplace": slug}})
	if err != nil {
		return nil, fmt.Errorf("encode bundle reference: %w", err)
	}
	rows, err := r.pool.Query(ctx, `SELECT `+bundleColumns+` FROM skill_bundles
		WHERE tenant_id = $1 AND (skills @> $2 OR source_id::text = $3) ORDER BY slug FOR UPDATE OF skill_bundles`, tenantID, ref, sourceID)
	if err != nil {
		return nil, fmt.Errorf("query bundles of a skill source: %w", err)
	}
	defer rows.Close()
	var out []Bundle
	for rows.Next() {
		b, err := scanBundle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read bundles of a skill source: %w", err)
	}
	return out, nil
}

// BundleSlugTaken reports whether the tenant has a bundle with slug.
func (r *SourcePostgres) BundleSlugTaken(ctx context.Context, tenantID, slug string) (bool, error) {
	var taken bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM skill_bundles WHERE tenant_id = $1 AND slug = $2)`, tenantID, slug).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("check bundle slug: %w", err)
	}
	return taken, nil
}

// CreateSourceBundle stores a bundle made from a source. It must run inside Write.
func (r *SourcePostgres) CreateSourceBundle(ctx context.Context, b Bundle) error {
	bundles := &BundlePostgres{pool: r.pool}
	created, err := bundles.CreateBundle(ctx, b)
	if err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `UPDATE skill_bundles SET source_id = $2, plugin = $3 WHERE id = $1`, created.ID, nullable(b.SourceID), b.Plugin); err != nil {
		return fmt.Errorf("link bundle to its source: %w", err)
	}
	return nil
}

// SetBundleSkills replaces the skills of a bundle that nobody edited, when they
// differ. It must run inside Write.
func (r *SourcePostgres) SetBundleSkills(ctx context.Context, before Bundle, skills []SkillRef) error {
	if slices.Equal(before.Skills, skills) {
		return nil
	}
	data, err := json.Marshal(skills)
	if err != nil {
		return fmt.Errorf("encode bundle skills: %w", err)
	}
	after, err := scanBundle(r.pool.QueryRow(ctx, `UPDATE skill_bundles SET skills = $2, updated_at = now() WHERE id = $1 RETURNING `+bundleColumns, before.ID, data))
	if err != nil {
		return fmt.Errorf("update bundle of a skill source: %w", err)
	}
	return publishUpdate(ctx, r.pool, before, after)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
