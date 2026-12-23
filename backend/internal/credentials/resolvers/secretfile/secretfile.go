// Package secretfile implements credentials.SecretResolver by reading the secret
// files `keelgate apply` writes under a configured root directory. The
// connection's SecretRef is interpreted as a relative path under that root:
// "acme.github.key" reads {root}/acme.github.key.
//
// Path traversal is rejected: a SecretRef that leaves the root or starts with
// "/" returns an error without touching the filesystem.
//
// Every Resolve call reads the file fresh, so a rotated secret is used by the
// next request. A file that config-sync wrote is sealed, and is opened for its
// own place (docs/adr/2026-12-23-console-setup.md, section 7).
package secretfile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// sealedDir names the directory in the place of a sealed file. It is the
// writer's name for the directory and not the path the root is mounted at.
const sealedDir = "connection-secrets"

// ErrInvalidRef is returned when a SecretRef is empty, absolute or leaves the
// root. The egress gateway treats this as a configuration error of the
// connection, never a runtime credential issue.
var ErrInvalidRef = errors.New("invalid secret reference")

// Resolver reads secret material under a fixed root directory.
type Resolver struct {
	root   string
	logger logging.Logger
	// box opens the sealed files. Nil is an install without the key.
	box *secretbox.Box
}

// Option configures a Resolver.
type Option func(*Resolver)

// WithBox opens the sealed files with box, which may be nil.
func WithBox(box *secretbox.Box) Option { return func(r *Resolver) { r.box = box } }

// New constructs a Resolver. Returns an error if root is empty, unreadable or
// not a directory, so startup fails loudly when it is misconfigured.
func New(ctx context.Context, root string, logger logging.Logger, opts ...Option) (*Resolver, error) {
	r := &Resolver{root: root, logger: logger}
	for _, o := range opts {
		o(r)
	}
	if root == "" {
		return nil, fmt.Errorf("secretfile: root is required")
	}
	info, err := os.Stat(root)
	if err != nil {
		// Tolerate a missing root the same way cabundle does: there may be no
		// connection yet. Resolve calls fail individually.
		if os.IsNotExist(err) {
			logger.Warn(ctx, "connection secret root does not exist; every Resolve will fail until it does",
				logging.Field{Key: "root", Value: root})
			return r, nil
		}
		return nil, fmt.Errorf("stat root %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("secretfile: root %q is not a directory", root)
	}
	return r, nil
}

// Resolve reads the secret material identified by ref, a relative path under
// the configured root.
//
// Containment is checked against the resolved path, not the literal one.
// filepath.IsLocal rejects absolute paths and dot segments, but a lexically
// clean ref can still name a symlink inside the root that points outside it,
// so the target is resolved and compared with the resolved root.
func (r *Resolver) Resolve(_ context.Context, ref string) ([]byte, error) {
	if ref == "" {
		return nil, fmt.Errorf("%w: empty", ErrInvalidRef)
	}
	if !filepath.IsLocal(ref) {
		return nil, fmt.Errorf("%w: not a path under the secret root: %q", ErrInvalidRef, ref)
	}

	// The root itself may be a symlink, so resolve both sides before comparing.
	root, err := filepath.EvalSymlinks(r.root)
	if err != nil {
		return nil, fmt.Errorf("resolve secret root: %w", err)
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean(ref)))
	if err != nil {
		return nil, fmt.Errorf("read secret %q: %w", ref, err)
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("%w: resolves outside the secret root: %q", ErrInvalidRef, ref)
	}

	data, err := os.ReadFile(full)
	if err != nil {
		return nil, fmt.Errorf("read secret %q: %w", ref, err)
	}
	return r.open(ref, data)
}

// open returns the content of the file of ref, opened when it is sealed. No
// error carries the content.
func (r *Resolver) open(ref string, data []byte) ([]byte, error) {
	if !secretbox.Sealed(data) {
		return data, nil
	}
	if r.box == nil {
		return nil, fmt.Errorf("read secret %q: the file is sealed and %s is not set", ref, secretbox.EnvKey)
	}
	plain, err := r.box.Open(secretbox.RegistryFilePlace(sealedDir, filepath.ToSlash(filepath.Clean(ref))), string(data))
	if err != nil {
		return nil, fmt.Errorf("read secret %q: %w", ref, err)
	}
	return plain, nil
}
