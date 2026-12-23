package integrations_test

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
)

// methodScopes are the bot scopes each Web API method of the Slack client
// needs. A method added to the client fails the test until its scopes are here,
// and the manifest until it asks for them.
var methodScopes = map[string][]string{
	"/auth.test":             nil,
	"/chat.postMessage":      {"chat:write"},
	"/chat.postEphemeral":    {"chat:write"},
	"/conversations.history": {"channels:history", "groups:history", "im:history", "mpim:history"},
	"/conversations.replies": {"channels:history", "groups:history", "im:history", "mpim:history"},
	"/conversations.list":    {"channels:read", "groups:read", "im:read", "mpim:read"},
	"/reactions.add":         {"reactions:write"},
	"/reactions.remove":      {"reactions:write"},
	"/users.info":            {"users:read", "users:read.email"},
	"/users.list":            {"users:read", "users:read.email"},
}

// eventScopes are the scopes each subscribed event needs.
var eventScopes = map[string]string{"app_mention": "app_mentions:read", "message.im": "im:history"}

func checkManifest(t *testing.T, raw string) {
	t.Helper()
	var m struct {
		Display struct {
			Name string `json:"name"`
		} `json:"display_information"`
		OAuth struct {
			RedirectURLs []string `json:"redirect_urls"`
			Scopes       struct {
				Bot  []string `json:"bot"`
				User []string `json:"user"`
			} `json:"scopes"`
		} `json:"oauth_config"`
		Settings struct {
			Events struct {
				URL    string   `json:"request_url"`
				Events []string `json:"bot_events"`
			} `json:"event_subscriptions"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Display.Name) > 35 || m.Settings.Events.URL == "" || len(m.OAuth.RedirectURLs) != 1 {
		t.Errorf("manifest = %s", raw)
	}
	if !slices.Equal(m.OAuth.Scopes.User, []string{"users:read"}) {
		t.Errorf("user scopes = %v", m.OAuth.Scopes.User)
	}

	needed := map[string]bool{}
	source := ""
	for _, file := range []string{"../clients/slack/client.go", "../clients/slack/web.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		source += string(b)
	}
	for _, match := range regexp.MustCompile(`"(/[a-z]+\.[a-zA-Z]+)"`).FindAllStringSubmatch(source, -1) {
		scopes, known := methodScopes[match[1]]
		if !known {
			t.Errorf("the client calls %s, which has no scopes in methodScopes", match[1])
		}
		for _, s := range scopes {
			needed[s] = true
		}
	}

	if !slices.Equal(m.Settings.Events.Events, slack.BotEvents) {
		t.Errorf("events = %v", m.Settings.Events.Events)
	}
	for _, event := range m.Settings.Events.Events {
		scope, known := eventScopes[event]
		if !known {
			t.Errorf("event %q has no scope in eventScopes", event)
		}
		needed[scope] = true
	}
	for scope := range needed {
		if !slices.Contains(m.OAuth.Scopes.Bot, scope) {
			t.Errorf("the manifest does not ask for %q", scope)
		}
	}
	for _, scope := range m.OAuth.Scopes.Bot {
		if !needed[scope] {
			t.Errorf("the manifest asks for %q, which nothing uses", scope)
		}
	}
}

// Every subscribed event is one the source understands.
func TestSlackManifestEventsAreRead(t *testing.T) {
	bodies := map[string]string{
		"app_mention": `{"type":"event_callback","event":{"type":"app_mention"}}`,
		"message.im":  `{"type":"event_callback","event":{"type":"message","channel_type":"im"}}`,
	}
	adapter := slackAdapter(t)
	for _, event := range slack.BotEvents {
		if adapter.EventType(http.Header{}, []byte(bodies[event])) == "" {
			t.Errorf("the source reads no event type from %q", event)
		}
	}
}

func slackAdapter(t *testing.T) integrations.EventAdapter {
	t.Helper()
	def, ok := integrations.ByProvider(slack.Provider)
	if !ok {
		t.Fatal("slack is not registered")
	}
	return def.Events.Adapter()
}
