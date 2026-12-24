package keelgatemcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Some APIs return a whole list, which can be larger than one response may be. A cut text would hide the rest, so these
// tools search the list and return it in parts that are whole JSON.

// listArgs is the search and the place in a list the API returns whole.
type listArgs struct {
	Q      string `json:"q,omitempty" jsonschema:"keep only entries that contain this text, in any field and in any case"`
	Offset int    `json:"offset,omitempty" jsonschema:"the previous response's next_offset"`
}

// listResult is the result of a list that a tool searches and returns in parts.
func listResult(a listArgs, key string) func(json.RawMessage, error) (*sdk.CallToolResult, error) {
	return func(body json.RawMessage, err error) (*sdk.CallToolResult, error) {
		if err != nil {
			return jsonResult(nil, err)
		}
		return jsonResult(a.page(body, key))
	}
}

// pageRoom is what the fields around the list may take of a response.
const pageRoom = 1_000

// page returns the entries of the list under key that match, from the offset and as many as fit. The other fields of
// the object stay. total counts the matches, and next_offset is null on the last page. An entry too large for a
// response alone is cut to its short fields.
func (a listArgs) page(body json.RawMessage, key string) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	var entries []json.RawMessage
	if raw := object[key]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("decode %s: %w", key, err)
		}
	}
	if a.Q != "" {
		wanted, kept := strings.ToLower(a.Q), entries[:0]
		for _, e := range entries {
			if strings.Contains(strings.ToLower(string(e)), wanted) {
				kept = append(kept, e)
			}
		}
		entries = kept
	}

	size := pageRoom
	for name, raw := range object {
		if name != key {
			size += len(name) + len(raw)
		}
	}
	start := min(max(a.Offset, 0), len(entries))
	next := start
	part := []json.RawMessage{}
	for ; next < len(entries); next++ {
		var compact bytes.Buffer
		if err := json.Compact(&compact, entries[next]); err != nil {
			return nil, fmt.Errorf("compact %s: %w", key, err)
		}
		entry := json.RawMessage(compact.Bytes())
		if size+len(entry)+1 > maxResponseBytes {
			if len(part) > 0 {
				break
			}
			entry = shortFields(entry)
		}
		size += len(entry) + 1
		part = append(part, entry)
	}

	object[key], _ = json.Marshal(part)
	object["total"], _ = json.Marshal(len(entries))
	object["next_offset"] = json.RawMessage("null")
	if next < len(entries) {
		object["next_offset"], _ = json.Marshal(next)
	}
	out, err := json.Marshal(object)
	if err != nil {
		return nil, fmt.Errorf("encode response: %w", err)
	}
	return out, nil
}

// shortFields keeps the fields of an entry that take little room, and names the ones it leaves out.
func shortFields(entry json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(entry, &fields) != nil {
		return json.RawMessage(`null`)
	}
	left := []string{}
	for name, raw := range fields {
		if len(raw) > 500 {
			left = append(left, name)
			delete(fields, name)
		}
	}
	fields["left_out"], _ = json.Marshal(left)
	out, err := json.Marshal(fields)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return out
}
