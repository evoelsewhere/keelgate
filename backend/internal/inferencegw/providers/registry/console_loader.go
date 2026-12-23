package registry

import (
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

func apiNames(apis []ip.API) []string {
	out := make([]string, len(apis))
	for i, a := range apis {
		out[i] = string(a)
	}
	return out
}

// buildConsole builds a provider made in the console: a compatible endpoint
// whose key is sealed in the row, reached only through the guarded transport.
// A disabled one is described and has no connector.
func (r *Registry) buildConsole(st *Stored) (inferencegw.ProviderConnector, inferencegw.ProviderInfo, error) {
	p := &st.Provider
	info := inferencegw.ProviderInfo{
		Name:                inferencegw.ProviderName(p.ProviderName()),
		Type:                string(p.Spec.Type),
		DisplayName:         p.Spec.DisplayName,
		Resource:            p.Name,
		Models:              p.Spec.Models,
		Source:              inferencegw.ProviderSourceAPI,
		Preset:              st.Preset,
		Enabled:             st.Enabled,
		CredentialMode:      inferencegw.CredentialModeNone,
		CredentialUpdatedAt: st.CredentialUpdatedAt,
		Version:             st.Generation,
	}
	if c := p.Spec.Compatible; c != nil {
		info.Location, info.APIs, info.DecisionModels = c.BaseURL, apiNames(c.APIs), c.DecisionModels
	}
	if st.SealedAPIKey != "" {
		info.CredentialMode = inferencegw.CredentialModeSecret
	}
	if !st.Enabled {
		return nil, info, nil
	}
	conn, err := r.connectConsole(st, info.Name)
	if err != nil {
		info.BuildError = err.Error()
		return nil, info, err
	}
	return withModelList(conn, p.Spec.Models), info, nil
}

func (r *Registry) connectConsole(st *Stored, name inferencegw.ProviderName) (inferencegw.ProviderConnector, error) {
	c := st.Provider.Spec.Compatible
	// Without the guard a console address would be called unchecked.
	if c == nil || r.box == nil || r.guard == nil {
		return nil, buildErr(reasonBuildFailed, "providers made in the console are not configured")
	}
	key, err := openKey(r.box, st)
	if err != nil {
		return nil, buildErr(reasonCredentialUnreadable, "%s", credentialUnreadable)
	}
	conn, err := compatible.New(compatible.Config{
		BaseURL: c.BaseURL, APIs: c.APIs, DecisionModels: c.DecisionModels, APIKey: key, MaxDecisionTimeout: r.maxDecisionTimeout,
		Transport: r.guard, CheckRedirect: r.checkRedirect, HideErrorBodies: true,
	}, name, r.logger)
	if err != nil {
		return nil, buildErr(reasonInvalidSpec, "%s", err.Error())
	}
	return consoleConnector{conn}, nil
}

// openKey returns the API key of a console row, "" when it has none.
func openKey(box *secretbox.Box, st *Stored) (string, error) {
	if st.SealedAPIKey == "" {
		return "", nil
	}
	key, err := box.Open(secretbox.ProviderAPIKeyPlace(st.Provider.Name), st.SealedAPIKey)
	if err != nil {
		return "", err
	}
	return string(key), nil
}
