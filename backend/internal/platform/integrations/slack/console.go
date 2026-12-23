package slack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// The bot scopes of a console Slack app. Without a required one the app
// receives no event or cannot answer; the others are each a tool or run state.
var (
	RequiredScopes = []string{"app_mentions:read", "chat:write", "im:history"}
	OptionalScopes = []string{
		"channels:history", "channels:read", "groups:history", "groups:read", "im:read",
		"mpim:history", "mpim:read", "reactions:write", "users:read", "users:read.email",
	}
)

// BotEvents are the events the app subscribes to.
var BotEvents = []string{"app_mention", "message.im"}

const (
	// maxAppName and maxBotName are Slack's limits of a manifest.
	maxAppName = 35
	maxBotName = 80
)

// ManifestScopes is every bot scope of the manifest, sorted.
func ManifestScopes() []string {
	out := slices.Concat(RequiredScopes, OptionalScopes)
	slices.Sort(out)
	return out
}

// Manifest is the Slack app manifest a person creates the app from, as JSON. It
// holds no secret. name is the app's name, webhookURL receives the events and
// callbackURL ends a person's sign-in.
func Manifest(name, webhookURL, callbackURL string) (string, error) {
	type m = map[string]any
	name = truncate(strings.TrimSpace(name), maxAppName)
	raw, err := json.Marshal(m{
		"display_information": m{"name": name},
		"features": m{
			"bot_user": m{"display_name": botName(name), "always_online": true},
			// Without the messages tab nobody can send the app a direct message.
			"app_home": m{"messages_tab_enabled": true, "messages_tab_read_only_enabled": false},
		},
		"oauth_config": m{
			"redirect_urls": []string{callbackURL},
			"scopes":        m{"bot": ManifestScopes(), "user": definition{}.OAuth(integrations.Endpoints{}).Scopes},
		},
		"settings": m{
			"event_subscriptions":    m{"request_url": webhookURL, "bot_events": BotEvents},
			"org_deploy_enabled":     false,
			"socket_mode_enabled":    false,
			"token_rotation_enabled": false,
		},
	})
	return string(raw), err
}

// botName keeps what Slack allows in a bot's name.
func botName(name string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		case r == ' ':
			return '-'
		}
		return -1
	}, strings.ToLower(name))
	if out == "" {
		out = "agent"
	}
	return truncate(out, maxBotName)
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimRight(string([]rune(s)[:n]), " -.")
}

// Connector checks a bot token of the console's Slack form.
type Connector struct {
	client *slackclient.Client
}

// NewConnector returns the check. It calls slack.com only.
func NewConnector(client *slackclient.Client) *Connector {
	return &Connector{client: client}
}

// CheckConsole implements integrations.ConsoleConnector with auth.test.
func (c *Connector) CheckConsole(ctx context.Context, in integrations.ConsoleInput) (integrations.ConsoleAccount, error) {
	var none integrations.ConsoleAccount
	refuse := func(reason string, scopes ...string) (integrations.ConsoleAccount, error) {
		return none, &integrations.CheckError{Field: integrations.FieldToken, Reason: reason, Scopes: scopes}
	}
	// A user token passes auth.test too, and the tools and events are the bot's.
	if !strings.HasPrefix(in.Token, "xoxb-") {
		return refuse(integrations.ReasonWrongKind)
	}
	id, status, err := c.client.AuthTest(ctx, defaultAPI, in.Token)
	var refused *slackclient.RefusedError
	switch {
	case errors.As(err, &refused) && refused.Code == "token_expired":
		return refuse(integrations.ReasonExpired)
	case errors.As(err, &refused) && refused.Code == "ratelimited":
		return refuse(integrations.ReasonRateLimited)
	case errors.As(err, &refused), status == http.StatusUnauthorized, status == http.StatusForbidden:
		return refuse(integrations.ReasonInvalidCredential)
	case err != nil:
		return refuse(httpclient.CheckFailure(status, err))
	case id.BotID == "":
		return refuse(integrations.ReasonWrongKind)
	case !teamIDPattern.MatchString(id.TeamID):
		// An Enterprise Grid org token names no single workspace.
		return refuse(integrations.ReasonWrongKind)
	}
	if missing := integrations.Without(RequiredScopes, id.Scopes); len(missing) > 0 {
		return refuse(integrations.ReasonMissingScope, missing...)
	}
	return integrations.ConsoleAccount{
		ID: id.TeamID, Name: id.Team,
		Warnings: integrations.MissingScopes(integrations.FieldToken, id.Scopes, OptionalScopes),
	}, nil
}

// CreateAppURL is the page on which Slack creates an app from the manifest.
func CreateAppURL(manifest string) string {
	return "https://api.slack.com/apps?" + url.Values{"new_app": {"1"}, "manifest_json": {manifest}}.Encode()
}
