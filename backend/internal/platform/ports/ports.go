// Package ports holds well-known service port numbers that must agree across
// more than one binary, so a single value cannot drift between consumers — for
// example the sandbox's HTTPS_PROXY URL (internal/agents) and the proxy listener
// that serves it (internal/egressgw).
package ports

// EgressGatewayCONNECT is the egress gateway's HTTP CONNECT port. It must match
// the listener in deploy/compose/compose.yaml.
const EgressGatewayCONNECT = 8085

// SandboxExecGRPC is the sandbox-exec gRPC port. keelgate-agents renders it onto
// the sandbox container and the proxy's allow rule admits it. A constant
// rather than configuration, because a container and a rule disagreeing on it makes
// the sandbox unreachable with nothing to show for it.
const SandboxExecGRPC = 50051
