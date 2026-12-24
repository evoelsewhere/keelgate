package keelgatemcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// forward registers a tool that sends one request and returns its answer.
func forward[In any](srv *sdk.Server, name, desc string, send func(context.Context, In) (json.RawMessage, error)) {
	addTool(srv, name, desc, func(ctx context.Context, a In) (*sdk.CallToolResult, error) {
		return jsonResult(send(ctx, a))
	})
}

// given refuses an empty value of an argument that is part of a path, which would name another route.
func given(args ...string) error {
	for i := 0; i+1 < len(args); i += 2 {
		if args[i+1] == "" {
			return fmt.Errorf("%s is required", args[i])
		}
	}
	return nil
}

// query is a query string that leaves out what is not set.
type query url.Values

func newQuery() query { return query{} }

func (q query) str(key, value string) query {
	if value != "" {
		q[key] = []string{value}
	}
	return q
}

func (q query) num(key string, value int) query {
	if value != 0 {
		q[key] = []string{strconv.Itoa(value)}
	}
	return q
}

func (q query) values() url.Values { return url.Values(q) }
