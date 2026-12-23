package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Overlay returns the rendered config file of module, which holds what an operator set for an install, or an empty map
// without one. The defaults of the module are not in it.
func Overlay(module string) (map[string]any, error) {
	out, err := readYAML(filepath.Join(overlayRoot, module+".yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: read the rendered file of %q: %w", module, err)
	}
	return out, nil
}
