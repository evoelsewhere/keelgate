package apply

import (
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	ipv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
)

// providerSecret is one Secret key an InferenceProvider names.
type providerSecret struct{ name, key string }

// providerSecretRefs lists every Secret key the provider's spec names.
func providerSecretRefs(res *manifest.Resource) []providerSecret {
	p, ok := res.Typed.(*ipv1.InferenceProvider)
	if !ok {
		return nil
	}
	var out []providerSecret
	s := p.Spec
	if b := s.Bedrock; b != nil && b.Credentials != nil {
		n := b.Credentials.SecretRef.Name
		out = append(out, providerSecret{n, "accessKeyID"}, providerSecret{n, "secretAccessKey"}, providerSecret{n, "sessionToken"})
	}
	if v := s.VertexAI; v != nil && v.CredentialsSecretRef != nil {
		out = append(out, providerSecret{v.CredentialsSecretRef.Name, v.CredentialsSecretRef.Key})
	}
	if a := s.Azure; a != nil {
		out = append(out, providerSecret{a.APIKeySecretRef.Name, a.APIKeySecretRef.Key})
	}
	if c := s.Compatible; c != nil {
		if c.APIKeySecretRef != nil {
			out = append(out, providerSecret{c.APIKeySecretRef.Name, c.APIKeySecretRef.Key})
		}
		for _, h := range c.Headers {
			if h.ValueFrom != nil {
				out = append(out, providerSecret{h.ValueFrom.Name, h.ValueFrom.Key})
			}
		}
	}
	return out
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("apply: marshal: " + err.Error())
	}
	return b
}

