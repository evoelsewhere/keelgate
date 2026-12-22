package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// The errors of a console provider's discovery are these fixed texts: an
// endpoint an admin entered chooses its error bodies, and they can echo the
// key. The status, the logs and the spans carry nothing else.
var (
	errDiscoveryRefusedKey  = errors.New("the provider refused the API key")
	errDiscoveryNoList      = errors.New("the endpoint has no model list; enter the model ids")
	errDiscoveryAddress     = errors.New("the address is not allowed")
	errDiscoveryUnreachable = errors.New("the provider did not list its models")
	errDiscoveryAnswer      = errors.New("the provider answered the model list with an error")
)

// consoleConnector is a compatible connector of a console provider.
type consoleConnector struct{ *compatible.Connector }

// ListModels lists the endpoint's models and replaces an error with fixed text.
func (c consoleConnector) ListModels(ctx context.Context) ([]inferencegw.ProviderModel, error) {
	models, err := c.Connector.ListModels(ctx)
	if err != nil {
		err = discoveryError(err)
	}
	return models, err
}

func discoveryError(err error) error {
	var status int
	if apiErr, ok := errors.AsType[*openai.Error](err); ok {
		status = apiErr.StatusCode
	}
	if apiErr, ok := errors.AsType[*anthropic.Error](err); ok {
		status = apiErr.StatusCode
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errDiscoveryRefusedKey
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		return errDiscoveryNoList
	case status != 0:
		return fmt.Errorf("%w: status %d", errDiscoveryAnswer, status)
	case errors.Is(err, integrations.ErrAddressRefused) || errors.Is(err, httpclient.ErrRedirectRefused):
		return errDiscoveryAddress
	}
	return errDiscoveryUnreachable
}
