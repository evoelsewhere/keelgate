# Docker Runtime

**Status:** Accepted (Amended 2026-12-24)
**Date:** 2026-12-15
**Deciders:** evoelsewhere
**Technical Story:** [Docker Runtime PRD](../prd/docker-runtime.md). Supersedes [kubernetes-only-local-development](2026-07-10-kubernetes-only-local-development.md), [service-mesh-and-network-enforcement-infrastructure](2026-03-05-service-mesh-and-network-enforcement-infrastructure.md), [spiffe-spire-workload-attestation](2026-03-05-spiffe-spire-workload-attestation.md), [dynamic-spiffe-identity-grants-and-tenant-isolation](2026-03-17-dynamic-spiffe-identity-grants-and-tenant-isolation.md), [envoy-ext-proc-sidecar-token-injection](2026-03-21-envoy-ext-proc-sidecar-token-injection.md), [helm-chart-distribution-and-gitops-repository-structure](2026-03-31-helm-chart-distribution-and-gitops-repository-structure.md), [install-and-distribution-model](2026-09-04-install-and-distribution-model.md) and [sandbox-workspace-mount](2026-10-08-sandbox-workspace-mount.md).

---

## Context

keelgate runs on one runtime: Kubernetes, with Istio for the mesh and SPIRE for workload identity. The local environment is a k3d cluster that carries the production stack ([kubernetes-only-local-development](2026-07-10-kubernetes-only-local-development.md)). Three facts about that stack drive this decision.

1. **The weight sits around the agents, not in them.** Sixteen control-plane Deployments, two DaemonSets, `istiod`, SPIRE, an operator with sixteen CRDs and the telemetry stack all run before any agent does. Every agent runtime pod and every sandbox pod then carries three sidecars (`istio-proxy`, `identity-proxy`, `opa`), and each tenant keeps a pool of idle runtime pods.
2. **Kubernetes owns four jobs that a single host can do with less.** Scheduling pods onto nodes, sharing a workspace between nodes (the NFS `sandbox-mount`), issuing workload identity (SPIRE) and enforcing network policy (the mesh).
3. **The seams already exist.** `keelgate-agents` reaches the cluster through two narrow surfaces: the `K8sProvisioner` and the `scalerCluster` interface. The identity service reads a caller through the `PrincipalExtractor` interface. Declared resources reach their owning services through the `Applier` contract at `/internal/declared/{kind}`. The egress gateway already terminates CONNECT tunnels, verifies the platform JWT, brokers a credential and forwards.

### Problem Statement

keelgate cannot run without a cluster, and the cluster costs more than the agents it governs. A single machine, including a Windows laptop through WSL2, has no supported way to run the platform at a size that fits it.

### Goals

- Run the whole platform on one host, on Docker Engine, Docker Desktop or rootless Podman, with no Kubernetes, Istio or SPIRE component.
- Keep the three guarantees of the platform: every agent has its own identity, every action is checked against policy before it runs, agents never hold credentials.
- Reuse the existing code behind each seam instead of writing parallel code.
- Remove the Kubernetes code first and write the Docker runtime in its place, so the repository never carries two runtimes. No installation of keelgate exists, so nothing needs to stay compatible.

### Non-Goals

- Multi-host scheduling, high availability and cross-host sandboxes.
- Isolation between tenants equal to Kubernetes namespaces plus a mesh. The isolation model of one host is stated in Decision 2 and its limits in Consequences.
- Changes to the product API, the scope vocabulary, the policy model or the frontend.
- A single-binary control plane. The services stay separate binaries.

### The three questions

The decision touches all three.

- **Who is this agent?** Identity moves from a certificate authority to a registry that the platform already owns. `keelgate-agents` knows which run lives in which container, so it records that binding and the identity service exchanges it for the same platform token as today (Decision 3).
- **What can it access?** Policy still runs before the action. Enforcement moves from per-pod sidecars to one host proxy, and the agent network has no route that bypasses it (Decision 2).
- **How does it connect?** Credentials are still injected at egress and never reach the agent. The proxy performs the injection that `identity-proxy` and the egress gateway perform today (Decision 2).

---

## Decision Drivers

- **Footprint.** The idle cost of the platform must fit a laptop.
- **Guarantees first.** No simplification may weaken identity, policy or credential handling. A path that the agent can route around fails the decision.
- **Reuse.** The credential broker, the platform token, the declarative contract, the scheduler and the OPA bundle already work. The decision replaces how they are reached, not what they do.
- **Operational simplicity.** Install, upgrade and debug with one tool: Docker Compose.
- **A clean break.** No installation exists, so there is no data, no deployment and no user to keep working. The Kubernetes code goes first instead of living beside the new code.

---

## Considered Options

### Option 1: A Docker runtime behind a runtime interface, Kubernetes removed first

**Description:** Extract a `Runtime` interface from `K8sProvisioner` and `scalerCluster`. Implement it on the Docker Engine API, covering Docker Engine, Docker Desktop and rootless Podman. Replace the sidecars with one host proxy, the SPIRE identity with a registry of instance addresses, the CRDs with files, and Helm with Compose. Remove the Kubernetes code at the start.

**Pros:**
- Meets the footprint and install goals directly.
- Every replacement reuses an existing seam, so most tests carry over.
- No transition period: one runtime from the first commit of the new code.

**Cons:**
- Largest change set of the options.
- One host: no HA, no cross-host scale.
- Isolation between tenants is weaker than namespaces plus a mesh.

### Option 2: Keep Kubernetes, remove Istio and SPIRE

**Description:** Run k3s or k3d without the mesh. Use projected ServiceAccount tokens for identity and a forward proxy for egress.

**Pros:**
- Smaller change than Option 1 for identity and the mesh.
- Keeps the operator and the multi-node path.

