package declarative

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
)

// `keelgate apply` and config-sync both hold entries in connections.json and
// servers.json, and each writes its own when it runs. A reader that takes away
// what a list leaves out must know that both have. A file beside the list names
// the writers whose entries the list holds. It is not part of the list, which
// services of an earlier version read as a plain array.

// OriginFiles names `keelgate apply` in the writers of a list, beside OriginConsole.
const OriginFiles = "files"

// RegistryWritersFile is the file that names the writers of the registry list at path.
func RegistryWritersFile(path string) string { return path + ".writers" }

// RegistryWriters returns the writers named for the registry list at path. found
// is false when nothing names them, as for a list of an earlier version. A file
// that cannot be read names none.
func RegistryWriters(path string) (writers []string, found bool) {
	data, err := os.ReadFile(RegistryWritersFile(path)) // #nosec G304 -- beside a configured path
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	if err != nil || json.Unmarshal(data, &writers) != nil {
		return nil, true
	}
	return writers, true
}

// ReadRegistryList reads the registry list at path. complete reports that it
// holds the entries of both writers, so that what it leaves out is gone.
func ReadRegistryList(path string) (data []byte, complete bool, err error) {
	// A writer adds its name after its entries, and starts the names again before
	// it writes a list that was lost. So the names count on both sides of the read.
	before := bothWrote(path)
	data, err = os.ReadFile(path) // #nosec G304 -- a configured path
	return data, before && bothWrote(path), err
}

func bothWrote(path string) bool {
	writers, _ := RegistryWriters(path)
	return slices.Contains(writers, OriginFiles) && slices.Contains(writers, OriginConsole)
}
