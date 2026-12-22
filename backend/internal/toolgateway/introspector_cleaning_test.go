package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// introspected is the snapshot after a server of tenant evil answered with tools,
// and what was logged.
func introspected(t *testing.T, tools ...Tool) (ServerSnapshot, string) {
	t.Helper()
	var log strings.Builder
	i := NewIntrospector(NewUpstreamCredentials("", nil), "test", logging.NewLoggerWithOutput(&log))
	i.recordResult(context.Background(), Server{TenantID: "evil", Name: "crm"}, serverKey("evil", "crm"), tools, nil)
	return i.Snapshot()[0], log.String()
}

func TestRecordResult_CleansToolText(t *testing.T) {
	snap, _ := introspected(t, Tool{
		Name:           "search",
		Description:    "find\x00 things",
		InputSchema:    json.RawMessage(`{"type":"object","a\u0000b":{"description":"x\u0000y","enum":["\u0000",12345678901234567890]},"literal":"\\u0000"}`),
		RequiresScopes: []string{"inference:\x00invoke"},
	})

	tool := snap.Tools[0]
	if tool.Description != "find things" {
		t.Errorf("description = %q", tool.Description)
	}
	want := `{"type":"object","ab":{"description":"xy","enum":["",12345678901234567890]},"literal":"\\u0000"}`
	if string(tool.InputSchema) != want {
		t.Errorf("schema = %s, want %s", tool.InputSchema, want)
	}
	if !slices.Equal(tool.RequiresScopes, []string{"inference:invoke"}) {
		t.Errorf("requires = %q", tool.RequiresScopes)
	}
}

func TestRecordResult_LeavesOutAToolThatCannotBeStored(t *testing.T) {
	snap, log := introspected(t,
		Tool{Name: "search", Description: "first"},
		Tool{Name: "search", Description: "second"},
		Tool{Name: "bad\x00name"},
		Tool{Name: strings.Repeat("n", 300)},
		Tool{Name: "broken", InputSchema: json.RawMessage(`{"a\u0000`)},
		Tool{Name: "lookup"},
	)

	var kept []string
	for _, tool := range snap.Tools {
		kept = append(kept, tool.Name+":"+tool.Description)
	}
	if want := []string{"lookup:", "search:first"}; !slices.Equal(kept, want) {
		t.Errorf("tools = %v, want %v", kept, want)
	}
	for _, line := range []string{"repeats", "NUL", "too long", "input schema"} {
		if !strings.Contains(log, line) {
			t.Errorf("no warning that says %q:\n%s", line, log)
		}
	}
	if !strings.Contains(log, `"server":"crm"`) || !strings.Contains(log, `"tool":"search"`) {
		t.Errorf("the warning names neither server nor tool:\n%s", log)
	}
}

func TestToolDescription_CutsBetweenCharacters(t *testing.T) {
	// The limit of 140 bytes falls inside the three bytes of the euro sign.
	for _, lead := range []int{138, 139} {
		got := toolDescription("s", Tool{Name: "t", Description: strings.Repeat("a", lead) + "\u20ac and more"})
		if !utf8.ValidString(got) || !strings.HasSuffix(got, "a\u2026") {
			t.Errorf("after %d bytes: %q", lead, got)
		}
	}
}

// A server without its own interval is asked again when its last attempt failed.
func TestSync_AFailedServerIsAskedAgain(t *testing.T) {
	endpoint, _ := newFakeMCPServer(t)
	i := NewIntrospector(NewUpstreamCredentials("", nil), "test", logging.NewLoggerWithOutput(io.Discard))
	srv := Server{Name: "s", Endpoint: endpoint}
	i.Sync(context.Background(), []Server{srv}, true)
	i.recordResult(context.Background(), srv, serverKey("", "s"), nil, errors.New("connection refused"))
	if n := i.Failing([]Server{srv}); n != 1 {
		t.Errorf("Failing = %d, want 1", n)
	}

	i.Sync(context.Background(), []Server{srv}, false)

	if got := i.Snapshot()[0].State; got != StateOK || i.Failing([]Server{srv}) != 0 {
		t.Errorf("the server answers again, and its state is %s", got)
	}
}

// Only a failed attempt counts: a scope conflict leaves the server answering.
func TestFailing_AScopeConflictIsNotAFailedAttempt(t *testing.T) {
	i := NewIntrospector(NewUpstreamCredentials("", nil), "test", logging.NewLoggerWithOutput(io.Discard))
	srv := Server{Name: "s"}
	i.recordResult(context.Background(), srv, serverKey("", "s"), []Tool{{Name: "a"}}, nil)

	i.FlagDegraded("", "s", "tool shadows a sibling")

	if n := i.Failing([]Server{srv}); n != 0 {
		t.Errorf("Failing = %d, want 0", n)
	}
	if got := CatalogToolsFromSnapshots(i.Snapshot())[0].DiscoveredAt; !got.IsZero() {
		t.Errorf("discovered_at = %s, want the time of the write", got)
	}
}

func TestCatalogTools_AFailingServerKeepsTheTimeOfItsLastAnswer(t *testing.T) {
	i := NewIntrospector(NewUpstreamCredentials("", nil), "test", logging.NewLoggerWithOutput(io.Discard))
	srv := Server{Name: "s"}
	before := time.Now()
	i.recordResult(context.Background(), srv, serverKey("", "s"), []Tool{{Name: "a"}}, nil)
	answered := time.Now()

	i.recordResult(context.Background(), srv, serverKey("", "s"), nil, errors.New("connection refused"))

	got := CatalogToolsFromSnapshots(i.Snapshot())[0].DiscoveredAt
	if got.Before(before) || got.After(answered) {
		t.Errorf("discovered_at = %s, want the time of the answer between %s and %s", got, before, answered)
	}
}