**Cons:**
- The enforcement path (ext_proc, ext_authz, transparent egress) is redesigned anyway.
- The operator, sixteen CRDs, pod pools, PVCs and NFS stay, along with most of the install weight.
- Does not run without a cluster.

### Option 3: Docker runtime and Kubernetes as permanent peers

**Description:** Build the interface and the Docker driver, and keep both drivers indefinitely.

**Pros:**
- A production path with several nodes stays available.

**Cons:**
- Doubles the runtime surface: two identity schemes, two enforcement paths, two distribution formats.
- The interface stays shaped by the intersection of both runtimes, which blocks simplifications such as per-run volumes.

### Option 4: Host processes without a container engine

**Description:** Start session runners as processes confined by Landlock and namespaces.

**Pros:**
- Lightest possible footprint.

**Cons:**
- Gives up image-based sandbox environments.
- Network isolation for the proxy guarantee needs the same network namespaces that a container engine already provides.

---

## Decision

**Chosen Option:** Option 1, a Docker runtime behind a runtime interface, with Kubernetes removed entirely and first.

The decision is made of nine parts. Each one names the seam it uses.

| # | Decision | Seam it replaces or extends |
|---|----------|-----------------------------|
| 1 | A runtime interface with a Docker driver | `K8sProvisioner`, `scalerCluster` |
| 2 | One host proxy and an internal network per tenant | Istio, `istio-proxy`, `identity-proxy`, sidecar `opa` |
| 3 | Registry-backed instance identity | SPIRE, `XFCCPrincipalExtractor` |
| 4 | Declarative files applied by `keelgate apply` | The operator and its `Applier` calls |
| 5 | Per-run volumes for workspaces and sandboxes | PVCs, NFS `sandbox-mount` |
| 6 | Scaling and warm and cold on containers | In-place pod resize, the pool Deployment |
| 7 | A Compose bundle | Helm chart, helmfile, Istio ingress |
| 8 | Removal of the Kubernetes code | Operator, charts, mesh configuration |
| 9 | Three supported engines and a startup preflight | The operator's preflight checks |

### Questions settled with the PRD

| Question | Answer | Where it lands |
|----------|--------|----------------|
| Keep Kubernetes as a second runtime? | No. It is removed entirely | Decision 8 |
| Supported engines | Docker Engine, Docker Desktop and rootless Podman | Decision 9 |
| Sandbox isolation baseline | Hardened container with Landlock | Decision 1 |
| Proxy implementation | A Go proxy, no Envoy | Decision 2 |
| Identity binding | Network address on the tenant network | Decision 3 |

### Rationale

Option 1 is the only option that removes the cluster. Options 2 and 3 keep the cost that the PRD identifies as the problem. Option 4 removes the isolation the guarantees rely on. Because no installation exists, the usual argument for a gradual exit, keeping a working system alive while the replacement matures, does not apply, and removing Kubernetes first is the cheaper path.

---

## Architecture

### Host topology

```
                                host (Linux or WSL2), Docker Engine
 ┌──────────────────────────────────────────────────────────────────────────────┐
 │  network: keelgate-control                                                   │
 │   ingress ──► frontend, identity (API), inference-gateway, tool-gateway,     │
 │               policy-service, keelgate-triggers, keelgate-events, skills,    │
 │               keelgate-agents ◄── Docker API (restricted socket proxy)       │
 │   postgres, redis, dex, migrate (one shot)                                   │
 │                                                                              │
 │   enforcement proxy (attached to control, egress and every tenant network)   │
 │          ▲                         │ egress                                  │
 └──────────┼─────────────────────────┼─────────────────────────────────────────┘
            │                         ▼
 ┌──────────┴────────────────┐   network: keelgate-egress ──► internet
 │ network: keelgate-t-<id>  │
 │ internal: true (no route) │   one network per tenant
 │                           │
 │  runtime pool / agent     │   session-manager, session-runner, runtime-mcp,
 │  containers               │   shell
 │  sandbox containers       │   sandbox-exec
 │  per-run named volumes    │   kg-run-<run>, kg-sbx-<run>
 └───────────────────────────┘
```

### Request lifecycle of an agent call

```
harness ──► http://inference-gateway:8081 (alias of the proxy on the tenant network)
              │
              ▼
          enforcement proxy
            1. attribute: source IP ──► runtime_instances ──► tenant, agent type, run
            2. token:     cached platform JWT for that instance (exchanged at identity)
            3. decide:    tenant policy bundle, in-process, same input as ext_authz
            4. forward:   Authorization: Bearer <platform JWT> ──► inference-gateway
```

For an external destination the harness uses `HTTPS_PROXY`. The proxy runs the existing CONNECT path: attribute, authorize `connection:<name>:<action>`, broker the credential, terminate TLS and forward. Anything the harness sends without the proxy has no route.

---

## Decision 1: Runtime interface and Docker driver

`keelgate-agents` depends on a `Runtime` interface. The interface is the union of what `K8sProvisioner` and `scalerCluster` do today, named for the concepts instead of for pods. Both are deleted when the interface lands.

