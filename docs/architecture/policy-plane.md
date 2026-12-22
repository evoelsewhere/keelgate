# Policy plane

keelgate authorizes every action against policy before it runs. policy-service compiles the policy into OPA bundles, and the enforcement points evaluate them locally.

![Policy plane](../diagrams/policy-plane.svg)

## Authoring and compilation

policy-service owns policy authoring and compilation. It stores grants, roles, scope vocabulary and route registrations in Postgres, and services renew their route registrations every 30 seconds. It compiles these into per-tenant OPA bundles and one gateway bundle. The gateway bundle holds every tenant's grants, so only a SYSTEM component may download it. Every policy-service replica rebuilds all bundles from Postgres every 5 seconds and after each write it takes.

A grant attaches scopes to a principal, a role maps an OIDC role to scopes, and a route declares the scope it requires. Scopes take the form `resource:path:action`. keelgate-agents provisions an agent's grants when its agent type is created.

## Distribution

Enforcement points pull bundles from policy-service on a poll, each presenting its platform token: a SYSTEM component may read any tenant's bundle, and an agent or service principal only its own. The one tokenless reader is the policy service's own evaluator, over loopback. Services poll every 30 seconds, and the enforcement proxy polls each loaded tenant every 30 to 60 seconds. Nothing is pushed. Replicas attempt a rebuild every 5 seconds. A poll can reload an older bundle from a lagging replica until it rebuilds successfully.

## Enforcement

Every enforcement point evaluates the same compiled bundles, default-deny and fail-closed:

- the enforcement proxy, which evaluates the tenant's bundle in-process for every request an agent or sandbox container makes: platform calls, MCP and route checks, and the egress posture of a CONNECT. It holds a compiled bundle for each tenant that has an attributed instance and denies a tenant with none.
- in-process middleware in control-plane services, which checks each request against the per-tenant bundle at runtime. It covers requests from the ingress, which does not evaluate policy itself.

## ADRs

[policy-gateway-and-authorisation-model](../adr/2026-04-14-policy-gateway-and-authorisation-model.md), [dynamic-route-scope-registration](../adr/2026-04-14-dynamic-route-scope-registration.md), [universal-gateway-policy-enforcement](../adr/2026-03-05-universal-gateway-policy-enforcement.md), [platform-scope-enforcement-middleware](../adr/2026-06-04-platform-scope-enforcement-middleware.md), [policy-service-replicas-shared-bundle-state](../adr/2026-12-09-policy-service-replicas-shared-bundle-state.md), [merge-policy-gateway-into-policy-service](../adr/2026-12-09-merge-policy-gateway-into-policy-service.md), [docker-runtime](../adr/2026-12-15-docker-runtime.md).

## See also

- [Policy](policy.md) for the authorization sequence.
