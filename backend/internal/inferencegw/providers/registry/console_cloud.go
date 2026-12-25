package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/azure"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/bedrock"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/vertexai"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The connectors of the cloud providers made in the console. Each runs with
// the credential of its row and nothing of the server, and keeps the text of
// an upstream error out of the answers, the logs and the spans.

// errCredentialMissing is a row whose credential does not have the shape of
// its preset.
var errCredentialMissing = errors.New("the credential cannot be used")

// cloudNet is how the console's cloud connectors reach their provider.
// Bedrock and Vertex AI call fixed hosts of their vendor, over the default
// transport and so through the operator's proxy. Azure calls an address an
// admin entered, over the guarded transport.
type cloudNet struct {
	azure         http.RoundTripper
	checkRedirect func(*http.Request, []*http.Request) error
	// replaced stands in for the transport of every preset. Tests set it.
	replaced http.RoundTripper
}

func (n cloudNet) transport(preset string, secrets ...string) (http.RoundTripper, error) {
	inner := n.replaced
	switch {
	case inner != nil:
	case preset != inferencegw.PresetAzure:
		inner = http.DefaultTransport
	case n.azure != nil:
		inner = n.azure
	default:
		return nil, errors.New("providers made in the console are not configured")
	}
	return outcomeRecorder{compatible.ScrubbedCloud(inner, secrets...)}, nil
}

// newCloudConnector builds the connector of a cloud preset. It checks spec and
// the credential again, since a row can come from elsewhere, and it never
// builds one with an empty credential: the libraries would then use the
// identity of the server.
func newCloudConnector(preset string, spec ip.Spec, name inferencegw.ProviderName, credential string,
	net cloudNet, logger logging.Logger) (cloudConnector, error) {
	var none cloudConnector
	if err := checkCloudSpec(preset, spec); err != nil {
		return none, err
	}
	switch preset {
	case inferencegw.PresetBedrock:
		return newBedrock(spec.Bedrock, name, credential, net, logger)
	case inferencegw.PresetVertexAI:
		return newVertexAI(spec.VertexAI, name, credential, net, logger)
	}
	return newAzure(spec.Azure, name, credential, net, logger)
}

const roleNeedsAccessKey = "a Bedrock API key cannot assume a role; use an access key"

func newBedrock(b *ip.Bedrock, name inferencegw.ProviderName, credential string, net cloudNet, logger logging.Logger) (cloudConnector, error) {
	var none cloudConnector
	key, ok := parseAWSSecret(credential)
	if !ok {
		return none, errCredentialMissing
	}
	if key.APIKey != "" && b.AssumeRoleARN != "" {
		return none, invalid(roleNeedsAccessKey)
	}
	transport, err := net.transport(inferencegw.PresetBedrock, slices.DeleteFunc(
		[]string{key.AccessKeyID, key.SecretAccessKey, key.APIKey}, func(s string) bool { return s == "" })...)
	if err != nil {
		return none, err
	}
	conn, err := bedrock.New(&bedrock.Config{
		Region: b.Region, AssumeRoleARN: b.AssumeRoleARN, ExternalID: b.ExternalID,
		AccessKeyID: key.AccessKeyID, SecretAccessKey: key.SecretAccessKey, APIKey: key.APIKey,
		Transport: transport, CheckRedirect: net.checkRedirect,
	}, name, logger)
	if err != nil {
		return none, err
	}
	return cloudConnector{ProviderConnector: conn}, nil
}

func newVertexAI(v *ip.VertexAI, name inferencegw.ProviderName, credential string, net cloudNet, logger logging.Logger) (cloudConnector, error) {
	var none cloudConnector
	clean, key, err := cleanServiceAccount(credential)
	if err != nil {
		return none, errCredentialMissing
	}
	transport, err := net.transport(inferencegw.PresetVertexAI, key.PrivateKeyID, key.PrivateKey)
	if err != nil {
		return none, err
	}
	cfg := &vertexai.Config{
		ProjectID: v.ProjectID, Location: v.Location, AnthropicLocation: v.AnthropicLocation,
		CredentialsJSON: []byte(clean), Transport: transport, CheckRedirect: net.checkRedirect,
	}
	if cfg.AnthropicLocation == "" {
		cfg.AnthropicLocation = v.Location
	}
	conn, err := vertexai.New(cfg, name, logger)
	if err != nil {
		return none, err
	}
	return cloudConnector{ProviderConnector: conn, check: conn.CheckCredential}, nil
}

