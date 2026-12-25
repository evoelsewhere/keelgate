package platformsettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// LastBackupName is the file of the registry volume in which `migrate backup` notes the last backup, and LastBackupPath
// where the services read it.
const (
	LastBackupName = "last-backup.json"
	LastBackupPath = "/etc/keelgate/registry/" + LastBackupName
)

// LastBackup is what the settings show of the backups of the install.
type LastBackup struct {
	// At is when the last backup was started. It is null when the note of it cannot be read.
	At *time.Time `json:"at"`
}

// ReadLastBackup reads the note at path. It returns nil when no backup was made. With an error it returns a value
// without a time, since a note that cannot be read does not mean that there is no backup.
func ReadLastBackup(path string) (*LastBackup, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return &LastBackup{}, err
	}
	var last LastBackup
	if err := json.Unmarshal(data, &last); err != nil {
		return &LastBackup{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if last.At == nil || last.At.IsZero() {
		return &LastBackup{}, fmt.Errorf("%s holds no time", path)
	}
	return &last, nil
}