```go
// Package agents, file runtime.go.

// InstanceKind is the role of a runtime instance.
type InstanceKind string

const (
	InstancePool    InstanceKind = "pool"    // unbound session-manager
	InstanceAgent   InstanceKind = "agent"   // session-manager bound to an agent type
	InstanceSandbox InstanceKind = "sandbox" // per-run sandbox
)

// Instance is one runtime container or pod.
type Instance struct {
	ID        string // engine id, stable for the instance's life
	Name      string
	Kind      InstanceKind
	TenantID  string
	AgentType string // slug, empty for a pool instance
	RunID     string // set for a sandbox
	Addr      netip.Addr
	Busy      bool
	Memory    MemorySize // current reservation: warm or full
}

// Runtime is everything keelgate-agents asks of the platform that runs its workloads.
type Runtime interface {
	// Provisioning, from K8sProvisioner.
	ProvisionAgentType(ctx context.Context, at AgentType, tenant string) error
	ProvisionMissing(ctx context.Context, at AgentType, tenant string) error
	DeprovisionAgentType(ctx context.Context, at AgentType, tenant string) error
	ProvisionSandbox(ctx context.Context, run Run, agentTypeSlug, tenant string, spec SandboxSpec) (Sandbox, error)
	LookupSandbox(ctx context.Context, runID, tenant string) (Sandbox, bool, error)
	DeleteSandbox(ctx context.Context, runID, tenant string) (bool, error)
	SandboxEnvironment(ctx context.Context, runID, tenant string) (envID string, live bool, err error)

	// Scaling, from scalerCluster.
	SyncInstances(ctx context.Context) error
	Instances(ctx context.Context, at AgentType, tenant string) ([]Instance, error)
	LiveInstances(ctx context.Context, at AgentType, tenant string) ([]Instance, error)
	Bind(ctx context.Context, at AgentType, tenant string, busy bool) (Instance, error)
	Remove(ctx context.Context, tenant, id string) error
	SetBusy(ctx context.Context, tenant, id string, busy bool) (bool, error)
	Shrink(ctx context.Context, tenant, id string) error
	Grow(ctx context.Context, tenant, id string) error
	SizePool(ctx context.Context, tenant string, waits int32) error
}
```

Changes from the Kubernetes shapes:

- `BindPod` becomes `Bind` and returns the instance, so the caller has the address that Decision 3 registers.
- `RetireServiceAccount` and the `ClusterSPIFFEID` helpers leave the interface. They are Kubernetes identity chores that Decision 3 makes unnecessary.
- Sandbox images (`SandboxImage`, `SandboxImages`) move to the declarative path of Decision 4, and `Runtime` receives an image reference in `SandboxSpec`.

`K8sProvisioner` and its Kubernetes-only helpers are deleted. The scheduler tests that use fakes (`scaler_test.go`, the run scheduler tests) keep running against the interface, and the Docker driver gets its own tests against a fake engine client.

The Docker driver lives in `internal/agents/dockerruntime`. It uses the Docker Engine client library and owns these behaviours:

- **Creation.** One `ContainerCreate` per instance with: the tenant network and a static address from the tenant subnet, `cap_drop: [ALL]` plus the few the session runner needs, `no-new-privileges`, a read-only root filesystem when the harness allows it, a non-root user, memory and PID limits from the agent type, and labels (`keelgate.tenant`, `keelgate.kind`, `keelgate.agent`, `keelgate.run`).
- **Reconcile on start.** The controller lists containers by label and reconciles them with `runtime_instances`. An instance without a container is marked lost. A labelled container without a row is removed.
- **Pool.** `SizePool` keeps `agents.pool.size` idle containers per tenant, created from the pooled template. `Bind` selects one, writes the agent labels with a container update, and registers it (Decision 3). A replacement is created in the background.
- **Hardening baseline.** A runtime or sandbox container is a hardened container with Landlock, and nothing stronger is assumed. The container runs as a non-root user with the default seccomp profile, `no-new-privileges`, all capabilities dropped except those the session runner needs, a read-only root filesystem where the harness allows it, and a user namespace where the engine provides one (rootless Podman, rootless Docker). `keelgate-session-runner` confines the harness with Landlock to its workspace and its own binaries, as it does today. Stronger runtimes are Future Work.
- **Docker access.** Only `keelgate-agents` reaches the engine, through a socket proxy that allows the container, network and volume calls the driver uses and nothing else. No workload container mounts the socket.

## Decision 2: One host proxy and an internal network per tenant

### The enforcement proxy

The proxy is written in Go. The `egress-gateway` binary gains a **host mode** and absorbs the duties of `identity-proxy` and the per-pod `opa`. Envoy is not used in the new runtime. The reasons are in the code that exists:

- The egress gateway already handles CONNECT, terminates TLS, verifies the platform JWT through `AuthMiddleware`, resolves a connection from the request host and mints a credential.
- `identityproxy` already holds the token cache and its refresh logic. The Envoy `ext_proc` transport is the only part tied to the mesh. The cache and refresh code move into a shared package.
- The policy bundle (`authz.rego`) takes the same input whether Envoy or the proxy calls OPA, and the proxy evaluates it in-process from the tenant bundles it loads from `policy-service`, so the bundle stays unchanged (Amendment 1, item 6).

Host mode does four things per request:

1. **Attribute.** Resolve the source address to an `Instance` through the registry (Decision 3). A request from an address that is not registered is denied and logged.
2. **Token.** Obtain the platform JWT for that instance from the token cache, exchanging at the identity service when the cache is empty or near expiry.
3. **Decide.** Evaluate the tenant policy in-process with the request, the attributed principal and the route, in the shape Envoy's ext_authz sends today (Amendment 1, item 6).
4. **Forward.** For a platform service, set `Authorization: Bearer <platform JWT>` and forward. For an external host, run the existing broker path: authorize the connection scope, mint the credential, replace the token and forward.

The proxy denies by default. If the policy bundle or the registry is unavailable it fails closed, and so does a proxy that is down, because the agent network has no other route.

### Network isolation

- Each tenant has one Docker network created with `internal: true`. Docker gives an internal network no gateway and no NAT, so a container on it reaches only the other containers attached to it.
- The proxy is attached to every tenant network, to the control network and to a separate egress network that has a route out. It is the only container with a foot in each.
- On a tenant network the proxy registers network aliases for the platform services an agent calls (`identity`, `inference-gateway`, `tool-gateway`, `keelgate-events`). The base URLs that agents receive keep their current host names, and the proxy sits behind them.
- Agent and sandbox containers are created with `NET_RAW` and `NET_ADMIN` dropped, so a container cannot forge a source address or rewrite its interface.
- The embedded DNS server of an internal network must not resolve external names. This is a release gate: a test resolves a public name from an agent container and fails the build if it succeeds. If Docker forwards external lookups on internal networks, the runtime sets `--dns` to a stub in the proxy that answers only registered aliases.

