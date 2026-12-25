package identity

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// The last backup stands beside the settings, for the tenant that manages the platform. A note that cannot be read is
// neither "no backup" nor a reason to hide the settings.
func TestListSettingsLastBackup(t *testing.T) {
	c, _, _, _, _, _ := newTestController(t)
	settings, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"t1", "t2"}, managing: "t1"}, platformsettings.Values{})
	controller := NewPlatformSettingsController(c, settings, nil)
	if controller.lastBackupPath != platformsettings.LastBackupPath {
		t.Errorf("path = %q", controller.lastBackupPath)
	}
	controller.lastBackupPath = filepath.Join(t.TempDir(), platformsettings.LastBackupName)
	for _, tc := range []struct{ name, note, want string }{
		{"none", "", "null"},
		{"made", `{"at":"2026-12-25T03:00:00Z"}`, `{"at":"2026-12-25T03:00:00Z"}`},
		{"unreadable", "{", `{"at":null}`},
	} {
		if tc.note != "" {
			if err := os.WriteFile(controller.lastBackupPath, []byte(tc.note), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		w := getWithClaims(t, controller.handleList, humanClaims("t1", "user-1"))
		var body map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s %v", tc.name, w.Code, w.Body, err)
		}
		if string(body["last_backup"]) != tc.want || !strings.Contains(string(body["settings"]), "product_name") {
			t.Errorf("%s: last_backup = %s, want %s", tc.name, body["last_backup"], tc.want)
		}
	}
	w := getWithClaims(t, controller.handleList, humanClaims("t2", "user-2"))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "last_backup") {
		t.Errorf("another tenant: %d %s", w.Code, w.Body)
	}
}
