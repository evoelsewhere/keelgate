package platformsettings

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadLastBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), LastBackupName)
	if got, err := ReadLastBackup(path); got != nil || err != nil {
		t.Errorf("without a backup: %+v, %v", got, err)
	}
	for _, broken := range []string{"", "{", "{}", `{"at":"yesterday"}`, `{"at":"0001-01-01T00:00:00Z"}`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadLastBackup(path); err == nil || got == nil || got.At != nil {
			t.Errorf("%q: %+v, %v, want an error and no time", broken, got, err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"at":"2026-12-25T03:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadLastBackup(path); err != nil || !got.At.Equal(time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("last backup = %+v, %v", got, err)
	}
}
