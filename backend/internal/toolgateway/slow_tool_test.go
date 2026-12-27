package toolgateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// slowServer is an MCP server whose one tool works until the test ends, and does
// not stop when the gateway gives up.
func slowServer(t *testing.T) Server {
	t.Helper()
	done := make(chan struct{})
	upstream := mcpkit.NewServer("fake", "v0")
	upstream.AddTool(&sdk.Tool{Name: "build_report", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			<-done
			return &sdk.CallToolResult{}, nil
		})
	ts := httptest.NewServer(mcpkit.NewController("/mcp", upstream).Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(func() { close(done) })
	return Server{Name: "slow", Endpoint: ts.URL + "/mcp"}
}

func TestToolsCall_SaysThatATimedOutToolMayHaveDoneItsWork(t *testing.T) {
	reg := &Registry{servers: []Server{slowServer(t)}, loaded: true}
	proxy := NewProxy(NewUpstreamCredentials("", nil), "test", logging.NewLogger()).WithCallTimeout(300 * time.Millisecond)
	c := NewMCPController(nil, &fakeEval{checkOK: true}, &memCatalog{}, reg, proxy, tokentest.Blocklist{}, "/v1", logging.NewLogger())

	_, resp := doRPC(t, c, "slow", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"build_report"}}`)

	if resp.Error == nil || !strings.Contains(resp.Error.Message, "did not answer within 300ms") || !strings.Contains(resp.Error.Message, "check before you call it again") {
		t.Errorf("error = %+v, want the time it had and a warning about a second call", resp.Error)
	}
}

func TestCallTool_TimeLimit(t *testing.T) {
	proxy := func() *Proxy { return NewProxy(NewUpstreamCredentials("", nil), "test", logging.NewLogger()) }
	if got := proxy().timeout; got != 10*time.Minute {
		t.Errorf("a tool has %s, want 10m", got)
	}
	if got := proxy().WithCallTimeout(time.Hour).timeout; got != 12*time.Minute {
		t.Errorf("a tool has %s, want no more than the harnesses wait for", got)
	}
}
