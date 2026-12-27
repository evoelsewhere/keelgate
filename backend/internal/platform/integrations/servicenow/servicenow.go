// Package servicenow is the ServiceNow integration: tools for the records of
// one instance, reached with an OAuth client that acts as one ServiceNow user.
// Its events come from a business rule and a source of their own, which the
// connection template for ServiceNow sets up.
package servicenow

import (
	"fmt"
	"regexp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// Provider is the value of Integration.spec.provider.
const Provider = "servicenow"

// The headers that tell keelgate's ServiceNow MCP server whose records a call is
// for. The client secret comes as the bearer.
const (
	InstanceHeader = "X-Servicenow-Instance"
	ClientIDHeader = "X-Servicenow-Client-Id"
)

const maxInstance = 253

var (
	instancePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	clientIDPattern = regexp.MustCompile(`^[\x21-\x7e]{1,256}$`)
)

func init() {
	d := definition{}
	integrations.Register(integrations.Definition{Provider: Provider, Validator: d, Tools: d})
}

type definition struct{}

// ValidInstance reports whether instance is a host an integration can name.
func ValidInstance(instance string) bool {
	return len(instance) <= maxInstance && instancePattern.MatchString(instance) &&
		integrations.ValidateEndpoints(integrations.Endpoints{API: "https://" + instance}) == nil
}

// ValidClientID reports whether id has the form of a client id.
func ValidClientID(id string) bool { return clientIDPattern.MatchString(id) }

func (definition) Validate(spec integrations.Spec) error {
	s := spec.ServiceNow
	switch {
	case s == nil:
		return fmt.Errorf("%w: spec.servicenow is required", integrations.ErrInvalid)
	case !ValidInstance(s.Instance):
		return fmt.Errorf("%w: spec.servicenow.instance must be the instance's host, such as example.service-now.com", integrations.ErrInvalid)
	case !ValidClientID(s.ClientID):
		return fmt.Errorf("%w: spec.servicenow.clientId must be the id of the OAuth client", integrations.ErrInvalid)
	case s.ClientSecretRef.Name == "" || s.ClientSecretRef.Key == "":
		return fmt.Errorf("%w: spec.servicenow.clientSecretRef needs a name and a key", integrations.ErrInvalid)
	case spec.AccountLinking:
		return fmt.Errorf("%w: spec.accountLinking is not available for ServiceNow", integrations.ErrInvalid)
	case spec.Endpoints != integrations.Endpoints{}:
		return fmt.Errorf("%w: a ServiceNow integration takes no spec.endpoints", integrations.ErrInvalid)
	}
	return nil
}

// Account is the instance's host.
func (definition) Account(spec integrations.Spec) string {
	if spec.ServiceNow == nil {
		return ""
	}
	return spec.ServiceNow.Instance
}

// DefaultEndpoint is keelgate's own ServiceNow MCP server.
func (definition) DefaultEndpoint(spec integrations.Spec) string { return spec.PlatformMCP }

func (definition) MintsFromConnection() bool { return false }

// DefaultCredential is the client secret, sent to keelgate's MCP server on each call.
func (definition) DefaultCredential(spec integrations.Spec) *integrations.SecretKeyRef {
	if spec.ServiceNow == nil {
		return nil
	}
	return &spec.ServiceNow.ClientSecretRef
}

// StaticHeaders name the instance and the client.
func (definition) StaticHeaders(spec integrations.Spec) []integrations.Header {
	if spec.ServiceNow == nil {
		return nil
	}
	return []integrations.Header{
		{Name: InstanceHeader, Value: spec.ServiceNow.Instance},
		{Name: ClientIDHeader, Value: spec.ServiceNow.ClientID},
	}
}

// Server names the projected MCP server after the instance.
func (definition) Server(spec integrations.Spec) (string, string) {
	return "ServiceNow " + spec.DisplayName, "Incidents, changes, problems and requests on " + spec.DisplayName + "."
}
