package sessionmanager

import (
	"bytes"
	"os"
	"testing"
)

func readWire(t *testing.T, path string) [][]byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
}

// readGolden returns a turn's expected events: what the legacy runner gave for
// the same recorded turn before it was removed.
func readGolden(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(raw))
}
