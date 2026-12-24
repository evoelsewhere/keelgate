package vertexai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	anthropicopt "github.com/anthropics/anthropic-sdk-go/option"
	anthropicvertex "github.com/anthropics/anthropic-sdk-go/vertex"
	openai "github.com/openai/openai-go/v3"
	openaiopt "github.com/openai/openai-go/v3/option"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Config holds one Vertex AI project and location.
type Config struct {
	ProjectID string
	Location  string
	// AnthropicLocation overrides Location for Claude-on-Vertex requests.
	// Claude 4 models are only available in specific regions (e.g. us-east5)
	// while Gemini/Llama models remain in Location (e.g. us-central1).
	// When empty, Location is used for all models.
	AnthropicLocation string
	// CredentialsJSON is a service account key. When empty, Application
	// Default Credentials apply.
	CredentialsJSON []byte

	// Transport, when set, carries every request, the token requests included,
	// and the connector then uses only what Config holds: CredentialsJSON is
	// required, and no Application Default Credentials and no environment
	// default of an SDK apply. It is for a provider made in the console.
	Transport http.RoundTripper
	// CheckRedirect decides which redirects are followed.
	CheckRedirect func(*http.Request, []*http.Request) error
}

// The errors of a token request of a connector with a Transport. Google's own
// text is not kept: it can quote the key.
var (
	ErrKeyRequired       = errors.New("vertexai: a service account key is required")
	ErrCredentialRefused = errors.New("vertexai: Google refused the service account key")
	ErrTokenUnavailable  = errors.New("vertexai: no access token was received")
)

// tokenTimeout bounds one token request.
const tokenTimeout = 15 * time.Second

// fixedTokenErrors replaces the errors of a token source with fixed ones.
type fixedTokenErrors struct{ oauth2.TokenSource }

func (f fixedTokenErrors) Token() (*oauth2.Token, error) {
	token, err := f.TokenSource.Token()
	if err == nil {
		return token, nil
	}
	if refused, ok := errors.AsType[*oauth2.RetrieveError](err); ok && refused.Response != nil {
		switch refused.Response.StatusCode {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
			return nil, ErrCredentialRefused
		}
	}
	return nil, ErrTokenUnavailable
}

// Connector implements inferencegw.ProviderConnector for Google Cloud Vertex AI.
// It wraps the OpenAI-compatible Vertex AI endpoint (via openai-go) and
// the Anthropic Messages API on Vertex (via anthropic-sdk-go/vertex).
//
// Vertex AI topology note: Claude models are only available on the Anthropic
// Messages endpoint, not the OpenAI-compatible endpoint. ChatCompletion and
// ChatCompletionStream internally detect claude- model IDs and route them
// through the Anthropic client with full SDK-to-SDK conversion, preserving
// all tool_calls, structured outputs, and other fields.
type Connector struct {
	name            inferencegw.ProviderName
	openaiClient    *openai.Client
	anthropicClient *anthropic.Client
	// listHTTPClient is used exclusively by ListModels to query the Vertex AI
	// Model Garden v1beta1 API. It shares the same ADC token source as the
	// inference clients but uses a shorter timeout.
	listHTTPClient *http.Client
	cfg            *Config
	logger         logging.Logger
	tokens         oauth2.TokenSource
}

// CheckCredential asks for an access token. ListModels swallows the error of
// each publisher, so a test asks this first.
func (c *Connector) CheckCredential() error {
	_, err := c.tokens.Token()
	return err
}

