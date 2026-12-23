package brand

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// New accepts any name a string can carry.
func TestNew(t *testing.T) {
	cases := map[string]struct {
		name    string
		wantErr error
	}{
		"plain":            {"keelgate", nil},
		"with spaces":      {"Acme Agents", nil},
		"unicode":          {"Ökosystem", nil},
		"empty":            {"", ErrProductNameEmpty},
		"whitespace only":  {"  \t", ErrProductNameEmpty},
		"newline":          {"Acme\nAgents", ErrProductNameControl},
		"nul":              {"Acme\x00", ErrProductNameControl},
		"escape sequence":  {"\x1b[31mAcme", ErrProductNameControl},
		"long is accepted": {"a very long product name that the theme contract, not this package, bounds", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			b, err := New(c.name)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("New(%q) error = %v, want %v", c.name, err, c.wantErr)
			}
			if err == nil && b.ProductName() != c.name {
				t.Errorf("ProductName() = %q, want %q", b.ProductName(), c.name)
			}
		})
	}
}

// Load returns the default, lets the env var replace it, and rejects a bad value.
func TestLoad(t *testing.T) {
	none := func(string) (map[string]any, error) { return nil, nil }
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}

	b, err := load(env(nil), none, nil)
	if err != nil {
		t.Fatalf("load() error: %v", err)
	}
	if b.ProductName() != "Keelgate" {
		t.Errorf("default ProductName() = %q, want Keelgate", b.ProductName())
	}

	b, err = load(env(map[string]string{EnvProductName: "Acme Agents"}), none, nil)
	if err != nil {
		t.Fatalf("load() with env error: %v", err)
	}
	if b.ProductName() != "Acme Agents" {
		t.Errorf("env ProductName() = %q, want Acme Agents", b.ProductName())
	}

	if _, err := load(env(map[string]string{EnvProductName: "Acme\nAgents"}), none, nil); !errors.Is(err, ErrProductNameControl) {
		t.Errorf("load() with a control character = %v, want ErrProductNameControl", err)
	}
}

func TestMustNewPanicsOnEmpty(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MustNew(\"\") did not panic")
		}
	}()
	MustNew("")
}

// A loaded Brand follows the name saved in the console, unless the environment or a rendered file sets one.
func TestLoadFollowsTheSavedName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform.json")
	if err := os.WriteFile(path, []byte(`{"product_name":"Acme"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	unset := func(string) string { return "" }
	env := func(string) string { return "From Env" }
	none := func(string) (map[string]any, error) { return nil, nil }
	file := func(string) (map[string]any, error) { return map[string]any{"productName": "From File"}, nil }
	for _, tc := range []struct {
		getenv  func(string) string
		overlay func(string) (map[string]any, error)
		want    string
	}{
		{unset, none, "Acme"},
		{env, none, "From Env"},
		// The test reads no rendered file, so the fixed name is the default.
		{unset, file, DefaultProductName},
	} {
		b, err := load(tc.getenv, tc.overlay, platformsettings.NewFollower(path, nil))
		if err != nil {
			t.Fatal(err)
		}
		if got := b.ProductName(); got != tc.want {
			t.Errorf("ProductName() = %q, want %q", got, tc.want)
		}
	}
}
