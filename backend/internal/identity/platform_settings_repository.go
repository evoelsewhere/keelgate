package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// ErrSettingVersion is returned when another change of the setting came first.
var ErrSettingVersion = errors.New("the setting was changed in the meantime")

// PlatformSetting is the stored row of one setting of the install.
type PlatformSetting struct {
	Key string
	// Value is the saved value, nil for the default.
	Value json.RawMessage
	// Version counts the changes, a return to the default included. It is 0 before the first.
	Version   int64
	UpdatedBy string
	UpdatedAt *time.Time
}

// SettingChange is one write of a setting.
type SettingChange struct {
	Key string
	// Value is the new value, nil to go back to the default.
	Value json.RawMessage
	// Version is the one the person saw. Nil writes over any.
	Version *int64
	Actor   string
}

// PostgresPlatformSettingRepository stores platform_settings. A change and its event commit together.
type PostgresPlatformSettingRepository struct {
	pool *storage.Pool
}

// NewPostgresPlatformSettingRepository returns the repository on pool.
func NewPostgresPlatformSettingRepository(pool *storage.Pool) *PostgresPlatformSettingRepository {
	return &PostgresPlatformSettingRepository{pool: pool}
}

const settingColumns = `key, value, version, updated_by, updated_at`

func scanSetting(row pgx.Row) (PlatformSetting, error) {
	var s PlatformSetting
	err := row.Scan(&s.Key, &s.Value, &s.Version, &s.UpdatedBy, &s.UpdatedAt)
	return s, err
}

// Settings returns the rows by key.
func (r *PostgresPlatformSettingRepository) Settings(ctx context.Context) (map[string]PlatformSetting, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+settingColumns+` FROM platform_settings`)
	if err != nil {
		return nil, fmt.Errorf("list platform settings: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PlatformSetting, error) { return scanSetting(row) })
	if err != nil {
		return nil, fmt.Errorf("read platform settings: %w", err)
	}
	out := make(map[string]PlatformSetting, len(list))
	for _, s := range list {
		out[s.Key] = s
	}
	return out, nil
}

// Write applies change and calls record, in the same transaction, with the row before and after. A value the row already
// holds changes nothing and records nothing.
func (r *PostgresPlatformSettingRepository) Write(ctx context.Context, change SettingChange,
	record func(ctx context.Context, before, after PlatformSetting) error,
) (PlatformSetting, error) {
	var out PlatformSetting
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		// The row is there to lock, so that two first writes of a key run one after the other.
		if _, err := r.pool.Exec(ctx, `INSERT INTO platform_settings (key) VALUES ($1) ON CONFLICT (key) DO NOTHING`, change.Key); err != nil {
			return fmt.Errorf("create platform setting: %w", err)
		}
		before, err := scanSetting(r.pool.QueryRow(ctx, `SELECT `+settingColumns+` FROM platform_settings WHERE key = $1 FOR UPDATE`, change.Key))
		if err != nil {
			return fmt.Errorf("read platform setting: %w", err)
		}
		if change.Version != nil && *change.Version != before.Version {
			return ErrSettingVersion
		}
		out = before
		if sameJSON(before.Value, change.Value) {
			return nil
		}
		var value any
		if change.Value != nil {
			value = string(change.Value)
		}
		out, err = scanSetting(r.pool.QueryRow(ctx, `
			UPDATE platform_settings
			SET value = $2::jsonb, version = version + 1, updated_by = $3, updated_at = NOW()
			WHERE key = $1
			RETURNING `+settingColumns, change.Key, value, change.Actor))
		if err != nil {
			return fmt.Errorf("write platform setting: %w", err)
		}
		return record(ctx, before, out)
	})
	if err != nil {
		return PlatformSetting{}, err
	}
	return out, nil
}

// sameJSON compares two documents by value: the database reformats what it stores.
func sameJSON(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
