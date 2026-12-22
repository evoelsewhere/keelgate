# Policy

keelgate checks every action against policy before it runs. `policy-service` compiles per-tenant OPA bundles from grants, roles, and a route-scope vocabulary. The enforcement proxy and the in-process middleware in each service both evaluate those bundles in-process.

```mermaid
sequenceDiagram
    autonumber
    participant C as client
    participant I as ingress
    participant SVC as service
    participant A as agent container
    participant P as enforcement proxy
    Note over P,SVC: bundles compiled and served by policy-service
    C->>I: request + Bearer token
    I->>SVC: routed by host and path
    SVC->>SVC: in-process scope check (per-tenant bundle)
    SVC->>SVC: handler runs, or 403 before any action
    A->>P: request, no credential
    P->>P: evaluate the tenant bundle (principal, route), fail-closed
    P->>SVC: forwarded request (allow only)
```

A denial returns before the handler executes. Nothing outside a principal's granted scope reaches the business logic.

For the components that author, compile, and distribute policy, see [Policy plane](policy-plane.md).

ADRs: [policy-gateway-and-authorisation-model](../adr/2026-04-14-policy-gateway-and-authorisation-model.md), [gateway-level-opa-enforcement-for-external-traffic](../adr/2026-04-27-gateway-level-opa-enforcement-for-external-traffic.md), [platform-scope-enforcement-middleware](../adr/2026-06-04-platform-scope-enforcement-middleware.md), [dynamic-route-scope-registration](../adr/2026-04-14-dynamic-route-scope-registration.md).
