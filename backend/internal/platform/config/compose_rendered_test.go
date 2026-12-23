package config_test

import (
	"strings"
	"testing"
)

// A service reads the rendered config files when it starts, so Compose has to recreate it after a setting that
// render-config substitutes changed in .env. It does when the service's own environment names the setting.
func TestComposeRecreatesServicesOnARenderedSetting(t *testing.T) {
	services := composeServices(t)
	settings := services["render-config"].Environment
	if len(settings) == 0 {
		t.Fatal("render-config substitutes nothing")
	}
	for name, s := range services {
		reads := false
		for _, v := range s.Volumes {
			reads = reads || strings.Contains(v, ":/etc/keelgate/config:")
		}
		if !reads {
			continue
		}
		for setting := range settings {
			if !strings.Contains(s.Environment["KEELGATE_RENDERED_FROM"], "${"+setting) {
				t.Errorf("%s reads the config files, and KEELGATE_RENDERED_FROM does not name %s", name, setting)
			}
		}
	}
}
