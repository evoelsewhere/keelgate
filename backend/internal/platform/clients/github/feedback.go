package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// CommitStatus is a commit status. GitHub keeps the latest status per Context.
type CommitStatus struct {
	State       string `json:"state"`
	TargetURL   string `json:"target_url,omitempty"`
	Description string `json:"description"`
	Context     string `json:"context"`
}

// CreateCommitStatus sets a status on the commit sha.
func (c *Client) CreateCommitStatus(ctx context.Context, token, owner, repo, sha string, status CommitStatus) error {
	return c.send(ctx, token, http.MethodPost, "/repos/{owner}/{repo}/statuses/{sha}", []string{owner, repo, sha}, nil, status, nil)
}

// The items a reaction can be on, as the path under a repository.
const (
	ReactionOnIssue         = "/issues/{id}/reactions"
	ReactionOnIssueComment  = "/issues/comments/{id}/reactions"
	ReactionOnReviewComment = "/pulls/comments/{id}/reactions"
)

// Reaction is a reaction on an item and the account that added it.
type Reaction struct {
	ID      int64  `json:"id"`
	Content string `json:"content"`
	User    struct {
		ID int64 `json:"id"`
	} `json:"user"`
}

// CreateReaction adds content to the item at on (a ReactionOn path) and returns
// the reaction, the existing one when the App already reacted with content.
func (c *Client) CreateReaction(ctx context.Context, token, owner, repo, on, id, content string) (Reaction, error) {
	var out Reaction
	err := c.send(ctx, token, http.MethodPost, "/repos/{owner}/{repo}"+on, []string{owner, repo, id}, nil,
		map[string]string{"content": content}, &out)
	return out, err
}

// ListReactions returns up to 100 reactions on the item at on.
func (c *Client) ListReactions(ctx context.Context, token, owner, repo, on, id string) ([]Reaction, error) {
	var out []Reaction
	err := c.send(ctx, token, http.MethodGet, "/repos/{owner}/{repo}"+on, []string{owner, repo, id}, url.Values{"per_page": {"100"}}, nil, &out)
	return out, err
}

// DeleteReaction removes the reaction with reactionID from the item at on.
func (c *Client) DeleteReaction(ctx context.Context, token, owner, repo, on, id, reactionID string) error {
	return c.send(ctx, token, http.MethodDelete, "/repos/{owner}/{repo}"+on+"/{reaction}",
		[]string{owner, repo, id, reactionID}, nil, nil, nil)
}

// maxErrorBody bounds what is read of an error, and maxReason what is shown of it.
const (
	maxErrorBody = 64 << 10
	maxReason    = 300
)

// reasonOf is what GitHub's error body says to people, "" for a body of another shape.
func reasonOf(body []byte) string {
	var said struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(body, &said) != nil {
		return ""
	}
	parts := []string{said.Message}
	for _, raw := range said.Errors {
		var one struct{ Message, Field, Code string }
		var text string
		if json.Unmarshal(raw, &text) != nil && json.Unmarshal(raw, &one) == nil {
			text = cmp.Or(one.Message, strings.TrimSpace(one.Field+" "+one.Code))
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	reason := []rune(strings.Join(strings.Fields(strings.Join(parts, ": ")), " "))
	return string(reason[:min(len(reason), maxReason)])
}

// send makes one call with body and decodes a 2xx answer into out when out
// is set. A failed status matches the statusError classes.
func (c *Client) send(ctx context.Context, token, method, path string, params []string, query url.Values, body, out any) error {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	header.Set("Accept", acceptHeader)
	req := httpclient.Request{Method: method, BaseURL: c.baseURL, Path: path, Params: params, Query: query, Header: header}
	if body != nil {
		payload, err := c.EncodeJSON(body)
		if err != nil {
			return fmt.Errorf("encode %s %s: %w", method, path, err)
		}
		header.Set("Content-Type", "application/json")
		req.Body = payload
	}

	_, span, resp, err := c.Do(ctx, req)
	defer span.End()
	if err != nil {
		return transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		again := *resp
		again.Body = io.NopCloser(bytes.NewReader(body))
		err := statusError(resp, c.HandleErrorResponse(span, &again, ErrUnexpectedStatus), http.StatusNotFound)
		return &StatusError{Code: resp.StatusCode, Message: reasonOf(body), Err: err}
	}
	if out == nil {
		return nil
	}
	return c.DecodeJSON(span, resp, out)
}