### Isolation inside a tenant

All instances of one tenant share a network, so an agent container can open a connection to a sibling. Every port that a runtime container or sandbox listens on authenticates its caller with the platform token (the `sandbox-exec` trust boundary in [sandbox-exec-trust-boundary](2026-09-18-sandbox-exec-trust-boundary.md) already requires it), so reachability alone grants nothing. This is the main difference from Kubernetes isolation and is listed under Consequences.

## Decision 3: Registry-backed instance identity

### Instance registry

`keelgate-agents` owns a table of every runtime instance and its binding. It is the source of truth that the proxy reads.

```sql
CREATE TABLE runtime_instances (
    id              TEXT PRIMARY KEY,          -- engine container id
    tenant_id       TEXT        NOT NULL,
    kind            TEXT        NOT NULL CHECK (kind IN ('pool', 'agent', 'sandbox')),
    agent_type_id   TEXT,                      -- null for a pool instance
    run_id          TEXT,                      -- set for a sandbox
    addr            INET        NOT NULL,      -- static address on the tenant network
    state           TEXT        NOT NULL CHECK (state IN ('creating', 'ready', 'bound', 'draining', 'lost')),
    generation      BIGINT      NOT NULL DEFAULT 1,   -- bumped on every bind, forces the proxy to refresh
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX runtime_instances_addr_idx ON runtime_instances (tenant_id, addr) WHERE state <> 'lost';
CREATE INDEX runtime_instances_agent_idx ON runtime_instances (tenant_id, agent_type_id);
```

The proxy resolves a source address with a typed client at `internal/platform/clients/agents`: `GET /internal/runtime/instances?tenant=<id>&addr=<ip>`. It caches the answer for the instance's `generation` and invalidates on the event the controller publishes at every bind and remove. A cache miss goes to the controller, so a freshly bound container is usable at once.

### Attribution and the exchange

Attribution is by network address, and the address is the only factor. The agent presents no secret of its own with a request. Three properties keep the address trustworthy: the controller assigns each container a static address from the tenant subnet and records it before the container starts, the tenant network is the only network the container has, and the container cannot forge a source address because `NET_RAW` and `NET_ADMIN` are dropped.

- The principal of an instance is the tuple `(tenant, agent type, instance kind, run)`. It is the same information that the SPIFFE path encodes (`…/tenant/<ns>/agent/<type>`, `…/sandbox/<run>`), and the platform token carries the same claims.
- The proxy authenticates to the identity service as a control-plane component (below) and asks for a platform token for an instance: `POST /v1/exchange/instance` with the instance id. The identity service checks the caller is the proxy component, checks the instance in the registry and mints the token. A new `InstancePrincipalExtractor` implements the existing `PrincipalExtractor` interface so downstream handlers are unchanged.
- Agents never see the token. It stays in the proxy's cache and is added to the forwarded request.

### Control-plane component identity

Services need an identity of their own to call each other today, and SPIRE provides it. In the bundle each component gets a credential file under a Compose secret. The identity service exchanges `component credential → system token` using the existing SYSTEM principal model (`/system/<component>`). The signing key, JWKS and token verification are unchanged. Compose secrets are generated at first start by `make setup` and rotated by replacing the file.

### Why not keep SPIRE

SPIRE could run on one host, but it adds a server, an agent, a CSI driver and registration entries to deliver identities that `keelgate-agents` already knows, because it created the container. A second system that answers a question the first already holds is the cost this decision removes.

## Decision 4: Declarative files applied by `keelgate apply`

The operator today reads CRDs and calls each owning service's `/internal/declared/{kind}` endpoint (`declarative.Applier`) as the SYSTEM principal `operator`. Eight kinds use that contract (`virtualmodels`, `environments`, `agents`, `triggersources`, `triggers`, `policyroles`, `graders`, `skillbundles`). The other eight CRDs are reconciled by operator controllers and webhooks and each needs a port.

- A new command, `keelgate apply <dir>` (binary `keelgate-config`), reads YAML files, validates them with the existing `v1alpha1` types, resolves references (environment, agent and source ids) and calls the same `Applier` endpoints as the SYSTEM principal `config`. `declarative.OperatorComponent` becomes an allow-list of the operator and `config` during the transition.
- File format is the current manifest format: `apiVersion`, `kind`, `metadata`, `spec`. Existing example manifests under `deploy/` stay valid.
- `keelgate apply --watch` reconciles a directory when a file changes, and a periodic pass catches missed events.
- Pruning: an item that the directory no longer declares and that has `source = declared` is deleted. Items built through the API are never touched, which is the rule today.
- Ownership of the other eight kinds is assigned in Phase 4 by inventorying each controller (`integration`, `mcpserver`, `sandboximage`, `skillmarketplace`, `tenant` and the connection webhook, plus kinds served by other paths). Each becomes a service-side applier or a runtime action.
- Tenants: a `KeelgateTenant` file creates the tenant record and its Docker network through `keelgate-agents`, which replaces the tenant controller.

## Decision 5: Per-run volumes for workspaces and sandboxes

- Each run gets named volumes created by the driver: `kg-run-<run>` for the workspace and `kg-sbx-<run>` for the sandbox directory. The runtime container mounts both (the sandbox volume at `/workspaces/<run>/sandbox`) and the sandbox container mounts the volumes the `sandbox/mount` plan assigns it, so the layout of paths is the one in use today.
- Named volumes are the portable choice across the three engines. Docker Desktop keeps its storage inside a VM, and rootless Podman keeps it under the user's home. A host path would differ on each, and a Windows path would be slow and unsafe for a workspace.
- Both containers run on one host, so the NFS server and client in `sandbox-mount` have no job and are removed. The `Plan` logic that decides which paths are shared is reused to build the mount list.
- Landlock confinement inside `keelgate-session-runner` is unchanged.
- Cold removal deletes the volumes with the container, as the pods and PVC do today.

