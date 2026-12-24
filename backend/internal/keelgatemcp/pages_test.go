package keelgatemcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type scopePage struct {
	Entries []struct {
		Scope   string   `json:"scope"`
		LeftOut []string `json:"left_out"`
	} `json:"entries"`
	Tenant     string `json:"tenant"`
	Total      int    `json:"total"`
	NextOffset *int   `json:"next_offset"`
}

// A list larger than a response comes in parts that are whole JSON and together hold every entry once.
func TestLongListsComeInParts(t *testing.T) {
	entries := make([]map[string]any, 400)
	for i := range entries {
		entries[i] = map[string]any{"scope": fmt.Sprintf("agents:%d:read", i), "description": strings.Repeat("d", 200)}
	}
	entries[7]["long"] = strings.Repeat("x", maxResponseBytes)
	body, err := json.Marshal(map[string]any{"entries": entries, "tenant": "acme"})
	if err != nil {
		t.Fatal(err)
	}
	_, call := answeringTools(t, string(body))

	seen, parts, offset := map[string]bool{}, 0, 0
	for {
		text := call("policy.scopes", map[string]any{"offset": offset})
		if len(text) > maxResponseBytes {
			t.Fatalf("a part of %d bytes is over the cap", len(text))
		}
		var got scopePage
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("part %d is not JSON: %v", parts, err)
		}
		if got.Total != 400 || got.Tenant != "acme" || len(got.Entries) == 0 {
			t.Fatalf("part %d: total %d, tenant %q, %d entries", parts, got.Total, got.Tenant, len(got.Entries))
		}
		for _, e := range got.Entries {
			if seen[e.Scope] {
				t.Errorf("%s came twice", e.Scope)
			}
			seen[e.Scope] = true
			if want := e.Scope == "agents:7:read"; want != (len(e.LeftOut) == 1) {
				t.Errorf("%s left out %v", e.Scope, e.LeftOut)
			}
		}
		parts++
		if got.NextOffset == nil {
			break
		}
		offset = *got.NextOffset
	}
	if len(seen) != 400 || parts < 4 {
		t.Errorf("%d entries in %d parts, want 400 in several", len(seen), parts)
	}

	var one scopePage
	if err := json.Unmarshal([]byte(call("policy.scopes", map[string]any{"q": "AGENTS:399:"})), &one); err != nil {
		t.Fatal(err)
	}
	if one.Total != 1 || one.Entries[0].Scope != "agents:399:read" {
		t.Errorf("the search found %+v", one)
	}
	var none scopePage
	if err := json.Unmarshal([]byte(call("policy.scopes", map[string]any{"offset": 9000})), &none); err != nil {
		t.Fatal(err)
	}
	if len(none.Entries) != 0 || none.NextOffset != nil {
		t.Errorf("an offset past the end gave %+v", none)
	}
}
