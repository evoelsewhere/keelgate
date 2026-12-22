package agents

import (
	"fmt"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/kubeconfig"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/mount"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
)

// sandboxEnv builds the environment of the sandbox-exec container.
//
// SANDBOX_EXEC_PORT is consumed by sandbox-exec itself.
//
// The sandbox sits on the tenant's internal network, which has no route out, and reaches an external host only through
// the enforcement proxy, which authorizes the call, mints the credential and forwards it
// (docs/adr/2026-12-15-docker-runtime.md, Decision 2). HTTPS_PROXY names the proxy. A tool that ignores it finds no
// route, so the variable is a convenience and the network is the boundary.
//
// SSL_CERT_FILE and its siblings point common runtimes at the per-tenant CA root mounted at mount.TenantCADir. The
// proxy presents a leaf for whatever upstream the tool dialed, signed by this CA. Without the hint every TLS handshake
// would fail because the leaves chain to a CA that is not in the system trust store.
func sandboxEnv(cfg RuntimeConfig, spec SandboxSpec, workspaceDir, execToken string) []string {
	env := []string{
		fmt.Sprintf("SANDBOX_EXEC_PORT=%d", cfg.SandboxGRPCPort),
		// This run's exec token. The agent can read it, which grants nothing it does not already have; it cannot read
		// another run's.
		sandboxExecTokenEnv + "=" + execToken,
		// WORKSPACE is this run's workspace. sandbox-exec derives the run's local dir from it for HOME and the caches.
		"WORKSPACE=" + workspaceDir,
	}
	// Git identity for commits the agent makes in the sandbox. Setting both GIT_AUTHOR_* and GIT_COMMITTER_* makes the
	// platform identity the author and committer; these override any repo or global git config the agent inherits.
	if cfg.GitAuthorName != "" && cfg.GitAuthorEmail != "" {
		env = append(env,
			"GIT_AUTHOR_NAME="+cfg.GitAuthorName, "GIT_AUTHOR_EMAIL="+cfg.GitAuthorEmail,
			"GIT_COMMITTER_NAME="+cfg.GitAuthorName, "GIT_COMMITTER_EMAIL="+cfg.GitAuthorEmail,
		)
	}
	if cfg.EgressProxyURL == "" {
		return env
	}
	ca := mount.TenantCADir + "/ca.crt"
	env = append(env,
		"HTTPS_PROXY="+cfg.EgressProxyURL, "https_proxy="+cfg.EgressProxyURL,
		// Different runtimes honor different variables; set the common ones so a tool finds the CA wherever it looks.
		//   SSL_CERT_FILE:       OpenSSL apps (and Go's crypto/tls)
		//   CURL_CA_BUNDLE:      the curl CLI
		//   NODE_EXTRA_CA_CERTS: Node.js
		//   REQUESTS_CA_BUNDLE:  Python requests
		//   GIT_SSL_CAINFO:      git over HTTPS
		//   PIP_CERT:            pip, which ships its own bundle
		// Tools that fall back to the OS bundle read the CA mounted over mount.OSTrustBundle.
		"SSL_CERT_FILE="+ca, "CURL_CA_BUNDLE="+ca, "NODE_EXTRA_CA_CERTS="+ca,
		"REQUESTS_CA_BUNDLE="+ca, "GIT_SSL_CAINFO="+ca, "PIP_CERT="+ca,
		// gh refuses to run without a token, yet the agent never holds a real one: the proxy injects a short-lived
		// credential on the wire. A non-empty, obviously-non-functional placeholder lets gh issue the request.
		"GH_TOKEN="+kubeconfig.PlaceholderToken,
	)
	// apikey connections with config.placeholderEnv: the tool needs a non-empty token variable to issue the request,
	// and the proxy injects the real one on the wire. A name already set above is not overridden.
	for _, name := range spec.PlaceholderEnvs {
		if !platformconns.ValidPlaceholderEnvName(name) {
			continue
		}
		if !slices.ContainsFunc(env, func(e string) bool { return len(e) > len(name) && e[:len(name)+1] == name+"=" }) {
			env = append(env, name+"="+kubeconfig.PlaceholderToken)
		}
	}
	// Kubernetes connections the agent is granted. sandbox-exec renders these to $HOME/.kube/config at startup, so the
	// agent runs `kubectl get pods` with no server URL, no kubeconfig and no token. Omitted entirely when the agent has
	// no Kubernetes connector.
	if encoded, err := kubeconfig.Encode(spec.KubeClusters); err == nil && encoded != "" {
		env = append(env, kubeconfig.ClustersEnvVar+"="+encoded)
	}
	return env
}
