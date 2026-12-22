package manifest

import (
	"os"
	"path/filepath"
	"strings"
)

// DockerConfigKey is the key of a Secret that holds registry credentials: the
// content of a Docker config.json.
const DockerConfigKey = ".dockerconfigjson"

// DirSecrets reads Secrets from a directory a secret manager mounts, one file
// per key: <root>/<namespace>/<name>/<key>, and <root>/<name>/<key> for a
// Secret of any namespace. A Secret kept here is offered to every kind that may
// read one, the way the label offered a Secret of a manifest.
type DirSecrets struct{ Root string }

var _ SecretStore = DirSecrets{}

// Secret implements SecretStore.
func (d DirSecrets) Secret(namespace, name string) (map[string][]byte, bool) {
	if d.Root == "" || strings.ContainsAny(name, `/\`) || strings.ContainsAny(namespace, `/\`) || name == ".." || namespace == ".." {
		return nil, false
	}
	for _, dir := range []string{filepath.Join(d.Root, namespace, name), filepath.Join(d.Root, name)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		data := map[string][]byte{}
		for _, e := range entries {
			// Hidden files are not keys, apart from the registry credentials of a sandbox image.
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") && e.Name() != DockerConfigKey {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
				data[e.Name()] = b
			}
		}
		return data, true
	}
	return nil, false
}
