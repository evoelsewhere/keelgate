package sessionmanager

import (
	"context"
	"net/http"
	"net/url"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// SendOption adds to what SendMessage delivers.
type SendOption func(payload map[string]any)

// WithTagged delivers block, what the platform wrote about the things the message tags, after the message.
func WithTagged(block string) SendOption {
	return func(payload map[string]any) {
		if block != "" {
			payload["tagged"] = block
		}
	}
}

// Files is the files of a run's workspace that a search found, by path inside the workspace.
type Files struct {
	Files []string `json:"files"`
	// Truncated reports that the search stopped at its limit of entries or of time.
	Truncated bool `json:"truncated,omitempty"`
}

// SearchFiles lists the files of the run's workspace whose path holds query.
// Returns ErrSessionNotFound if no session exists for the run.
func (c *Client) SearchFiles(ctx context.Context, target Target, runID, query string) (Files, error) {
	return c.files(ctx, target, runID, url.Values{"q": {query}})
}

// HasFile reports whether path is a file of the run's workspace that a search would list.
func (c *Client) HasFile(ctx context.Context, target Target, runID, path string) (bool, error) {
	found, err := c.files(ctx, target, runID, url.Values{"path": {path}})
	return len(found.Files) > 0, err
}

func (c *Client) files(ctx context.Context, target Target, runID string, query url.Values) (Files, error) {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return Files{}, err
	}
	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodGet, BaseURL: target.URL, Path: "/session/{runID}/files", Params: []string{runID}, Query: query, Header: header,
	})
	defer span.End()
	if err != nil {
		return Files{}, err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
		var out Files
		if err := c.DecodeJSON(span, resp, &out); err != nil {
			return Files{}, err
		}
		return out, nil
	case http.StatusNotFound:
		return Files{}, c.HandleErrorResponse(span, resp, ErrSessionNotFound)
	default:
		return Files{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
