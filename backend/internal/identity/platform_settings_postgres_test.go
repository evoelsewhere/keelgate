package identity

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Two writers who saw the same version: one saves, the other is refused. A reset keeps counting, and the event of a
// write that fails takes the write with it.
func TestPostgres_PlatformSettings(t *testing.T) {
	raw, _, _, _ := testSwitchRepos(t)
	repo := NewPostgresPlatformSettingRepository(storage.NewPool(raw))
	ctx := context.Background()
	key := "test-" + uuid.NewString()
	t.Cleanup(func() {
		if _, err := raw.Exec(context.Background(), `DELETE FROM platform_settings WHERE key = $1`, key); err != nil {
			t.Error(err)
		}
	})
	var mu sync.Mutex
	var events int
	record := func(context.Context, PlatformSetting, PlatformSetting) error {
		mu.Lock()
		defer mu.Unlock()
		events++
		return nil
	}
	write := func(value string, version int64) (PlatformSetting, error) {
		var v json.RawMessage
		if value != "" {
			v = json.RawMessage(value)
		}
		return repo.Write(ctx, SettingChange{Key: key, Value: v, Version: &version, Actor: "tester"}, record)
	}

	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, value := range []string{`"one"`, `"two"`} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = write(value, 0)
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrSettingVersion) || events != 1 {
		t.Fatalf("two writers of version 0: %v, %d events, want one saved and one refused", errs, events)
	}
	rows, err := repo.Settings(ctx)
	if err != nil || rows[key].Version != 1 || rows[key].UpdatedBy != "tester" || rows[key].UpdatedAt == nil {
		t.Fatalf("stored row = %+v, %v", rows[key], err)
	}

	same, err := write(string(rows[key].Value), 1)
	if err != nil || same.Version != 1 || events != 1 {
		t.Errorf("writing the stored value = %+v, %v, %d events, want no change", same, err, events)
	}
	reset, err := write("", 1)
	if err != nil || reset.Value != nil || reset.Version != 2 {
		t.Errorf("reset = %+v, %v, want no value at version 2", reset, err)
	}
	if _, err := write(`"late"`, 1); !errors.Is(err, ErrSettingVersion) {
		t.Errorf("a write for the version before the reset = %v, want ErrSettingVersion", err)
	}

	broken := errors.New("no event")
	version := int64(2)
	_, err = repo.Write(ctx, SettingChange{Key: key, Value: json.RawMessage(`"x"`), Version: &version},
		func(context.Context, PlatformSetting, PlatformSetting) error { return broken })
	rows, readErr := repo.Settings(ctx)
	if !errors.Is(err, broken) || readErr != nil || rows[key].Value != nil || rows[key].Version != 2 {
		t.Errorf("after a failed event: %v, row %+v, want it unchanged", err, rows[key])
	}
}
