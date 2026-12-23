package skills

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Use what a repository brings (docs/adr/2026-12-23-repository-content-in-a-run.md).

// repositoriesTimeout bounds the read of a run's repositories, which may wait for GitHub.
const repositoriesTimeout = 15 * time.Second

// RepositoryRef names a repository a run knows before it starts. Integration is
// the GitHub integration to read it with; without one only a public repository
// is read.
type RepositoryRef struct {
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
	Integration string `json:"integration,omitempty"`
}

// RepositoryClient asks skills-service for what repositories hold. It has a
// longer timeout than Client.
type RepositoryClient struct {
	*httpclient.Base
	baseURL string
	token   func(context.Context) (string, error)
}

// NewRepositoryClient calls baseURL with the platform token token returns.
func NewRepositoryClient(baseURL string, token func(context.Context) (string, error), logger logging.Logger) *RepositoryClient {
	return &RepositoryClient{Base: httpclient.New(tracerName, logger, repositoriesTimeout), baseURL: baseURL, token: token}
}

// RepositoryReader is the run repositories are read for. Only its agent, for
// this run, may fetch their files afterwards.
type RepositoryReader struct {
	TenantID string
	// Agent is the agent's principal ID.
	Agent string
	RunID string
}

// ResolveRepositories returns the plugins, with origin "repository", that the
// repositories hold for harness, and their skills.
func (c *RepositoryClient) ResolveRepositories(ctx context.Context, reader RepositoryReader, harness string, repositories []RepositoryRef) (RunSkills, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return RunSkills{}, fmt.Errorf("%w: %w", errToken, err)
	}
	body, err := c.EncodeJSON(map[string]any{"tenant_id": reader.TenantID, "agent": reader.Agent, "run_id": reader.RunID, "harness": harness, "repositories": repositories})
	if err != nil {
		return RunSkills{}, fmt.Errorf("encode run repositories request: %w", err)
	}
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/internal/v1/runs/repositories", Body: body,
		Header: http.Header{"Authorization": {"Bearer " + tok}, "Content-Type": {"application/json"}},
	})
	defer span.End()
	if err != nil {
		return RunSkills{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return RunSkills{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	var out RunSkills
	if err := c.DecodeJSON(span, resp, &out); err != nil {
		return RunSkills{}, err
	}
	return out, nil
}
