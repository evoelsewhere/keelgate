package v1alpha1_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

const tenantDoc = `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata: {name: acme}
spec: {displayName: Acme, oidc: {issuerURL: "https://idp.test", clientID: acme}}
`

// rule is one validation rule of a kind: a document that satisfies it and one
// that breaks it with the message it carries.
type rule struct {
	kind           string
	accept, reject string // YAML of metadata and spec, in flow style
	message        string
}

var rules = []rule{
	{"Environment", `{metadata: {name: go-build}, spec: {displayName: E}}`, `{metadata: {name: go.build}, spec: {displayName: E}}`, "DNS label"},
	{"Agent", `{metadata: {name: code-reviewer}, spec: {displayName: A, model: {family: f, name: m1}}}`, `{metadata: {name: 1-reviewer}, spec: {displayName: A, model: {family: f, name: m1}}}`, "DNS-1035"},
	{"Agent", `{metadata: {name: reviewer}, spec: {displayName: A, model: {family: f, name: m1}}}`, `{metadata: {name: session-manager-pool}, spec: {displayName: A, model: {family: f, name: m1}}}`, "must not be delegated"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, identityMode: delegated}}`, `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, identityMode: root}}`, "spec.identityMode"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, maxConcurrentRuns: 1}}`, `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, maxConcurrentRuns: -1}}`, "spec.maxConcurrentRuns"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, idleTimeoutSecs: 86400}}`, `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, idleTimeoutSecs: 86401}}`, "spec.idleTimeoutSecs"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, mcpTools: [{server: s, tools: [t]}]}}`, `{metadata: {name: a}, spec: {displayName: A, model: {family: f, name: m1}, mcpTools: [{server: s, tools: [t]}, {server: s, tools: [u]}]}}`, "listed twice"},
	{"VirtualModel", `{metadata: {name: m}, spec: {family: f, name: m1, displayName: M, strategy: weighted}}`, `{metadata: {name: m}, spec: {family: f, name: m1, displayName: M, strategy: random}}`, "spec.strategy"},
	{"VirtualModel", `{metadata: {name: m}, spec: {family: f, name: m1, displayName: M, routes: [{provider: "bedrock:us", modelID: x}]}}`, `{metadata: {name: m}, spec: {family: f, name: m1, displayName: M, routes: [{provider: bedrock, modelID: x}]}}`, "spec.routes[0].provider"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: manual, agent: a, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: manual, promptTemplate: p}}`, "set exactly one of agent, routing and message"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, eventType: e, message: {slack: {integration: i, channel: C012}}}}`, `{metadata: {name: t}, spec: {kind: event, eventType: e, message: {slack: {integration: i}}}}`, "spec.message.slack.channel"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, eventType: e, message: {slack: {integration: i, channel: C012}}}}`, `{metadata: {name: t}, spec: {kind: manual, message: {slack: {integration: i, channel: C012}}}}`, "message applies to webhook and event triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: webhook, agent: a, integration: i, eventType: e, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: webhook, agent: a, eventType: e, promptTemplate: p}}`, "a webhook trigger needs eventType and one of source and integration"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: webhook, agent: a, source: s, eventType: e, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: webhook, agent: a, source: s, integration: i, eventType: e, promptTemplate: p}}`, "set one of source and integration, not both"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: scheduled, agent: a, schedule: {cronExpression: "0 9 * * 1"}, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: scheduled, agent: a, promptTemplate: p}}`, "a scheduled trigger needs schedule"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, agent: a, eventType: e, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: event, agent: a, promptTemplate: p}}`, "an event trigger needs eventType"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, agent: a, eventType: e, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: event, agent: a, eventType: e, integration: i, promptTemplate: p}}`, "apply to webhook triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, agent: a, eventType: e, match: {a: [b]}, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: manual, agent: a, eventType: e, promptTemplate: p}}`, "apply to webhook and event triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: event, agent: a, eventType: e, ignoreOwnRuns: false, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: manual, agent: a, ignoreOwnRuns: false, promptTemplate: p}}`, "ignoreOwnRuns applies to event triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: manual, agent: a, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: manual, agent: a, schedule: {cronExpression: "0 9 * * 1"}, promptTemplate: p}}`, "schedule applies to scheduled triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: manual, agent: a, manual: {}, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: scheduled, agent: a, schedule: {cronExpression: "0 9 * * 1"}, manual: {}, promptTemplate: p}}`, "manual applies to manual triggers only"},
	{"Trigger", `{metadata: {name: t}, spec: {kind: manual, agent: a, maxParallel: 16, promptTemplate: p}}`, `{metadata: {name: t}, spec: {kind: manual, agent: a, maxParallel: 17, promptTemplate: p}}`, "spec.maxParallel"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, minPassRate: 100%, questions: [{name: q, type: boolean, question: Q, expect: true}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, minPassRate: 101%, questions: [{name: q, type: boolean, question: Q, expect: true}]}}`, "between 0% and 100%"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: true, threshold: {pass: 0.9, fail: 0.1}}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: true, threshold: {pass: 0.5, fail: 0.5}}]}}`, "threshold fail must be below pass"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: false}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: scale, question: Q, expect: true, accept: [a], levels: [{name: a, description: A}, {name: b, description: B}]}]}}`, "expect is required on boolean questions and allowed only there"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: choice, question: Q, options: [{name: a, description: A}], accept: [a]}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: true, options: [{name: a, description: A}]}]}}`, "options are required on choice questions"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: scale, question: Q, accept: [a], levels: [{name: a, description: A}, {name: b, description: B}]}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: choice, question: Q, accept: [a], levels: [{name: a, description: A}, {name: b, description: B}]}]}}`, "levels are required on scale questions"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: choice, question: Q, options: [{name: a, description: A}], accept: [a]}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: true, accept: [a]}]}}`, "accept is required on choice and scale questions"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: scale, question: Q, accept: [a], skipOn: [b], levels: [{name: a, description: A}, {name: b, description: B}]}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: boolean, question: Q, expect: true, skipOn: [a]}]}}`, "skipOn applies to choice and scale questions only"},
	{"Grader", `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: scale, question: Q, accept: [a], levels: [{name: a, description: A}, {name: b, description: B}]}]}}`, `{metadata: {name: g}, spec: {agent: a, description: d, model: {family: f, name: m1}, questions: [{name: q, type: scale, question: Q, accept: [a], levels: [{name: a, description: A}]}]}}`, "a scale has 2 to 10 levels"},
	{"SkillBundle", `{metadata: {name: b}, spec: {name: B, skills: [{marketplace: m, path: a}]}}`, `{metadata: {name: b}, spec: {name: B, skills: [{marketplace: m, path: a}, {marketplace: m, path: a}]}}`, "listed twice"},
	{"PolicyRole", `{metadata: {name: r}, spec: {scopes: ["a:b"], budget: {limitUSD: 1}}}`, `{metadata: {name: r}, spec: {scopes: ["a:b"], budget: {limitUSD: 0}}}`, "spec.budget.limitUSD"},
	{"TriggerSource", `{metadata: {name: s}, spec: {provider: generic, signingSecretRef: {name: sec, key: k}}}`, `{metadata: {name: s}, spec: {provider: generic, signingSecretRef: {name: sec}}}`, "signingSecretRef.key"},
	{"TriggerSource", `{metadata: {name: s}, spec: {provider: alert, config: {verification: {method: google_id_token}}}}`, `{metadata: {name: s}, spec: {provider: alert, config: {verification: {method: google_id_token}}, signingSecretRef: {name: sec, key: k}}}`, "must not be set with google_id_token"},
	{"TriggerSource", `{metadata: {name: s}, spec: {provider: generic, config: {verification: {method: google_id_token}}}}`, `{metadata: {name: s}, spec: {provider: generic, config: {verification: {method: bearer}}}}`, "spec.signingSecretRef"},
	{"Connection", `{metadata: {name: c}, spec: {adapter: apikey, baseHost: api.example.test, secretRef: s}}`, `{metadata: {name: c}, spec: {adapter: apikey, baseHost: "10.0.0.1:6443", secretRef: s}}`, "not a bare IP address"},
	{"Connection", `{metadata: {name: c}, spec: {adapter: apikey, baseHost: api.example.test, secretRef: s}}`, `{metadata: {name: c}, spec: {adapter: apikey, secretRef: s}}`, "require a non-empty baseHost"},
	{"OAuthClient", `{metadata: {name: o}, spec: {clientId: c, redirectUris: ["https://a.test/cb"]}}`, `{metadata: {name: o}, spec: {clientId: c, redirectUris: []}}`, "at least one redirect URI"},
	{"InferenceProvider", `{metadata: {name: p}, spec: {type: azure, azure: {endpoint: "https://a.test", apiVersion: v, apiKeySecretRef: {name: sec, key: k}}}}`, `{metadata: {name: p}, spec: {type: azure}}`, "set the azure block if and only if type is azure"},
	{"InferenceProvider", `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test/v1", apis: [messages]}}}`, `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [messages]}}}`, "baseURL ending in /v1"},
	{"InferenceProvider", `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [systemone], decisionModels: [m]}}}`, `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [chatCompletions], decisionModels: [m]}}}`, "needs systemone in apis"},
	{"InferenceProvider", `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [chatCompletions], headers: [{name: X-Org, value: o}]}}}`, `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [chatCompletions], headers: [{name: Authorization, value: o}]}}}`, "owns"},
	{"InferenceProvider", `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [chatCompletions], headers: [{name: X-Org, value: o}]}}}`, `{metadata: {name: p}, spec: {type: compatible, compatible: {baseURL: "https://a.test", apis: [chatCompletions], headers: [{name: X-Org}]}}}`, "set exactly one of value and valueFrom"},
	{"SandboxImage", `{metadata: {name: i}, spec: {image: "ghcr.io/a/b:1"}}`, `{metadata: {name: i}, spec: {}}`, "spec.image"},
	{"SkillMarketplace", `{metadata: {name: m}, spec: {origin: internal, github: {owner: o, repo: r, app: {appID: "1", installationID: 1, privateKeySecretRef: {name: sec, key: k}}}}}`, `{metadata: {name: m}, spec: {origin: private, github: {owner: o, repo: r, app: {appID: "1", installationID: 1, privateKeySecretRef: {name: sec, key: k}}}}}`, "spec.origin"},
	{"Integration", `{metadata: {name: i}, spec: {provider: github, github: {appId: "1", installationId: 1, owner: o, privateKeyRef: {name: sec, key: k}, webhookSecretRef: {name: sec, key: w}}}}`, `{metadata: {name: i}, spec: {provider: slack, github: {appId: "1", installationId: 1, owner: o, privateKeyRef: {name: sec, key: k}, webhookSecretRef: {name: sec, key: w}}}}`, "set spec.github for the github provider and for no other"},
	{"Integration", `{metadata: {name: i}, spec: {provider: github, github: {appId: "1", installationId: 1, owner: o, privateKeyRef: {name: sec, key: k}, webhookSecretRef: {name: sec, key: w}}, tools: {auth: {headers: [{name: x, secretRef: {name: sec, key: k}}]}}}}`, `{metadata: {name: i}, spec: {provider: github, github: {appId: "1", installationId: 1, owner: o, privateKeyRef: {name: sec, key: k}, webhookSecretRef: {name: sec, key: w}}, tools: {auth: {connection: c}}}}`, "takes headers and no connection"},
	{"KeelgateTenant", `{metadata: {name: beta}, spec: {displayName: B, oidc: {issuerURL: "https://i.test", clientID: c}, apiAuthoring: Disabled}}`, `{metadata: {name: beta}, spec: {displayName: B, oidc: {issuerURL: "https://i.test", clientID: c}, apiAuthoring: Maybe}}`, "spec.apiAuthoring"},
	{"KeelgateTenant", `{metadata: {name: beta}, spec: {displayName: B, oidc: {issuerURL: "https://i.test", clientID: c}, stageLabelPrefix: "stage:"}}`, `{metadata: {name: beta}, spec: {displayName: B, oidc: {issuerURL: "https://i.test", clientID: c}, stageLabelPrefix: " stage:"}}`, "spec.stageLabelPrefix"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, framework: codex, model: {family: f, name: m1, reasoningEffort: xhigh}}}`, `{metadata: {name: a}, spec: {displayName: A, framework: codex, model: {family: f, name: m1, reasoningEffort: minimal}}}`, "spec.model.reasoningEffort"},
	{"Agent", `{metadata: {name: a}, spec: {displayName: A, framework: codex, model: {family: f, name: m1, runChoice: fixed}}}`, `{metadata: {name: a}, spec: {displayName: A, framework: codex, model: {family: f, name: m1, runChoice: never}}}`, "spec.model.runChoice"},
	{"MCPServer", `{metadata: {name: m}, spec: {endpoint: "https://m.test"}}`, `{metadata: {name: m}, spec: {endpoint: "https://m.test", auth: {connection: c, headers: [{name: x, secretRef: {name: sec, key: k}}]}}}`, "set headers or connection, not both"},
}

// body turns the flow-style object into block-style top-level keys.
func body(s string) string {
	// {metadata: {...}, spec: {...}} -> two top-level keys, split at ", spec:".
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	meta, spec, _ := strings.Cut(s, ", spec: ")
	return meta + "\nspec: " + spec
}

func load(kind, obj string) error {
	d := "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: " + kind + "\n" + body(obj) + "\n"
	_, err := manifest.LoadBytes("rule.yaml", []byte(tenantDoc+"---\n"+d))
	return err
}

func TestEveryRule(t *testing.T) {
	for _, r := range rules {
		t.Run(r.kind+"/"+r.message, func(t *testing.T) {
			if err := load(r.kind, r.accept); err != nil {
				t.Errorf("a document that satisfies the rule is refused: %v", err)
			}
			err := load(r.kind, r.reject)
			if err == nil {
				t.Fatal("a document that breaks the rule is accepted")
			}
			if !strings.Contains(err.Error(), r.message) {
				t.Errorf("error = %q, want it to contain %q", err, r.message)
			}
		})
	}
}

func TestTenantAdmins(t *testing.T) {
	list := func(n int) string {
		var names []string
		for i := range n {
			names = append(names, fmt.Sprintf("n%d", i))
		}
		return "[" + strings.Join(names, ", ") + "]"
	}
	tests := []struct {
		name    string
		admins  string
		message string
	}{
		{"all three lists", `{groups: [leads], emails: [ana@example.test], subjects: [00u1]}`, ""},
		{"at both limits", "{groups: " + list(50) + ", subjects: [" + strings.Repeat("a", 255) + "]}", ""},
		{"empty entry", `{groups: [""]}`, "spec.admins.groups[0]: must not be empty"},
		{"spaces only", `{subjects: ["  "]}`, "spec.admins.subjects[0]: must not start or end with a space"},
		{"comma", `{groups: [leads, "a,platform-admin"]}`, "spec.admins.groups[1]: must not contain a comma"},
		{"comma in an email", `{emails: ["a@b.test,c@d.test"]}`, "spec.admins.emails[0]: must not contain a comma"},
		{"long entry", "{emails: [" + strings.Repeat("a", 256) + "]}", "spec.admins.emails[0]: must be at most 255 characters"},
		{"long list", "{subjects: " + list(51) + "}", "spec.admins.subjects: must have at most 50 entries"},
		{"listed twice", `{groups: [leads, leads]}`, "spec.admins.groups[1]: is listed twice"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: KeelgateTenant\nmetadata: {name: beta}\n" +
				"spec: {displayName: B, oidc: {issuerURL: \"https://i.test\", clientID: c}, admins: " + tc.admins + "}\n"
			_, err := manifest.LoadBytes("rule.yaml", []byte(doc))
			switch {
			case tc.message == "" && err != nil:
				t.Errorf("refused: %v", err)
			case tc.message != "" && (err == nil || !strings.Contains(err.Error(), tc.message)):
				t.Errorf("error = %v, want it to contain %q", err, tc.message)
			}
		})
	}
}

// TestFrameworkEnumMatchesHarnessList fails when a harness of the shared list
// is refused as an Agent framework, or one outside it is accepted.
func TestFrameworkEnumMatchesHarnessList(t *testing.T) {
	agent := func(framework string) error {
		return load("Agent", `{metadata: {name: a}, spec: {displayName: A, framework: `+framework+`, model: {family: f, name: m1}}}`)
	}
	for _, id := range harnesses.IDs() {
		if err := agent(id); err != nil {
			t.Errorf("framework %q: %v", id, err)
		}
	}
	if err := agent("not-a-harness"); err == nil {
		t.Error("an unknown framework is accepted")
	}
}

func TestDefaultsAreNotOverwritten(t *testing.T) {
	set, err := manifest.LoadBytes("d.yaml", []byte(tenantDoc+`---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: VirtualModel
metadata: {name: m}
spec: {family: f, name: m1, displayName: M, enabled: false, strategy: lowest_cost}
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := set.OfKind("VirtualModel")[0].Spec
	if spec["enabled"] != false || spec["strategy"] != "lowest_cost" {
		t.Errorf("spec = %v: values set in the file must win over the defaults", spec)
	}
}
