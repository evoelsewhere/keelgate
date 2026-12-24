package token

// Request headers the enforcement proxy sets when it calls the identity
// service about a runtime instance. They name the instance the proxy attributed a request to. The
// identity service honors them only on a request that carries a verified
// SYSTEM token of ComponentEgressGateway, and checks them against the
// registry before it acts on them.
const (
	HeaderInstanceID     = "X-Keelgate-Instance-Id"
	HeaderInstanceTenant = "X-Keelgate-Instance-Tenant"
	HeaderInstanceAddr   = "X-Keelgate-Instance-Addr"
)
