package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The answers name the software when the sandbox has some, and say nothing of it otherwise.
func TestAnswersNameTheSoftware(t *testing.T) {
	for name, tc := range map[string]struct {
		tool, answer, want string
	}{
		"provision": {
			"provision_sandbox", `{"endpoint":"e","software":"## PostgreSQL 18"}`,
			"Sandbox provisioned. Bash commands will now execute in the sandbox environment.\n\n## PostgreSQL 18\nRead this again in $WORKSPACE/.keelgate/software.md.",
		},
		"replace": {
			"replace_environment", `{"endpoint":"e","software":"## Java 21"}`,
			"Sandbox replaced. Bash commands now execute in the db environment.\n\n## Java 21\nRead this again in $WORKSPACE/.keelgate/software.md.",
		},
		"without software": {
			"provision_sandbox", `{"endpoint":"e"}`,
			"Sandbox provisioned. Bash commands will now execute in the sandbox environment.",
		},
		"the list": {
			"list_environments",
			`{"environments":[{"slug":"db","image":"base","size":{"cpu":"1","memory":"2Gi","disk":"5Gi"},"software":"PostgreSQL 18"},{"slug":"plain","image":"base","size":{"cpu":"1","memory":"2Gi","disk":"5Gi"}}]}`,
			"- db: Image base. 1 CPU, 2Gi memory, 5Gi local disk. Software: PostgreSQL 18.\n- plain: Image base. 1 CPU, 2Gi memory, 5Gi local disk.\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.answer))
			}))
			defer srv.Close()
			s := &mcpServer{sessionManagerURL: srv.URL, runID: "run-1", httpClient: srv.Client()}
			resp := s.handleToolsCall(jsonRPCRequest{ID: 1, Params: []byte(`{"name":"` + tc.tool + `","arguments":{"environment":"db"}}`)})
			result, _ := resp.Result.(map[string]any)
			content, _ := result["content"].([]map[string]any)
			if len(content) != 1 || strings.Compare(content[0]["text"].(string), tc.want) != 0 {
				t.Errorf("answer = %v, want %q", content, tc.want)
			}
		})
	}
}
