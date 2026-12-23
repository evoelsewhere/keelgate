// Package execauth carries the per-run secret a caller presents to a sandbox
// container's exec server. Every container on the tenant network can reach the
// exec port, which leaves this token as the only thing distinguishing one run's sandbox from its
// siblings (docs/adr/2026-09-18-sandbox-exec-trust-boundary.md).
//
// Four binaries agree on the key and env var here: keelgate-agents sets the token
// on the container, sandbox-exec reads it back, session-manager and keelgate-shell
// present it.
package execauth

import (
	"context"

	"google.golang.org/grpc/metadata"
)

const (
	// TokenEnv is where the sandbox container carries its own token.
	TokenEnv = "SANDBOX_EXEC_TOKEN"
	// MetadataKey is where a caller presents it. gRPC lowercases metadata keys,
	// so this is already in its wire form.
	MetadataKey = "keelgate-sandbox-exec-token"
	// platformKey marks a command of the platform, whose output no agent reads.
	platformKey = "keelgate-sandbox-platform-command"
)

// AsPlatform returns ctx for a command of the platform's own, such as a setup
// script or a probe. The exec server then keeps what it tells an agent once,
// the skills of a checkout, for the agent's first command.
func AsPlatform(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, platformKey, "1")
}

// ByPlatform reports whether an incoming call is marked by AsPlatform.
func ByPlatform(ctx context.Context) bool {
	md, _ := metadata.FromIncomingContext(ctx)
	return len(md.Get(platformKey)) > 0
}

// WithToken returns ctx carrying the token as outgoing gRPC metadata.
func WithToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, MetadataKey, token)
}

// TokenFrom returns the token presented on an incoming call. False when the
// metadata is absent, or carries anything but exactly one value: a list must not
// match on one of its members.
func TokenFrom(ctx context.Context) (string, bool) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", false
	}
	values := md.Get(MetadataKey)
	if len(values) != 1 {
		return "", false
	}
	return values[0], true
}