## Decision 6: Scaling, warm and cold on containers

The scheduler logic (placement watermark, pressure limit, start budget, `maxConcurrentRuns`, `minReplicas`, `maxReplicas`) stays as it is, behind the interface.

| Kubernetes behaviour | Docker implementation |
|----------------------|-----------------------|
| In-place resize of requests to warm size (Kubernetes 1.33) | `ContainerUpdate` of the memory **reservation** (soft limit) to the warm size, back to the full size on `Grow`. The hard limit is unchanged so a shrink never kills the process |
| Pod deletion at cold | Stop and remove the container, delete the workspace |
| `SizePool` from cold wakes | Create or remove idle pool containers |
| Pod memory from the session-manager endpoint | Unchanged: `scalerSessionManager` reads it from the instance |
| Node capacity | A host budget: `agents.scheduling.hostMemoryBudget`, the sum of hard limits the runtime may allocate. Placement refuses an instance that would exceed it |

A pending run that cannot be placed inside the budget fails after the existing start budget, with the existing event.

## Decision 7: Compose bundle

The distribution is `deploy/compose/`:

```
deploy/compose/
├── compose.yaml          # services, networks, volumes, secrets
├── .env.example          # domain, ports, image tag
├── config/               # per-service YAML that the chart renders today
├── tenants/example/      # example resources for keelgate apply
└── haproxy/haproxy.cfg   # ingress and TLS termination
```

- **Services.** Every control-plane binary is a service. `migrate` is a one-shot service and the others declare `depends_on: { migrate: { condition: service_completed_successfully } }`, which preserves the chart's pre-install hook ordering.
- **Networks.** `keelgate-control`, `keelgate-egress` and the tenant networks created at run time.
- **Secrets.** Compose `secrets:` read from files generated on first start. Nothing secret is baked into an image or an environment file that is committed.
- **Ingress.** HAProxy, already in `docker-compose.yml`, terminates TLS with the certificate from `make setup-tls` and routes by host to the frontend and API.
- **Telemetry.** A profile, `observability`, starts the LGTM stack. The default start has none.
- **Local development.** `make up` runs the bundle with the development overrides. `make redeploy SERVICE=<name>` rebuilds and recreates one service. The cluster targets are retired with the cluster.

## Decision 8: Removal of the Kubernetes code

Kubernetes is removed entirely and first. There is no second runtime, no adapter, no gate and no migration. The first change of the implementation deletes the code below, and the repository builds without it before the Docker runtime is written.

**Removed:** `backend/cmd/operator` and `internal/operator`, `backend/cmd/sandbox-mount`, `Dockerfile.operator`, `charts/`, `deploy/reference` (helmfile and Argo CD), `scripts/cluster`, the mesh `AuthorizationPolicy` and `EnvoyFilter` templates, the `K8sProvisioner`, the `scalerCluster` interface and the Kubernetes-only files of `internal/agents` (`k8s*.go`, `manifestpatch`, the workload cache), the SPIFFE and Istio support code, the Kubernetes-only tests, the cluster targets of the `Makefile`, and the workflows that build or lint charts. The Go module drops `client-go`, `controller-runtime`, `kustomize`, `go-spiffe` and the other Kubernetes dependencies that nothing else needs.

**Kept:** the declarative contract, the `PrincipalExtractor` interface, the scheduler, and the whole database schema. The `v1alpha1` resource types stay as the file schema, so their dependency on `k8s.io/apimachinery` for `TypeMeta` and `ObjectMeta` is replaced by two small local types.

## Decision 9: Three supported engines and a startup preflight

Docker Engine, Docker Desktop (WSL2 backend) and rootless Podman are supported. The driver speaks the Docker Engine API, which Podman serves through its compatible socket, so one driver covers all three. Each engine differs in ways that matter, so the driver does not assume them.

| Concern | Docker Engine | Docker Desktop | Rootless Podman |
|---------|---------------|----------------|-----------------|
| Socket reached by `keelgate-agents` | `/var/run/docker.sock` through the socket proxy | The WSL integration socket | `$XDG_RUNTIME_DIR/podman/podman.sock` |
| Volumes | Local named volumes | Inside the Desktop VM | Under the user's storage |
| Memory update on a running container | cgroup v2 | cgroup v2 in the VM | Needs the `memory` controller delegated to the user |
| User namespace | Optional | Optional | Always |
| Internal networks and static addresses | Supported | Supported | Supported with netavark |

The preflight runs when `keelgate-agents` starts and on `make setup`. It fails with a message that names the missing capability and the fix:

- The engine API version is at least the minimum the driver needs.
- cgroup v2 is in use, and for rootless operation the `memory` and `pids` controllers are delegated.
- An `internal: true` network can be created, and a container on it gets a requested static address.
- A running container's memory reservation can be updated.
- A throwaway container can create a Landlock ruleset, which proves the kernel feature that `keelgate-session-runner` needs.
- A container on an internal network cannot resolve a public name (the DNS gate of Decision 2).

---


## Implementation

### Phases

The order puts removal first, so every later step is written against a repository with no Kubernetes in it.

**Phase 1: Removal (1 week).** Delete the code listed in Decision 8 and get the backend, the frontend and the docs checks green without it. Agents and inference code that watch the cluster are cut back to what compiles: the runtime calls are stubbed behind the `Runtime` interface that Phase 2 fills.

**Phase 2: Runtime interface and Docker driver (3 to 4 weeks).** `Runtime`, `dockerruntime`, the engine preflight, per-run volumes, pool, bind, warm and cold, sandbox lifecycle, the `runtime_instances` table.

**Phase 3: Proxy and identity (3 to 4 weeks).** The `egress-gateway` host mode, the instance registry lookup, `/v1/exchange/instance`, the component credential exchange, the bypass test and the DNS gate.

