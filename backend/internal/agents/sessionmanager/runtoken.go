package sessionmanager

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

// runTokenHeader carries the run's own credential on the /internal routes.
const runTokenHeader = "X-Keelgate-Run-Token"

// The /internal routes authenticate the caller as loopback in this container,
// which every subprocess of every run on this instance satisfies. The run token is
// what makes a caller a particular run.
//
// It lives in the run's workspace, the one place a sibling run cannot reach:
// keelgate-session-runner confines each agent to its own workDir and a Landlock
// domain of its own, so neither another run's files nor its environment are
// readable. On the workspace volume it also survives a container restart, which
// is what lets a restarted session-manager verify a caller at all.
//
// It sits outside .sandbox-exec/ so an agent clearing its descriptor keeps the
// ability to ask for a new one.
func runTokenFile(workspaces, runID string) (dir, name string, ok bool) {
	if !runfs.IsRunID(runID) {
		return "", "", false
	}
	return filepath.Join(workspaces, runID), filepath.Join(".keelgate", "run-token"), true
}

// runTokenLength is that of a minted token, in hex digits.
const runTokenLength = 64

// readRunToken returns the run's token, or empty without one. The file is in the
// run's workspace, so what the run put in its place is read as no token.
func readRunToken(root *os.Root, name string) string {
	token := readSmallIn(root, name)
	if raw, err := hex.DecodeString(token); err != nil || hex.EncodedLen(len(raw)) != runTokenLength {
		return ""
	}
	return token
}

// mintRunToken returns the run's token, generating and storing one on first
// call. An existing token is returned unchanged: a second create request for a
// live run must not invalidate the token its subprocess already holds.
//
// The file is written through an os.Root on the run's workspace, as the sandbox
// descriptor is, so a link the run plants never leads to another run's token.
func mintRunToken(workspaces, runID string) (string, error) {
	dir, name, ok := runTokenFile(workspaces, runID)
	if !ok {
		return "", fmt.Errorf("run id %q is not a single path segment", runID)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create run workspace: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open run workspace: %w", err)
	}
	defer root.Close()
	if existing := readRunToken(root, name); existing != "" {
		return existing, nil
	}

	raw := make([]byte, runTokenLength/2)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate run token: %w", err)
	}
	token := hex.EncodeToString(raw)

	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return "", fmt.Errorf("create run token dir: %w", err)
	}
	// Opening a pipe to write waits for its reader, so what is there goes first.
	if err := root.RemoveAll(name); err != nil {
		return "", fmt.Errorf("replace run token: %w", err)
	}
	if err := root.WriteFile(name, []byte(token), 0o600); err != nil {
		return "", fmt.Errorf("write run token: %w", err)
	}
	return token, nil
}

// verifyRunToken reports whether presented is this run's token. Comparison is
// constant time, since a caller can retry freely.
//
// A run with no stored token never verifies, so a missing or unreadable file
// refuses the call rather than admitting it.
func verifyRunToken(workspaces, runID, presented string) bool {
	if presented == "" {
		return false
	}
	dir, name, ok := runTokenFile(workspaces, runID)
	if !ok {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	want := readRunToken(root, name)
	return want != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(want)) == 1
}
