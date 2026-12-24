package architecture

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/keelgatemcp"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type testProduct struct{}

func (testProduct) ProductName() string { return "Test" }

// The replace tool clears every field it does not send. A field the API has and the tool cannot name is lost on each
// replace, so the two lists have to agree.
func TestEnvironmentReplaceToolNamesEveryField(t *testing.T) {
	ctx := context.Background()
	here, there := sdk.NewInMemoryTransports()
	srv := keelgatemcp.NewServer(keelgatemcp.Backends{}, keelgatejson.NewClient(logging.NewLogger()), testProduct{})
	if _, err := srv.Connect(ctx, there, nil); err != nil {
		t.Fatal(err)
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name != "agents.environments.replace" {
			continue
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		request := reflect.TypeFor[agents.EnvironmentRequest]()
		for i := range request.NumField() {
			name, _, _ := strings.Cut(request.Field(i).Tag.Get("json"), ",")
			if _, ok := schema.Properties[name]; !ok && name != "-" {
				t.Errorf("agents.environments.replace has no %s, so it clears it", name)
			}
		}
		return
	}
	t.Fatal("no agents.environments.replace tool")
}
