package toolgateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func testLogger() logging.Logger { return logging.NewLogger() }

func TestLoadServers(t *testing.T) {
	ctx := context.Background()
	log := testLogger()

	t.Run("empty path → not found", func(t *testing.T) {
		servers, found, _, err := loadServers(ctx, "", log)
		if err != nil || found || servers != nil {
			t.Errorf("empty path → (%v,%v,%v), want (nil,false,nil)", servers, found, err)
		}
	})

	t.Run("absent file → not found", func(t *testing.T) {
		_, found, _, err := loadServers(ctx, filepath.Join(t.TempDir(), "nope.json"), log)
		if err != nil || found {
			t.Errorf("absent file → found=%v err=%v, want false,nil", found, err)
		}
	})

	t.Run("empty content → found, zero servers", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "servers.json")
		if err := os.WriteFile(p, []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		servers, found, _, err := loadServers(ctx, p, log)
		if err != nil || !found || len(servers) != 0 {
			t.Errorf("empty array → (%v,%v,%v), want ([],true,nil)", servers, found, err)
		}
	})

	t.Run("parses entries", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "servers.json")
		body := `[{"tenant_id":"","name":"keelgate","endpoint":"http://mcp:8095/mcp","transport":"streamable-http","reintrospect_interval_seconds":900,"caller_identity":"forward"}]`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		servers, found, _, err := loadServers(ctx, p, log)
		if err != nil || !found || len(servers) != 1 {
			t.Fatalf("parse → (%v,%v,%v)", servers, found, err)
		}
		s := servers[0]
		if s.Name != "keelgate" || s.Endpoint != "http://mcp:8095/mcp" || s.CallerIdentity != "forward" || s.ReintrospectIntervalSeconds != 900 {
			t.Errorf("parsed entry wrong: %+v", s)
		}
	})

	t.Run("malformed JSON → error", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "servers.json")
		if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := loadServers(ctx, p, log); err == nil {
			t.Error("malformed JSON should error")
		}
	})
}

// TestAllSeenOrRetained covers the prune-guard predicate: every listed server
// must be OK or Degraded-with-tools; a never-seen or Degraded-without-tools
// server defers the prune.
func TestAllSeenOrRetained(t *testing.T) {
	ctx := context.Background()
	i := NewIntrospector(NewUpstreamCredentials("", nil), "test", testLogger())

	ok := Server{TenantID: "", Name: "ok"}
	degRetained := Server{TenantID: "", Name: "deg-retained"}
	degEmpty := Server{TenantID: "", Name: "deg-empty"}
	pending := Server{TenantID: "", Name: "pending"}

	// ok: introspected successfully with one tool.
	i.recordResult(ctx, ok, serverKey(ok.TenantID, ok.Name), []Tool{{Name: "t"}}, nil)
	// deg-retained: was OK once (has tools), then failed → degraded, tools kept.
	i.recordResult(ctx, degRetained, serverKey(degRetained.TenantID, degRetained.Name), []Tool{{Name: "t"}}, nil)
	i.recordResult(ctx, degRetained, serverKey(degRetained.TenantID, degRetained.Name), nil, errors.New("boom"))
	// deg-empty: failed on first contact → degraded, no tools.
	i.recordResult(ctx, degEmpty, serverKey(degEmpty.TenantID, degEmpty.Name), nil, errors.New("boom"))

	snaps := i.Snapshot()
	if !AllSeenOrRetained([]Server{ok}, snaps) {
		t.Error("ok server should satisfy prune-guard")
	}
	if !AllSeenOrRetained([]Server{ok, degRetained}, snaps) {
		t.Error("ok + degraded-with-tools should satisfy prune-guard")
	}
	if AllSeenOrRetained([]Server{ok, degEmpty}, snaps) {
		t.Error("degraded-without-tools should defer prune")
	}
	if AllSeenOrRetained([]Server{ok, pending}, snaps) {
		t.Error("never-seen server should defer prune")
	}

	// A server reached after the capture must not make the captured keep-list prunable.
	stale := snaps
	i.recordResult(ctx, pending, serverKey(pending.TenantID, pending.Name), []Tool{{Name: "t"}}, nil)
	if AllSeenOrRetained([]Server{ok, pending}, stale) {
		t.Error("a server reached after the capture made an incomplete keep-list prunable")
	}

	// Degraded-with-tools must still expose its retained tools in the snapshot.
	for _, s := range i.Snapshot() {
		if s.Server.Name == "deg-retained" {
			if s.State != StateDegraded || len(s.Tools) != 1 {
				t.Errorf("deg-retained snapshot = state %q tools %d, want degraded + 1 retained", s.State, len(s.Tools))
			}
		}
	}
}

func TestMarshalSchema(t *testing.T) {
	if got := string(marshalSchema(nil)); got != "{}" {
		t.Errorf("nil schema = %q, want {}", got)
	}
	if got := string(marshalSchema(map[string]any{"type": "object"})); got != `{"type":"object"}` {
		t.Errorf("schema = %q", got)
	}
}
