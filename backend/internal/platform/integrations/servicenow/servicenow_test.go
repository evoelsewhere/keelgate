package servicenow

import (
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

const host = "example.service-now.com"

func spec() integrations.Spec {
	return integrations.Spec{
		DisplayName: host, PlatformMCP: "http://slack-mcp:8100/servicenow/mcp",
		ServiceNow: &integrations.ServiceNowSpec{
			Instance: host, ClientID: "client-1", ClientSecretRef: integrations.SecretKeyRef{Name: "servicenow", Key: "client-secret"},
		},
	}
}

func TestValidate(t *testing.T) {
	d := definition{}
	if err := d.Validate(spec()); err != nil {
		t.Fatalf("Validate = %v", err)
	}
	for name, mutate := range map[string]func(*integrations.Spec){
		"no block":               func(s *integrations.Spec) { s.ServiceNow = nil },
		"a scheme":               func(s *integrations.Spec) { s.ServiceNow.Instance = "https://" + host },
		"a single label":         func(s *integrations.Spec) { s.ServiceNow.Instance = "example" },
		"a name inside":          func(s *integrations.Spec) { s.ServiceNow.Instance = "identity.internal" },
		"an address":             func(s *integrations.Spec) { s.ServiceNow.Instance = "10.0.0.1" },
		"no client":              func(s *integrations.Spec) { s.ServiceNow.ClientID = "" },
		"a line break in the id": func(s *integrations.Spec) { s.ServiceNow.ClientID = "a\r\nX-Other: b" },
		"no secret":              func(s *integrations.Spec) { s.ServiceNow.ClientSecretRef.Key = "" },
		"account linking":        func(s *integrations.Spec) { s.AccountLinking = true },
		"an endpoint":            func(s *integrations.Spec) { s.Endpoints.API = "https://other.example.org" },
	} {
		s := spec()
		mutate(&s)
		if err := d.Validate(s); !errors.Is(err, integrations.ErrInvalid) {
			t.Errorf("%s: Validate = %v, want ErrInvalid", name, err)
		}
	}
}

func TestTools(t *testing.T) {
	d, ok := integrations.ByProvider(Provider)
	if !ok || d.Events != nil || d.Credentials != nil || d.Accounts != nil {
		t.Fatalf("definition = %+v, %t", d, ok)
	}
	s := spec()
	if got := d.Tools.DefaultEndpoint(s); got != s.PlatformMCP {
		t.Errorf("default endpoint = %q", got)
	}
	if cred := d.Tools.DefaultCredential(s); cred == nil || *cred != s.ServiceNow.ClientSecretRef {
		t.Errorf("credential = %+v", cred)
	}
	headers := d.Tools.StaticHeaders(s)
	if len(headers) != 2 || headers[0].Value != host || headers[1].Value != "client-1" {
		t.Errorf("headers = %+v", headers)
	}
	if d.Validator.Account(s) != host {
		t.Errorf("account = %q", d.Validator.Account(s))
	}
}
