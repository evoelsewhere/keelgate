package policy

import (
	"slices"
	"strings"
	"testing"
)

func TestFactoryLimit_NamesWhatIsOver(t *testing.T) {
	everything := []string{
		"inference:invoke", "inference:anthropic:sonnet:use", "mcp:invoke", "mcp:github:create_review:use", "connection:prod:contents:read",
		"skills:bundle:review:use", "egress:api.example.com:connect", "egress:api.github.com:connector", "agents:runs:write",
	}
	for name, tc := range map[string]struct {
		limit  FactoryLimit
		scopes []string
		want   []string
	}{
		"nothing is limited": {FactoryLimit{Internet: InternetAny}, everything, nil},
		"nothing is allowed": {
			FactoryLimit{Connections: []string{}, Tools: []string{}, Models: []string{}, Skills: []string{}, Internet: InternetNone}, everything,
			[]string{"the connection prod", "the host api.example.com", "the model anthropic/sonnet", "the skills of review", "the tool github:create_review"},
		},
		"all of it is allowed": {
			FactoryLimit{
				Connections: []string{"prod"}, Tools: []string{"github"}, Models: []string{"anthropic/*"}, Skills: []string{"review"},
				Internet: InternetHosts, Hosts: []string{"*.example.com"},
			}, everything, nil,
		},
		"one tool and one model": {
			FactoryLimit{Tools: []string{"github:list_prs"}, Models: []string{"anthropic/haiku"}, Internet: InternetAny}, everything,
			[]string{"the model anthropic/sonnet", "the tool github:create_review"},
		},
		"a scope over everything": {
			FactoryLimit{Connections: []string{"prod"}, Tools: []string{"github"}, Models: []string{"anthropic/*"}, Skills: []string{"review"}, Internet: InternetHosts, Hosts: []string{"a.example.com"}},
			[]string{"connection:read", "mcp:use", "inference:use", "skills:bundle:use", "egress:connect"},
			[]string{"every connection", "every model", "every skill", "every tool", "the open internet"},
		},
		"a name that only starts alike": {
			FactoryLimit{Connections: []string{"prod"}, Tools: []string{"git"}, Models: []string{"anth/*"}, Internet: InternetHosts, Hosts: []string{"*.example.com", "example.org"}},
			[]string{"connection:production:read", "mcp:github:x:use", "inference:anthropic:sonnet:use", "egress:badexample.com:connect", "egress:example.com:connect", "egress:a.example.org:connect"},
			[]string{"the connection production", "the host a.example.org", "the host badexample.com", "the host example.com", "the model anthropic/sonnet", "the tool github:x"},
		},
	} {
		if err := tc.limit.Clean(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := tc.limit.Over(tc.scopes); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	var none *FactoryLimit
	if none.Over(everything) != nil || none.OverTrigger("a", "b", "c/d") != nil || none.Limits() {
		t.Error("no limit limits something")
	}
}

func TestFactoryLimitError_NamesTheFirst(t *testing.T) {
	var over []string
	for i := range 12 {
		over = append(over, "host-"+string(rune('a'+i)))
	}
	if got := FactoryLimitError(over[:10]).Error(); !strings.HasSuffix(got, "host-i, host-j") {
		t.Errorf("ten = %q", got)
	}
	if got := FactoryLimitError(over).Error(); !strings.HasSuffix(got, "host-i, host-j and 2 more") {
		t.Errorf("twelve = %q", got)
	}
}

func TestFactoryLimit_Triggers(t *testing.T) {
	l := FactoryLimit{Connections: []string{"gh-prod", "team-slack"}, Models: []string{"openai/mini"}, Internet: InternetAny}
	for _, tc := range []struct{ integration, connection, model, want string }{
		{"github", "gh-prod", "", ""},
		{"team-slack", "slack-1", "openai/mini", ""},
		{"github", "gh-test", "openai/big", "the integration github|the model openai/big"},
		{"", "", "", ""}, // A generic source belongs to no integration.
	} {
		if got := strings.Join(l.OverTrigger(tc.integration, tc.connection, tc.model), "|"); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

func TestFactoryLimit_Clean(t *testing.T) {
	l := FactoryLimit{Tools: []string{" github ", "", "github"}, Skills: []string{}, Hosts: []string{"a.example.com"}}
	if err := l.Clean(); err != nil || !slices.Equal(l.Tools, []string{"github"}) || l.Skills == nil || l.Models != nil || l.Internet != InternetAny || l.Hosts != nil {
		t.Errorf("clean = %+v, %v", l, err)
	}
	for name, bad := range map[string]FactoryLimit{
		"a model without a family": {Models: []string{"sonnet"}},
		"another internet":         {Internet: "some"},
		"an address for a host":    {Internet: InternetHosts, Hosts: []string{"https://example.com"}},
		"a star in the middle":     {Internet: InternetHosts, Hosts: []string{"a.*.com"}},
		"a negative amount":        {MonthlyUSD: -1},
		"too many":                 {Skills: strings.Split(strings.Repeat("x,", 501)+"y", ",")},
	} {
		if name == "too many" {
			for i := range bad.Skills {
				bad.Skills[i] += string(rune('a'+i%26)) + strings.Repeat("b", i/26)
			}
		}
		if err := bad.Clean(); err == nil {
			t.Errorf("%s passes", name)
		}
	}
	if (&FactoryLimit{Internet: InternetAny}).Limits() || !(&FactoryLimit{Internet: InternetAny, Skills: []string{}}).Limits() {
		t.Error("an empty list limits, and nothing else does")
	}
}