func newAzure(a *ip.Azure, name inferencegw.ProviderName, credential string, net cloudNet, logger logging.Logger) (cloudConnector, error) {
	var none cloudConnector
	if credential == "" {
		return none, errCredentialMissing
	}
	transport, err := net.transport(inferencegw.PresetAzure, credential)
	if err != nil {
		return none, err
	}
	cfg := &azure.Config{
		Endpoint: a.Endpoint, APIKey: credential, APIVersion: a.APIVersion, AnthropicEndpoint: a.AnthropicEndpoint,
		Transport: transport, CheckRedirect: net.checkRedirect,
	}
	if cfg.AnthropicEndpoint == "" {
		cfg.AnthropicEndpoint = a.Endpoint
	}
	conn, err := azure.New(cfg, name, logger)
	if err != nil {
		return none, err
	}
	return cloudConnector{ProviderConnector: conn, deployments: a.APIVersion == azure.VersionV1}, nil
}

// outcome is what the transport saw of the requests of one model list.
type outcome struct {
	mu       sync.Mutex
	answered bool
	// status is that of the first answer that was not a success.
	status  int
	address bool
}

type outcomeKey struct{}

// outcomeRecorder notes each answer on the outcome of the request's context.
type outcomeRecorder struct{ inner http.RoundTripper }

func (t outcomeRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	if o, ok := req.Context().Value(outcomeKey{}).(*outcome); ok {
		o.mu.Lock()
		defer o.mu.Unlock()
		switch {
		case err != nil:
			o.address = o.address || addressRefused(err)
		default:
			o.answered = true
			if o.status == 0 && resp.StatusCode >= http.StatusMultipleChoices {
				o.status = resp.StatusCode
			}
		}
	}
	return resp, err
}

func addressRefused(err error) bool {
	return errors.Is(err, integrations.ErrAddressRefused) || errors.Is(err, httpclient.ErrRedirectRefused)
}

// result is the test result of a model list that failed with err.
func (o *outcome) result(err error) inferencegw.ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	status := o.status
	switch {
	case o.address || addressRefused(err):
		return inferencegw.ProbeResult{Result: inferencegw.TestAddressRefused}
	case errors.Is(err, vertexai.ErrCredentialRefused) || errors.Is(err, bedrock.ErrRoleRefused) ||
		status == http.StatusUnauthorized || status == http.StatusForbidden:
		return inferencegw.ProbeResult{Result: inferencegw.TestKeyRefused}
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented:
		return inferencegw.ProbeResult{Result: inferencegw.TestNoModelList}
	case status != 0:
		return inferencegw.ProbeResult{Result: inferencegw.TestUnexpectedAnswer, StatusCode: &status}
	case o.answered:
		return inferencegw.ProbeResult{Result: inferencegw.TestUnexpectedAnswer}
	}
	return inferencegw.ProbeResult{Result: inferencegw.TestUnreachable}
}

// cloudConnector is a cloud connector of a console provider. Its model list
// fails with fixed texts only.
type cloudConnector struct {
	inferencegw.ProviderConnector
	// check asks for the access token, nil when there is none to ask for.
	check func() error
	// deployments is set when the provider lists what could be deployed and not
	// what is: only the models named for it can be called.
	deployments bool
}

// Describe is the entry of a model by its id alone.
func (c cloudConnector) Describe(id string) inferencegw.ProviderModel {
	return describe(c.ProviderConnector, id)
}

// list asks for the models and says what a test would answer.
func (c cloudConnector) list(ctx context.Context) ([]inferencegw.ProviderModel, inferencegw.ProbeResult) {
	seen := &outcome{}
	if c.check != nil {
		if err := c.check(); err != nil {
			return nil, seen.result(err)
		}
	}
	models, err := c.ProviderConnector.ListModels(context.WithValue(ctx, outcomeKey{}, seen))
	if err != nil {
		return nil, seen.result(err)
	}
	count := len(models)
	return models, inferencegw.ProbeResult{Result: inferencegw.TestOK, ModelCount: &count}
}

var errDiscoveryRefusedCredential = errors.New("the provider refused the credential")

// ListModels lists the models and replaces an error with fixed text.
func (c cloudConnector) ListModels(ctx context.Context) ([]inferencegw.ProviderModel, error) {
	models, result := c.list(ctx)
	switch result.Result {
	case inferencegw.TestOK:
		return models, nil
	case inferencegw.TestKeyRefused:
		return nil, errDiscoveryRefusedCredential
	case inferencegw.TestNoModelList:
		return nil, errDiscoveryNoList
	case inferencegw.TestAddressRefused:
		return nil, errDiscoveryAddress
	case inferencegw.TestUnexpectedAnswer:
		if result.StatusCode != nil {
			return nil, fmt.Errorf("%w: status %d", errDiscoveryAnswer, *result.StatusCode)
		}
		return nil, errDiscoveryAnswer
	}
	return nil, errDiscoveryUnreachable
}
