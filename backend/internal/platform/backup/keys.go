package backup

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// ErrKey is a key of the install that is not 32 bytes in base64.
var ErrKey = errors.New("not base64 of 32 bytes")

// SealKeys seals a known text under each key. The result tells later whether a key is the same one, and holds no key.
func SealKeys(keys map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for name, key := range keys {
		box, err := keyBox(name, key)
		if err != nil {
			return nil, err
		}
		if out[name], err = box.Seal(keyPlace(name), []byte(name)); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return out, nil
}

// OtherKeys returns the names in sealed whose key here is another one, or missing.
func OtherKeys(sealed, keys map[string]string) ([]string, error) {
	var other []string
	for _, name := range slices.Sorted(maps.Keys(sealed)) {
		if keys[name] == "" {
			other = append(other, name)
			continue
		}
		box, err := keyBox(name, keys[name])
		if err != nil {
			return nil, err
		}
		if _, err := box.Open(keyPlace(name), sealed[name]); err != nil {
			other = append(other, name)
		}
	}
	return other, nil
}

func keyPlace(name string) string { return "backup/" + name }

func keyBox(name, key string) (*secretbox.Box, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, ErrKey)
	}
	box, err := secretbox.New(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, ErrKey)
	}
	return box, nil
}
