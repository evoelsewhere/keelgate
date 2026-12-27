package keelgatemcp

import (
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerTools wires every domain's tools onto the server. Each domain lives in
// its own tools_<domain>.go file and registers its tools here.
func registerTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client, product string) {
	registerAgentTools(srv, b, jc, product)
	registerEnvironmentTools(srv, b, jc, product)
	registerRepositoryImportTools(srv, b, jc)
	registerFactoryTools(srv, b, jc)
	registerSandboxCatalogTools(srv, b, jc)
	registerCatalogTools(srv, b, jc)
	registerCatalogSourceTools(srv, b, jc)
	registerRunTools(srv, b, jc)
	registerGraderTools(srv, b, jc)
	registerAgentVersionTools(srv, b, jc)
	registerMemoryTools(srv, b, jc)
	registerEvalTools(srv, b, jc)
	registerModelTools(srv, b, jc, product)
	registerPolicyTools(srv, b, jc)
	registerBudgetTools(srv, b, jc)
	registerPATTools(srv, b, jc)
	registerIdentityTools(srv, b, jc)
	registerTriggerTools(srv, b, jc, product)
	registerEventTools(srv, b, jc)
	registerIntegrationTools(srv, b, jc)
	registerConnectTools(srv, b, jc)
	registerAnalyticsTools(srv, b, jc)
	registerPlatformTools(srv, b, jc)
}