// New constructs a Vertex AI Connector from a validated Config.
func New(cfg *Config, name inferencegw.ProviderName, logger logging.Logger) (*Connector, error) {
	ctx := context.Background()

	// A service account key when configured. Otherwise ADC: the metadata server
	// on a Google Cloud host, or
	// ~/.config/gcloud/application_default_credentials.json.
	isolated := cfg.Transport != nil
	if isolated {
		if len(cfg.CredentialsJSON) == 0 {
			return nil, ErrKeyRequired
		}
		client := httpclient.NewHTTPClient(tokenTimeout, cfg.Transport)
		client.CheckRedirect = cfg.CheckRedirect
		ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	}
	creds, err := googleCredentials(ctx, cfg.CredentialsJSON)
	if err != nil {
		return nil, err
	}
	if isolated {
		creds.TokenSource = fixedTokenErrors{creds.TokenSource}
	}
	tokenSource := creds.TokenSource
	// authorized adds the token and the tracing to the transport.
	authorized := func() http.RoundTripper {
		return &oauth2.Transport{
			Source: tokenSource,
			Base:   httpclient.NewTracingTransport("github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/vertexai", "", cfg.Transport),
		}
	}
	streaming := func() *http.Client {
		client := httpclient.NewStreamingHTTPClient(authorized())
		client.CheckRedirect = cfg.CheckRedirect
		return client
	}

	// OpenAI-compatible endpoint for Gemini and Llama models on Vertex AI.
	openaiEndpoint := fmt.Sprintf(
		"https://%s/v1/projects/%s/locations/%s/endpoints/openapi/",
		apiHost(cfg.Location), cfg.ProjectID, cfg.Location,
	)
	// No client-level timeout — context deadline governs streaming lifetime.
	// http.Client.Timeout covers the full body read; for SSE streams that
	// means the generation is killed after 30 s regardless of progress.
	// The oauth2.Transport wraps the tracing transport and injects
	// "Authorization: Bearer <google-access-token>" on every request,
	// overriding whatever the openai-go SDK would otherwise send.
	openaiClient := convert.OpenAIClient(isolated,
		openaiopt.WithBaseURL(openaiEndpoint),
		openaiopt.WithAPIKey("-"), // placeholder — oauth2.Transport overrides the header
		openaiopt.WithHTTPClient(streaming()),
	)

	// Anthropic client for Claude-on-Vertex.
	// WithGoogleAuth sets the Vertex AI base URL and model path — we keep it for that,
	// but we override the HTTP client so we can insert our tracing transport.
	// The oauth2.Transport injects "Authorization: Bearer <adc-token>" on every request
	// using the same tokenSource as the OpenAI client above, then the inner tracing
	// transport records the OTel client span with W3C traceparent.
	// AnthropicLocation may differ from Location — Claude 4 models are only available
	// in certain regions (e.g. us-east5) while Gemini/Llama stay in Location.
	anthropicClient := anthropic.NewClient(
		anthropicvertex.WithCredentials(context.Background(), cfg.AnthropicLocation, cfg.ProjectID, creds),
		anthropicopt.WithHTTPClient(streaming()),
	)

	// HTTP client for Model Garden listing — shares the same ADC token source
	// but uses a shorter timeout since list calls are expected to be fast.
	listHTTPClient := httpclient.NewHTTPClient(10*time.Second, authorized())
	listHTTPClient.CheckRedirect = cfg.CheckRedirect

	return &Connector{
		name:            name,
		openaiClient:    &openaiClient,
		anthropicClient: &anthropicClient,
		listHTTPClient:  listHTTPClient,
		cfg:             cfg,
		logger:          logger,
		tokens:          tokenSource,
	}, nil
}

func (c *Connector) Name() inferencegw.ProviderName {
	return c.name
}

// apiHost is the host of a location. The global and the multi-region locations
// have a host of their own, the ones the Anthropic SDK uses for Claude.
func apiHost(location string) string {
	switch location {
	case "global":
		return "aiplatform.googleapis.com"
	case "us", "eu":
		return "aiplatform." + location + ".rep.googleapis.com"
	}
	return location + "-aiplatform.googleapis.com"
}

// isClaudeModel reports whether the model ID refers to a Claude model.
// Claude models on Vertex AI use the Anthropic Messages endpoint exclusively —
// they are not available on the OpenAI-compatible endpoint.
func isClaudeModel(modelID string) bool {
	return strings.HasPrefix(modelID, "claude-")
}

const cloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"

// googleCredentials parses a service account key, or finds Application
// Default Credentials when none is given.
func googleCredentials(ctx context.Context, keyJSON []byte) (*google.Credentials, error) {
	if len(keyJSON) > 0 {
		creds, err := google.CredentialsFromJSONWithType(ctx, keyJSON, google.ServiceAccount, cloudPlatformScope)
		if err != nil {
			return nil, fmt.Errorf("vertexai: parse service account key: %w", err)
		}
		return creds, nil
	}
	creds, err := google.FindDefaultCredentials(ctx, cloudPlatformScope)
	if err != nil {
		return nil, fmt.Errorf("vertexai: find default credentials: %w", err)
	}
	return creds, nil
}
