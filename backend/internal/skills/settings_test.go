package skills

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

const secretValue = "s3cr3t-value"

// withOptions gives the stored plugin options, a local server that uses one and
// one that needs a secret, and a remote server at url.
func withOptions(url string) func(*SourcePlugin) {
	return func(p *SourcePlugin) {
		p.Options = []skillsclient.PluginOption{
			{Key: "site", Type: "string", Title: "Site"},
			{Key: "port", Type: "number", Default: "80"},
			{Key: "token", Type: "string", Title: "Token", Sensitive: true},
		}
		server := func(name string, s skillsclient.ServerPart) skillsclient.Component {
			return skillsclient.Component{ID: "mcp_server:" + name, Kind: skillsclient.KindMCPServer, Name: name, Server: &s}
		}
		p.Components = []skillsclient.Component{
			server("local", skillsclient.ServerPart{Transport: skillsclient.TransportStdio, Command: "npx", Args: []string{"${user_config.site}"}}),
			server("locked", skillsclient.ServerPart{Transport: skillsclient.TransportStdio, Command: "npx", Args: []string{"${user_config.token}"}}),
			server("remote", skillsclient.ServerPart{Transport: skillsclient.TransportHTTP, URL: url}),
		}
	}
}

func setValues(t *testing.T, f *sourceFixture, values string) error {
	t.Helper()
	var req OptionsRequest
	if err := json.Unmarshal([]byte(`{"values":`+values+`}`), &req); err != nil {
		t.Fatal(err)
	}
	_, err := f.sources.SetOptions(t.Context(), "t1", alice, "tools", "review", req)
	return err
}

// A secret never gets in: it is refused whole, and is in nothing that is
// stored, answered or recorded.
func TestOptions_SecretRefused(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript, withOptions("https://a.example.com/mcp"))
	var refused *OptionsError
	err := setValues(t, f, `{"token":"`+secretValue+`","site":"eu"}`)
	if !errors.As(err, &refused) || refused.Fields["token"] == "" || strings.Contains(err.Error(), secretValue) {
		t.Fatalf("set = %v", err)
	}
	state, _ := f.store.GetSource(t.Context(), "t1", "tools")
	detail := pluginDetail(t, f)
	held, _ := json.Marshal([]any{state, detail, f.store.events})
	if len(state.Options) != 0 || strings.Contains(string(held), secretValue) {
		t.Errorf("held = %s", held)
	}
	if apiErr := apiError(err); apiErr.StatusCode != 400 {
		t.Errorf("status = %d", apiErr.StatusCode)
	}
}

func TestOptions_ValuesAndPrograms(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript, withOptions("https://a.example.com/mcp"))
	pluginBundle(t, f)
	part := func() (string, string) {
		p := resolve(t, f, harnesses.ClaudeCode).Plugins[0]
		return partStates(p)["mcp_server:local"], partStates(p)["mcp_server:locked"]
	}
	if local, locked := part(); local != skillsclient.PartBlocked || locked != skillsclient.PartBlocked {
		t.Errorf("without a value = %q %q", local, locked)
	}
	for values, field := range map[string]string{`{"site":1}`: "site", `{"port":"x"}`: "port", `{"none":"x"}`: "none"} {
		var refused *OptionsError
		if err := setValues(t, f, values); !errors.As(err, &refused) || refused.Fields[field] == "" {
			t.Errorf("%s = %v", values, err)
		}
	}
	if err := setValues(t, f, `{"site":"eu"}`); err != nil {
		t.Fatal(err)
	}
	if e := f.store.events[len(f.store.events)-1]; e.Type != events.SkillPluginUpdated || e.Changed[0] != "options" {
		t.Errorf("event = %+v", e)
	}
	acceptPrograms(t, f, "mcp_server:local")
	p := resolve(t, f, harnesses.ClaudeCode).Plugins[0]
	if len(p.Components) != 1 || p.Components[0].Server.Args[0] != "eu" || p.Options["site"] != "eu" || p.Options["token"] != "" {
		t.Fatalf("plugin = %+v", p)
	}
	// Another value asks for acceptance again, also when it is set back.
	for _, values := range []string{`{"site":"us"}`, `{"site":"eu"}`} {
		if err := setValues(t, f, values); err != nil {
			t.Fatal(err)
		}
		if local, _ := part(); local != skillsclient.PartNotAccepted {
			t.Errorf("after %s = %q", values, local)
		}
	}
	// A value survives an update while the option takes it.
	storePlugin(t, f, pluginScript, withOptions("https://a.example.com/mcp"))
	if d := pluginDetail(t, f); !d.Options[0].Set || string(d.Options[0].Value) != `"eu"` || d.Options[2].Set {
		t.Errorf("options = %+v", d.Options)
	}
	storePlugin(t, f, pluginScript, func(p *SourcePlugin) {
		p.Options = []skillsclient.PluginOption{{Key: "site", Type: "number"}}
	})
	if d := pluginDetail(t, f); d.Options[0].Set {
		t.Errorf("a value of another type stayed: %+v", d.Options)
	}
}

func TestServers_Connection(t *testing.T) {
	for url, want := range map[string]string{
		"https://a.example.com/mcp":    notConnected,
		"http://a.example.com/mcp":     impossible,
		"https://localhost/mcp":        impossible,
		"https://127.0.0.1/mcp":        impossible,
		"https://10.1.2.3/mcp":         impossible,
		"https://169.254.169.254/":     impossible,
		"https://[fd00::1]/mcp":        impossible,
		"https://mcp.internal/mcp":     impossible,
		"https://printer.local/mcp":    impossible,
		"https://${user_config.site}/": impossible,
		"https://identity:8080/mcp":    impossible,
	} {
		f := newSourceFixture(t)
		storePlugin(t, f, pluginScript, withOptions(url))
		got := pluginDetail(t, f).Components[2].Connection
		if got.State != want || (want == impossible) != (got.Reason != "") {
			t.Errorf("%s = %+v", url, got)
		}
	}

	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript, withOptions("https://a.example.com/mcp"))
	connect := func(digest string) error {
		_, err := f.sources.ConnectServer(t.Context(), "t1", alice, "tools", "review", "remote", ConnectRequest{Server: "linear", Digest: digest})
		return err
	}
	if err := connect("stale"); !errors.Is(err, ErrSourceConflict) {
		t.Errorf("stale digest = %v", err)
	}
	if err := connect(pluginDetail(t, f).Components[2].Connection.Digest); err != nil {
		t.Fatal(err)
	}
	if d := pluginDetail(t, f); d.Components[2].Connection.State != connected || d.Servers != (ServerCounts{Total: 1, Connected: 1}) {
		t.Errorf("connected = %+v %+v", d.Components[2].Connection, d.Servers)
	}
	storePlugin(t, f, pluginScript, withOptions("https://b.example.com/mcp"))
	got := pluginDetail(t, f).Components[2].Connection
	if got.State != changedSince || got.Server != "linear" || got.Previous == nil || got.Previous.URL != "https://a.example.com/mcp" {
		t.Errorf("changed = %+v", got)
	}
	d, err := f.sources.DisconnectServer(t.Context(), "t1", "tools", "review", "remote")
	if err != nil || d.Components[2].Connection.State != notConnected {
		t.Errorf("disconnected = %v", err)
	}
	if _, err := f.sources.DisconnectServer(t.Context(), "t1", "tools", "review", "local"); !errors.Is(err, ErrPluginNotFound) {
		t.Errorf("a program = %v", err)
	}
}