**Phase 4: Declarative files and distribution (2 weeks).** `keelgate apply` and its watch mode, the ports of the remaining kinds, the Compose bundle, `make up` and `make down`, the WSL2 guide.

**Phase 5: Documentation and hardening (1 week).** Superseded ADRs marked, architecture pages rewritten, the CI matrix on Docker Engine and rootless Podman.

### Packages touched

| Area | Change |
|------|--------|
| `internal/agents` | `runtime.go` interface, `dockerruntime/` (driver, socket access, preflight), `runtime_instances` repository, scaler and provisioning call the interface |
| `internal/identity` | `InstancePrincipalExtractor`, `/v1/exchange/instance`, component credential exchange |
| `internal/identityproxy` | Token cache and refresh extracted to a library, the ext_proc server deleted in Phase 1 |
| `internal/egressgw` | Host mode: attribution, token injection, in-process tenant policy evaluation |
| `internal/platform/declarative` | `config` principal alongside `operator`, loader package shared with the CLI |
| `cmd/keelgate-config` | New binary for `keelgate apply` |
| `cmd/keelgate-agents` | Selects the runtime by configuration, starts the registry endpoint |
| `deploy/compose`, `Makefile`, `scripts` | New bundle and targets, cluster targets removed in Phase 1 |
| `docs` | Supersession of the three ADRs above, updates to `agent-execution`, `identity`, `connectivity` and the local development guide |

### Migration path

None. No installation of keelgate exists, so there is no data to move and no deployment to upgrade. A future installation starts from the migrations as they are (Amendment 2, item 6).

---

## Consequences

### Positive

- Install and idle cost drop to what one host can carry. The cluster, the mesh, SPIRE, the operator and per-pod sidecars leave the idle footprint.
- One proxy replaces three sidecars per instance, so a bound agent costs one container instead of one pod with four containers.
- NFS and node-to-node workspace sharing disappear.
- Identity depends on data keelgate already owns, so the platform has one fewer trust root to operate.
- Local development and server installs use the same bundle.

### Negative

- One host: no high availability and no scale beyond a machine.
- Isolation between agents of one tenant rests on token authentication at every port, not on network policy. Isolation between tenants rests on separate networks and on the proxy's attribution, which is weaker than namespaces plus a mesh.
- `keelgate-agents` holds the power to create containers. A flaw there reaches the host, so the socket proxy, rootless Docker and dropped capabilities are part of the design.
- There is no mTLS between services. The control network is trusted, and each service authenticates callers by token.
- Three engines to support and test. Rootless Podman needs cgroup delegation to resize memory, and Docker Desktop runs in a VM. The preflight and a CI matrix on Docker Engine and rootless Podman contain the cost, and Docker Desktop is verified by a documented check for each release because a hosted CI runner cannot run it.
- A larger change than the alternatives: a new driver, a new proxy mode, a new identity path and a new distribution, plus the removal work.

### Neutral

- The scheduler, the policy model, the scope vocabulary, the credential broker, the event spine and the frontend are unchanged.
- ADRs that describe the mesh and SPIFFE become historical and carry a supersession note.

---

## Validation

### Success Metrics

- Idle footprint of the control plane plus two warm agent containers is 2.5 GB or less, measured on the finished runtime.
- A fresh WSL2 Ubuntu reaches a working dashboard within 10 minutes of `make up` with image layers cached.
- The preflight and the bypass test pass on every change that touches the runtime or the proxy, on Docker Engine and rootless Podman.
- A bind of a warm container completes within 3 seconds at p95.
- Every resource kind round-trips from file to stored state with the same result as the CRD path.

### Monitoring

- The proxy emits an event for every denied request, including unattributed addresses, and counts them as a metric.
- The runtime emits events for create, bind, grow, shrink, stop and loss of an instance to the event spine.
- `keelgate-agents` exports the host memory budget, the reserved amount and the number of instances by kind.

## Amendment 1 (2026-12-15): Findings from the implementation

Writing the first implementation changed six details of the decisions above. The decisions stand.

