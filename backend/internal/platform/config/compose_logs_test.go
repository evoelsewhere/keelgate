package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"sigs.k8s.io/yaml"
)

// Docker's own default keeps a container's log without a limit, on the disk that Postgres needs too.
func TestComposeLogsAreBounded(t *testing.T) {
	type service struct {
		Image   string `json:"image"`
		Logging struct {
			Driver  string            `json:"driver"`
			Options map[string]string `json:"options"`
		} `json:"logging"`
	}
	for _, name := range []string{"compose.yaml", "compose.dev.yaml"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "compose", name))
		if err != nil {
			t.Fatal(err)
		}
		var file struct {
			Services map[string]service `json:"services"`
		}
		if err := yaml.Unmarshal(raw, &file); err != nil {
			t.Fatal(err)
		}
		for svc, s := range file.Services {
			// An entry of the overlay without an image changes a service of the bundle.
			if s.Image == "" {
				continue
			}
			o := s.Logging.Options
			if s.Logging.Driver != "none" && (s.Logging.Driver != "json-file" || o["max-size"] == "" || o["max-file"] == "") {
				t.Errorf("%s: the log of %s has no limit: %+v", name, svc, s.Logging)
			}
		}
	}
}
