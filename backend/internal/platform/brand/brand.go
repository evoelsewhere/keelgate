// Package brand holds the product name that services put in text people or agents read.
// Components take [Brand] or an interface with its one method, never [Config].
package brand

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// Module is the config module path; the Compose bundle renders the per-install file for it.
const Module = "internal/platform/brand"

// EnvProductName sets the product name on session-manager containers, which have no rendered config file.
// It is the one non-secret passed as an env var.
const EnvProductName = "KEELGATE_PRODUCT_NAME"

// DefaultProductName is the name when nothing sets one, as in the module's base.yaml.
const DefaultProductName = "keelgate"

// Sentinel errors for an unusable product name.
var (
	ErrProductNameEmpty   = errors.New("brand: product name is empty")
	ErrProductNameControl = errors.New("brand: product name contains a control character")
)

// Config is the brand config module: the shape of its config file.
type Config struct {
	// ProductName is the name used in every string people or agents read.
	// Length and character bounds belong to the theme contract, not this package.
	ProductName string `yaml:"productName"`
}

// Brand is the resolved brand a component reads. The zero value has no product name.
type Brand struct {
	productName string
	// settings follows the name saved in the console; nil when the name is fixed.
	settings *platformsettings.Follower
}

// ProductName is the product name. Ask at each use: it changes when a name is saved in the console.
func (b Brand) ProductName() string {
	if name := b.settings.Values().ProductName; name != "" {
		return name
	}
	return b.productName
}

// New returns a Brand for productName. It rejects an empty name or one with control characters.
func New(productName string) (Brand, error) {
	if strings.TrimSpace(productName) == "" {
		return Brand{}, ErrProductNameEmpty
	}
	for _, r := range productName {
		if unicode.IsControl(r) {
			return Brand{}, fmt.Errorf("%w: %q", ErrProductNameControl, productName)
		}
	}
	return Brand{productName: productName}, nil
}

// MustNew is [New] for wiring and tests, where a bad literal is a programming error.
func MustNew(productName string) Brand {
	b, err := New(productName)
	if err != nil {
		panic(err)
	}
	return b
}

// Load reads the brand config, applies EnvProductName when set, and validates the result. Unless the environment or
// the rendered config file sets the name, the Brand follows the one saved in the console.
func Load(logger logging.Logger) (Brand, error) {
	return load(os.Getenv, config.Overlay, platformsettings.NewFollower(platformsettings.Path, logger))
}

func load(getenv func(string) string, overlay func(string) (map[string]any, error), settings *platformsettings.Follower) (Brand, error) {
	cfg, err := config.LoadService[Config](Module, config.Environment())
	if err != nil {
		return Brand{}, fmt.Errorf("brand: load config: %w", err)
	}
	set, err := overlay(Module)
	if err != nil {
		return Brand{}, fmt.Errorf("brand: %w", err)
	}
	if _, ok := set["productName"]; ok {
		settings = nil
	}
	if v := getenv(EnvProductName); v != "" {
		cfg.ProductName, settings = v, nil
	}
	b, err := New(cfg.ProductName)
	if err != nil {
		return Brand{}, fmt.Errorf("brand: productName: %w", err)
	}
	b.settings = settings
	return b, nil
}
