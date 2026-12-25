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
// services of an earlier version read as a plain array: they would take a new kind
// of entry for one to serve. A second file names the items a writer had to leave out.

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

// RefusedItems are the names of the items each writer has and cannot serve now,
// by the writer's name. A list leaves them out, as it leaves out a deleted item.
type RefusedItems map[string][]string

// RegistryRefusedFile is the file that names the refused items of the registry list at path.
func RegistryRefusedFile(path string) string { return path + ".refused" }

// RegistryRefused returns the refused items of the registry list at path. There
// are none without a file, as for a list of an earlier version.
func RegistryRefused(path string) (RefusedItems, error) {
	data, err := os.ReadFile(RegistryRefusedFile(path)) // #nosec G304 -- beside a configured path
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var refused RefusedItems
	if err == nil {
		err = json.Unmarshal(data, &refused)
	}
	return refused, err
}

// IsRegistryFile reports whether a file of a registry list's directory is the
// list itself, called base, or one of the files beside it.
func IsRegistryFile(name, base string) bool {
	return name == base || name == RegistryWritersFile(base) || name == RegistryRefusedFile(base)
}

// RegistryList is a registry list as a gateway reads it.
type RegistryList struct {
	Data []byte
	// Complete reports that both writers have their entries in the list. What it
	// leaves out is then gone, except for Refused.
	Complete bool
	// Refused are the names of the items that are left out and not gone.
	Refused []string
}

// ReadRegistryList reads the registry list at path.
func ReadRegistryList(path string) (RegistryList, error) {
	// A writer adds its name after its entries, and starts the names again before
	// it writes a list that was lost. It names an item as refused before the list
	// leaves it out, and until the list holds it again. So the files beside the
	// list count on both sides of the read.
	bothBefore := bothWrote(path)
	before, beforeErr := RegistryRefused(path)
	data, err := os.ReadFile(path) // #nosec G304 -- a configured path
	after, afterErr := RegistryRefused(path)
	list := RegistryList{Data: data, Complete: bothBefore && bothWrote(path) && beforeErr == nil && afterErr == nil}
	for _, items := range []RefusedItems{before, after} {
		for _, names := range items {
			list.Refused = append(list.Refused, names...)
		}
	}
	slices.Sort(list.Refused)
	list.Refused = slices.Compact(list.Refused)
	return list, err
}

func bothWrote(path string) bool {
	writers, _ := RegistryWriters(path)
	return slices.Contains(writers, OriginFiles) && slices.Contains(writers, OriginConsole)
}