1. **Agent principal ID.** An agent's principal ID is `agent:<tenant>/<slug>` (`token.AgentPrincipalID`), with no trust domain. A sandbox shares its agent's principal and is told apart by the `run_id` claim. Grants, delegations and token subjects use this one form. The tokens carry `agent_slug`, `agent_type_id`, `instance_id`, `instance_kind` and `run_id` claims copied from the registry row.
2. **Workspace volumes (Decision 5).** The per-run volume `kg-run-<run>` cannot work. A pool container exists before its runs, and the engine cannot add a volume to a running container. Each instance has one workspace volume `kg-ws-<key>`. A sandbox mounts it by subpath scoped to its run, plus its own `kg-sbx-<run>`. The sandbox folder is a directory of the workspace volume.
3. **Registry change signal (Decision 3).** `keelgate-agents` publishes every bind, removal and loss on the Redis channel `keelgate:runtime:instances` as `{"op", "id", "tenant_id", "addr", "generation"}`, after it writes the row. The proxy has no database, so a Redis subscriber drops its cached entry. A dropped subscription flushes the cache, and a miss still queries the service. The identity service and the proxy are the only callers of `GET /internal/runtime/instances`.
4. **Component credentials (Decision 3).** Each control-plane component presents a random credential file to `POST /api/v1/identity/exchange/component` and receives a SYSTEM token. The bundle generates the files with `deploy/compose/gen-component-credentials.sh`, and identity reads the SHA-256 digest of each from a verifier file. Compose secrets carry the credentials.
5. **Tenant network table and tenant CA (Decision 2).** `keelgate-agents` writes `tenant-networks.json` (each tenant's network and subnet) to a volume the proxy reads, and the proxy denies a connection whose source and listener are not on one tenant's subnet. `keelgate-agents` also creates a CA for each tenant with its network, which the proxy uses to terminate TLS for that tenant.

6. **Policy is evaluated in the proxy (Decision 2).** The shared `opa` container is removed. It could load only the gateway bundle, because per-tenant bundles share a root and cannot load into one OPA, and `authz_gateway.rego` has no egress posture rules, so an external CONNECT would have failed closed. The proxy instead loads each tenant's bundle from `policy-service` and evaluates `keelgate.authz` in-process with the OPA Go library, as the per-pod sidecar did. One document therefore decides a platform call, an MCP or route check and the egress posture of a CONNECT, with `authz.rego` unchanged.
   - **Bundles.** The proxy downloads a tenant's bundle with its component token on the first request of that tenant, then polls each loaded tenant at a random delay between 30 and 60 seconds, sending the revision as `If-None-Match`. A failed poll keeps the last good bundle, and a tenant with no bundle is denied.
   - **Input.** The input is the shape the sidecar received from the mesh proxy, `attributes.request.http` with the method, path, host and headers, built after the proxy injected the platform token. For a CONNECT the host and the path are the target authority. The rego still verifies the token against the identity JWKS. The policy data names that JWKS by the `identity` alias, which on a tenant network is the proxy, so the evaluator redials platform aliases to their control-network upstreams.
   - **Download authentication.** Every bundle download presents a platform token. A SYSTEM component may read any tenant. An agent or service principal may read its own tenant. The gateway bundle, which holds every tenant's grants and no longer has a reader, is served to SYSTEM components only. The one exception is the policy service's own evaluator, which polls over its loopback address.
   - **Consequence.** The cost of a decision moves into the proxy's request path. A decision is the evaluation of a prepared query, built once per bundle and reused, and it takes milliseconds because the policy verifies the JWT and matches routes on each call. The proxy holds a compiled bundle for each tenant that has an attributed instance, in addition to the one the broker's own evaluator holds. Memory and CPU in the proxy grow with the number of tenants and with request rate, and no shared decision point remains to scale or fail apart from the proxy.

## Amendment 2 (2026-12-22): Findings from the first full run

The first runs on a real engine, from sign-in to a finished run with a sandbox, changed six details. The decisions stand.

1. **Routes back to the control plane (Decision 2).** The session-manager reports a run's events and state to `keelgate-agents` and asks it for a sandbox, and it reads skill bundles from `skills-service`. Both calls start on a tenant network, so both services need a proxy route. A listener is told apart by its port alone and `identity` holds `8080`, so the proxy serves `keelgate-agents` on `8091`. A test loads the shipped configuration and fails when an instance is given a platform URL that is not a proxy route.
2. **Paths on a route (Decision 2).** A route can name the path prefixes it serves, after an optional `/run/{id}`. The proxy refuses any other path with `path_not_served` before it obtains a token. `keelgate-agents` serves `/internal/runs` to an instance and `skills-service` serves `/internal/v1/blobs`. The rest of both APIs cannot be reached from a tenant network. The handler still checks that the caller owns the run.
3. **Names on a tenant network (Decision 2).** The engine's DNS answers with every container that holds a name or an alias. `keelgate-agents` is attached to the tenant networks too, so its container must not share a name with a proxy alias. The container is `keelgate-agent-control`, and the runtime refuses to start on a clash.
4. **Pool template (Decision 6).** A pool container carries a hash of the image and the settings it was created from. After an upgrade or a configuration change the runtime replaces idle pool containers, and drains bound ones as their runs end. On a host with no memory to spare, a replacement waits for its predecessor to go.
5. **Memory for sandboxes (Decision 6).** Idle pool containers count towards the host budget. When a sandbox does not fit, the runtime removes idle pool containers first, and only when that frees enough. The pool fills again when memory returns.
6. **Schema and names (Migration path).** No installation exists, so the columns and names that only Kubernetes or an older release needed are removed from the migrations that created them, with no expand and contract step. A run stores `instance_id` in place of `pod_name` and `pod_ordinal`, an agent stores only `max_concurrent_runs`, and a declared item has the source `declared` in place of `crd`. An integration endpoint must be an https URL to a public host name, since a tenant network has no Services to name.

---

## Amendment 3 (2026-12-22): Cleanup is retried while the control plane runs

The runtime repaired leftovers only at startup. A removal that failed or came too early left a container behind until `keelgate-agents` restarted, and a recreated proxy stayed off every tenant network. Four repairs now run while it serves. The decisions stand.

1. **Sandboxes of ended runs (Decision 1).** The reaper removes, each minute, the sandbox of every run that ended or was deleted and still has a registry row. One query reads the run's state and the row together, so a live run is never among them. This covers a sandbox that appeared after its run ended and a removal that failed. A removal that fails is reported and keeps its row for the next sweep, and a row whose container is gone is removed.
2. **Failed removals (Decision 3).** A `draining` row is a removal that was decided. On each scaler pass the runtime removes every draining instance that no removal works on, with the grace the removal was decided with, or the delete grace after a restart. One instance is never removed twice at once. A shorter grace for a running removal only stops the container sooner.
3. **Pool instances that never start (Decision 6).** A pool instance that fails to start is marked draining before it is removed, so it leaves the pool count even when the removal fails.
4. **Control containers (Decision 2).** On each scaler pass the runtime inspects `keelgate-agents` and the proxy, and attaches each to the tenant networks it is not on, at its fixed address and aliases.

The retries live in the one `keelgate-agents` process of the bundle. A second replica would not know which removals the first is working on.

---

## Amendment 4 (2026-12-22): The proxy does not forward into its own networks

Decision 2 gives the proxy a foot in every network. A target that a sandbox names is therefore refused when its address is inside one of those subnets, whatever policy says: see Amendment 8 of [jit-credential-brokering-egress-gateway](2026-06-06-jit-credential-brokering-egress-gateway.md). A service that an operator attaches to a platform network is reachable from a sandbox only on an address outside them.

---

## Amendment 5 (2026-12-23): An agent with no run goes cold early when memory is short

An agent container holds 1 GiB of the host budget until the agent goes cold, 30 minutes after its last run ([agent-cold-tier](2026-11-22-agent-cold-tier.md), D6). The runtime only took memory back from idle pool containers (Amendment 2, item 5). On a small host, a new agent's run then stayed `pending` and failed, or a sandbox was refused, while agents that did nothing held the memory.

**Decision.** Under memory pressure, an agent that holds no run goes cold early (Decision 6).

1. **Shortage.** The runtime keeps the requests that the budget still refuses after the idle pool is taken: a sandbox, and the container of a run whose agent has none. A warm spare for the pool never counts. A request is forgotten one minute after its last refusal, or when its container exists. The missing bytes are computed from what the runtime holds now, without what is already being removed and what the idle pool can still give.
2. **Choice.** The scaler alone removes agent containers, under the agent lock. It takes only agents with no `pending`, `starting`, `active`, `idle` or `completing` run, the longest idle first, across tenants, and no more containers than cover the missing bytes. It removes none when all of them would not be enough. An agent keeps its containers for 1 minute after its last run ends.
3. **Operator settings.** With `coldAfterSecs: 0`, or `minReplicas` above 1, no agent goes cold early. The operator asked to keep the containers.
4. **The waiting request wins.** While a request waits, the pool creates no warm spare, and the scaler binds no container that holds no run. An agent that went cold early stays cold until its next run.

**Consequences.** A small host runs more agents than its budget holds at once. An agent that went cold early loses the files of its finished runs sooner than `coldAfterSecs`, as at any cold transition, and its next run takes a cold wake. The choice is made by the one `keelgate-agents` process of the bundle. It forgets which agents went cold early when it restarts, and binds their containers again while memory allows.

---

## Amendment 6 (2026-12-24): A finished trigger run gives its memory to one that waits

A run that ended its turn stays `idle` until its idle timeout: 5 minutes for a trigger run. It holds its sandbox, 4 GiB of the budget by default, and its agent's container. Amendment 5 left such runs alone. A waiting run failed after its start budget of 3 minutes, and a waiting sandbox after 3 attempts in about 15 seconds. So on a host with room for one sandbox, a trigger that fired within 5 minutes of another failed. A test on a 5 GiB budget showed it: the second run failed after 180 seconds while the first was idle.

**Options.**

- **A shorter idle timeout for trigger runs.** It ends every run sooner, also with memory to spare, and a follow-up event finds no run to join. The waiting run still depends on two timers.
- **Remove only the sandbox and keep the run.** The agent's container stays, and a later turn finds its installs and processes gone.
- **End finished trigger runs only when a request waits (chosen).**

**Decision.**

1. **Finished runs.** When idle agents do not hold the missing memory, the scaler completes trigger runs that have been `idle` for 15 seconds, the longest idle first, and no more than cover the missing bytes. It completes none when all of them would not be enough. The sandbox goes at once, and the agent's container after the grace of Amendment 5 when the agent holds no other run.
2. **Runs that stay.** A run a person wrote to, a run whose trigger sets its own idle timeout, and a run a person or an agent started keep their idle timeout.
3. **Waiting runs.** A run that waits for host memory stays `pending` with no time limit, as one whose agent is full does. The runs that hold the memory end by themselves.
4. **Waiting sandboxes.** A sandbox the budget refuses uses up no attempt. The session-manager asks again every 5 seconds within the provisioning budget of 10 minutes, and the run shows that it waits for memory.
5. **Never fits.** A container that does not fit an empty host, a sandbox beside its agent's container, is refused as before, since waiting would not help.
6. **A message to a run that ends.** The state decides: a run that took a message is no longer `idle` and goes on, and a message to a run that just completed is refused, so that its sender starts a new run.

**Consequences.** Triggers that follow each other on a small host run one after the other. Under memory pressure a trigger run can be joined by a later event for 15 seconds instead of 5 minutes, and the event then starts a new run. A run can wait for as long as others hold the memory: an idle run of a person holds it for 20 minutes by default.

---

## Future Work

- Stronger sandbox isolation per environment (gVisor, Sysbox or microVMs) selected in the `Environment` resource.
- A second host that runs instances for one control plane, which needs a registry address scheme that spans hosts and replaces the per-run volumes.
- A single-binary control plane build.

---

## Related Decisions

- Supersedes (when implemented): [kubernetes-only-local-development](2026-07-10-kubernetes-only-local-development.md), [service-mesh-and-network-enforcement-infrastructure](2026-03-05-service-mesh-and-network-enforcement-infrastructure.md), [spiffe-spire-workload-attestation](2026-03-05-spiffe-spire-workload-attestation.md)
- Revised by this decision: [envoy-ext-proc-sidecar-token-injection](2026-03-21-envoy-ext-proc-sidecar-token-injection.md), [enforcement-sidecar-injection-and-preflight](2026-09-04-enforcement-sidecar-injection-and-preflight.md), [dynamic-spiffe-identity-grants-and-tenant-isolation](2026-03-17-dynamic-spiffe-identity-grants-and-tenant-isolation.md)
- Builds on: [unified-identity-model](2026-03-05-unified-identity-model.md), [universal-gateway-policy-enforcement](2026-03-05-universal-gateway-policy-enforcement.md), [platform-scope-enforcement-middleware](2026-06-04-platform-scope-enforcement-middleware.md), [sandbox-provisioning-and-shell-proxy](2026-05-11-sandbox-provisioning-and-shell-proxy.md), [sandbox-exec-trust-boundary](2026-09-18-sandbox-exec-trust-boundary.md), [demand-driven-agent-scaling](2026-11-09-demand-driven-agent-scaling.md), [agent-cold-tier](2026-11-22-agent-cold-tier.md)
