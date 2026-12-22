# Docker Runtime - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-15  
**Last Updated:** 2026-12-15  
**Owner:** evoelsewhere  
**Stakeholders:** Platform operators, agent developers, tenant administrators, security reviewers

---

## Executive Summary

keelgate runs on a single Docker host, with no Kubernetes, Istio or SPIRE. One Compose bundle starts the control plane, the agent runtime and the enforcement proxy on a Linux machine or on Windows through WSL2. The runtime keeps the guarantees that define the product: every agent has its own identity, every action is checked against policy before it runs, and agents never hold credentials. The target is an idle footprint near 2 GB and an install measured in minutes, against a local cluster that needs 8 GiB reserved today.

Kubernetes support is removed entirely and first: the operator, the charts and the mesh configuration leave the repository before the Docker runtime is written. No installation exists, so no compatibility or migration path is kept. Docker Engine, Docker Desktop and rootless Podman are all supported.

---

## Problem Statement

### Current State

keelgate runs only on Kubernetes. The local path is a k3d cluster ([kubernetes-only-local-development](../adr/2026-07-10-kubernetes-only-local-development.md)) that carries the whole production stack:

- Sixteen control-plane Deployments and two DaemonSets, installed by one chart.
- Istio (`istiod`, the CNI and an ingress gateway) and SPIRE (server, agent and CSI driver), installed by helmfile before the chart.
- An operator with sixteen CRDs, and webhooks that inject sidecars into every agent and sandbox pod.
- Three sidecars (`istio-proxy`, `identity-proxy`, `opa`) on every agent runtime pod and every sandbox pod, plus a pool of idle session-manager pods per tenant.
- The Grafana LGTM stack for telemetry.

The agent runtime also depends on Kubernetes features: pod binding through labels, a scaler that resizes pods in place (Kubernetes 1.33 or a feature gate), per-tenant namespaces, PVCs, and an NFS mount (`sandbox-mount`) so that a sandbox on one node can share a directory with an agent on another.

### User Pain Points

- A laptop needs Docker with at least 4 CPUs and 8 GiB allocated before the first `make up`, and the first build takes a long time.
- Most of the memory goes to infrastructure around the agents: sidecars, the mesh control plane, SPIRE and observability. Idle agents cost more than the agents' own work.
- A small team that wants to run keelgate on one virtual machine has to run a Kubernetes cluster to do it.
- Windows users reach the stack only through WSL2 plus Docker plus k3d, which stacks three layers of virtualization and networking.
- Debugging an agent run means reading mesh policy, SPIFFE registrations and sidecar logs before reading the run itself.
- The accepted local-development decision removed the lightweight loop on purpose, so no cheaper way to exercise the platform exists.

### Business Impact

- Adoption: the install cost is the first thing a prospective operator meets. A one-host install lowers it from a cluster project to a command.
- Operating cost: reserved memory and idle sidecars set the minimum size of the machine that can run keelgate.
- Delivery speed: the slow local loop and the number of moving parts raise the cost of every contribution.

---

## Goals and Objectives

### Primary Goals

1. Run the complete platform on one Docker host, on Linux and on Windows through WSL2, with no Kubernetes components.
2. Keep the three guarantees ([unified identity](../adr/2026-03-05-unified-identity-model.md), [universal gateway policy enforcement](../adr/2026-03-05-universal-gateway-policy-enforcement.md), credentials injected at egress) with the same observable behaviour for users, agents and policy.
3. Cut the idle footprint and the install time by a large factor.
4. Configure the platform from files that use the existing declarative schemas, so a tenant's setup stays reviewable in a repository ([declarative resources](declarative-resources.md)).
5. Offer one way to run keelgate locally and on a single server.

### Success Metrics

- Idle footprint of the control plane plus two warm agent containers is 2.5 GB or less, measured on the finished runtime.
- The engine preflight and the bypass test pass on Docker Engine and rootless Podman in CI, and on Docker Desktop in a documented check for each release.
- A fresh WSL2 Ubuntu with Docker reaches a working dashboard in 10 minutes or less from `make up`, with image layers cached.
- 100% of agent egress passes through the enforcement proxy. A test container on the agent network with no proxy configured reaches nothing outside the host.
- Zero credentials appear in agent container environment, filesystem or logs.
- Every resource kind that has a CRD today loads from a file and produces the same stored state.
- An agent run on a warm container starts in 3 seconds or less before the harness begins.

### Non-Goals

- Multi-host scale-out, scheduling across machines and high availability. A single host is the supported shape.
- Hard isolation between tenants equal to Kubernetes namespaces plus a mesh. The runtime documents its isolation model and leaves stronger guarantees to a later decision.
- Windows-native containers. Linux containers on WSL2 or a Linux host are the only supported targets.
- Changes to the product API, the frontend contract, the scope vocabulary or the policy model.
- Swarm, Nomad or any other orchestrator.
- Compatibility with Kubernetes installations, and any migration from them. No installation exists.

---

## User Stories

### Primary User Stories

**US-001**  
**As a** contributor on Windows,  
**I want to** start keelgate with one command in WSL2,  
**So that** I can run and debug the platform without running a cluster.

**Acceptance Criteria:**
- [ ] `make up` brings up the control plane, a pool of agent containers and the proxy on a clean WSL2 Ubuntu with Docker.
- [ ] The dashboard is reachable from the Windows browser on the documented local address.
- [ ] `make down` removes the containers and keeps the data volumes.

---

**US-002**  
**As a** platform operator with one virtual machine,  
**I want to** install keelgate from a Compose bundle and a configuration directory,  
**So that** I can run it without building a cluster.

**Acceptance Criteria:**
- [ ] A documented bundle starts the platform on a Linux host with Docker.
- [ ] Secrets come from files or the environment and never from images.
- [ ] Upgrading the bundle applies database migrations before new services take traffic.

---

**US-003**  
**As a** tenant administrator,  
**I want to** keep agents, environments, triggers, roles and models as YAML files and apply them,  
**So that** my setup is reviewed and versioned like code.

**Acceptance Criteria:**
- [ ] `keelgate apply <dir>` creates, updates and removes resources so that the stored state matches the files.
- [ ] A change to a watched directory reconciles within 10 seconds.
- [ ] Resources written by the API are not removed by `apply`, as today for declared resources.

---

**US-004**  
**As a** security reviewer,  
**I want** proof that an agent cannot reach the network or a credential except through the proxy,  
**So that** the guarantees hold without a mesh.

**Acceptance Criteria:**
- [ ] Agent and sandbox containers sit on a network with no route outside the host.
- [ ] The proxy attributes every request to one run and one agent and evaluates policy before forwarding.
- [ ] An automated test asserts that a direct connection from an agent container fails.

---

**US-005**  
**As an** agent developer,  
**I want** a run to start from a warm container in seconds,  
**So that** interactive work stays fast on a small machine.

**Acceptance Criteria:**
- [ ] A pool of idle runtime containers is kept per tenant and bound to an agent type on demand.
- [ ] Binding and replacing a pool container needs no image pull.

---

**US-006**  
**As an** operator,  
**I want** the runtime to stay inside the host's memory budget,  
**So that** a burst of runs degrades gracefully and never starves the control plane.

**Acceptance Criteria:**
- [ ] Placement respects a configured host memory budget and the existing watermark and pressure limits.
- [ ] Idle agents shrink to a warm size and then stop, matching the warm and cold timers of today.
- [ ] A pending run fails with the existing start-budget event when no capacity appears in time.

### Secondary User Stories

**US-007**  
**As a** maintainer,  
**I want** the Kubernetes code to leave the repository in the first change,  
**So that** the project carries one runtime.

**US-008**  
**As a** contributor,  
**I want** telemetry to be optional,  
**So that** the default install does not run a metrics stack.

---

## Proposed Solution

### High-Level Approach

keelgate-agents drives containers through a runtime interface instead of calling the Kubernetes API. One host-level proxy replaces the per-pod sidecars and the mesh. Workload identity comes from the platform, which knows which run lives in which container, instead of from a certificate authority. Declarative files replace CRDs. Compose and a reverse proxy replace Helm and the ingress gateway.

The control-plane services stay as they are. They already run as ordinary Go binaries against Postgres and Redis.

### User Experience

#### User Flow

1. The operator runs `make up` (local) or `docker compose up -d` with the bundle (server).
2. The bundle starts Postgres, Redis, the identity provider, the control plane, the proxy and the dashboard behind a reverse proxy.
3. The operator applies a configuration directory with `keelgate apply`.
4. A user starts a run. keelgate-agents binds a warm container to the agent type, provisions the sandbox container next to it when the run needs one, and issues the run's identity.
5. The harness works. Every outbound call goes through the proxy, which attaches credentials after policy allows the call.
6. When the agent goes idle, its container shrinks to the warm size, then stops after the cold timer.

### Key Components

- **Runtime interface.** The operations `keelgate-agents` needs: create, bind, resize, stop and remove a runtime container; create and remove a sandbox container; mount a workspace; report memory use. Two implementations are in play during the transition (Kubernetes and Docker), and the Kubernetes one is deleted at the end.
- **Docker runtime driver.** Implements the interface on the Docker Engine API. Runtime and sandbox containers share per-run named volumes for the workspace, so the NFS mount between nodes is not needed and the same driver works on all three engines.
- **Enforcement proxy.** One process per host that merges the work of `identity-proxy`, the OPA decision point and the egress gateway: it attributes a request to a run, evaluates policy, injects the credential and forwards the call. Agent containers sit on an internal network whose only reachable peer is the proxy.
- **Run identity.** `keelgate-agents` records each container's address, tenant, agent type and run in a registry when it creates or binds the container. The enforcement proxy attributes a request by its source address, and the identity service exchanges that attribution for the same platform token as today. The agent presents no secret of its own.
- **Declarative loader.** Reads resource files, validates them with the existing schemas and reconciles them into the database through the declarative engine that the operator controllers already use.
- **Distribution bundle.** Compose file, reverse proxy configuration, example configuration directory and a `make` wrapper for local use.
- **Observability.** Structured logs and OTLP export stay. The Grafana stack becomes an optional Compose profile.

---

## Scope

### In Scope

- A runtime interface in `keelgate-agents` and a Docker implementation.
- The enforcement proxy and the per-container identity scheme.
- File-based declarative configuration and the `keelgate apply` command.
- The Compose bundle, the reverse proxy and the local development path on WSL2.
- Removal of the operator, the Helm charts, the helmfile reference deployment and the mesh configuration, first.
- New ADRs that supersede the Kubernetes-only local development, service mesh and SPIFFE decisions.

### Out of Scope

- Multi-host scheduling and high availability.
- Rewriting the control-plane services into one binary.
- Changes to the policy model, scopes or the frontend.
- A hosted offering.

### Future Considerations

- Stronger sandbox isolation (gVisor, Sysbox or microVMs) as an option per environment.
- A single-binary build that runs the control plane in one process.
- A second host that runs agent containers for the same control plane.

---

## Requirements

### Functional Requirements

**Must Have (P0):**
- [ ] The control plane starts from Compose with no Kubernetes, Istio or SPIRE dependency.
- [ ] Docker Engine, Docker Desktop (WSL2 backend) and rootless Podman are supported. A startup preflight checks the engine's API version, cgroup v2, internal networks, static addresses, memory updates and Landlock, and refuses to start with a clear message when one is missing.
- [ ] `keelgate-agents` places and manages runs through the runtime interface, with a Docker implementation passing the existing run and scheduling behaviour tests.
- [ ] Every outbound request from an agent or sandbox container goes through the enforcement proxy, which evaluates policy and injects credentials.
- [ ] Agent and sandbox containers cannot reach any network except the proxy.
- [ ] A run, its harness and its sandbox share per-run named volumes with the same path layout as today.
- [ ] Declarative resource files cover every kind that has a CRD, with `keelgate apply` and a watch mode.
- [ ] Identity and delegation: the platform token carries the same claims for an agent, a sandbox and a pool container as it does now.
- [ ] Database migrations run before dependent services start.

**Should Have (P1):**
- [ ] Warm and cold scaling by resizing and stopping containers, with a host memory budget.
- [ ] Per-tenant pools of idle runtime containers.
- [ ] `make up` and `make down` on WSL2 with documented prerequisites and a TLS and DNS path that works from the Windows browser.

**Nice to Have (P2):**
- [ ] A Compose profile for Grafana and OTLP collection.
- [ ] A selectable sandbox runtime per environment (gVisor, Sysbox or microVMs).

### Non-Functional Requirements

**Performance:**
- A warm container binds to a run in 3 seconds or less at p95.
- Proxy overhead per request stays under 5 ms at p95, excluding upstream time and the policy bundle load.

**Security:**
- The Docker socket is never mounted into an agent, a sandbox or the proxy. Only `keelgate-agents` reaches the Docker API, through a restricted path.
- Attribution is by network address. Each container has a static address from its tenant network, recorded before it starts, and cannot forge a source address because `NET_RAW` and `NET_ADMIN` are dropped.
- The proxy denies by default. A request it cannot attribute is rejected and logged.
- Containers run as non-root with dropped capabilities, a read-only root filesystem where the harness allows it, and Landlock inside the session runner as today.
- The runtime documents the isolation it provides on one host and how it differs from namespace and mesh isolation.

**Reliability:**
- Control-plane services restart with the engine's restart policy. The agents controller reconciles runtime containers with its own database on start.
- A crashed proxy blocks agent egress and never opens it.

**Scalability:**
- A single host supports the agent concurrency its memory budget allows, bounded by `maxConcurrentRuns` and the host watermark. Scaling beyond one host is a non-goal.

**Observability:**
- Every proxied call, policy decision, bind, resize and stop emits the existing structured events to the event spine.
- Container lifecycle events appear in the run's timeline.

---

## Dependencies

### Internal Dependencies

- `keelgate-agents`: the scaler, the run scheduler, pool and sandbox provisioning move behind the runtime interface.
- `identity`, `identity-proxy`, `egress-gateway` and `policy-service`: the identity exchange accepts the proxy's instance attribution, and the proxy reuses their decision and credential code.
- The declarative engine in `internal/platform`: reused for file-based reconciliation.
- `inference-gateway`, `tool-gateway`, `keelgate-events`, `keelgate-triggers`: unchanged apart from how they authenticate callers.
- `deploy` and `scripts`: replaced by the Compose bundle.

### External Dependencies

- One of: Docker Engine 25 or later with Compose v2, Docker Desktop with the WSL2 backend, or Podman 5 or later in rootless mode with its Docker-compatible socket. The host kernel has cgroup v2 and Landlock enabled, which includes the WSL2 kernel.
- A reverse proxy for ingress (HAProxy is already in the Compose file).
- Postgres and Redis, as today.

---

## Risks and Mitigations

| Risk | Impact | Probability | Mitigation |
|------|--------|-------------|------------|
| A process in a container reaches the Docker API and escapes the model | High | Medium | Never mount the socket into workloads, restrict the controller's access, support rootless Docker, test for it |
| An agent bypasses the proxy | High | Medium | Internal-only network, deny by default, an automated bypass test in CI |
| Containers on one host can see each other's traffic or spoof identity | High | Medium | One network per tenant, static addresses recorded before start, `NET_RAW` dropped, authentication on every listening port |
| Scope creep: rebuilding every Kubernetes feature | Medium | High | The P0 list defines what the Docker runtime does. Everything else is deferred to a later decision |
| The repository does not build for a while after the removal | Medium | High | Remove first, then restore the build behind the `Runtime` interface before any new code is written |
| Differences between the three engines (cgroup delegation under rootless Podman, the Docker Desktop VM filesystem, network behaviour) | Medium | High | One engine-facing driver on the Docker API, per-run named volumes instead of host paths, a startup preflight, a CI matrix |
| Warm resize behaves differently from in-place pod resize | Low | Medium | Cover with scheduler tests and a measured warm size per harness |
| The footprint target is missed | Medium | Low | Measure the current cluster first, set the target from data, cut optional services by profile |

---

## Alternatives Considered

### Alternative 1: Keep Kubernetes, remove Istio and SPIRE

**Description:** Run k3d or k3s without the mesh, with identity from ServiceAccount tokens and a forward proxy for egress.

**Why not chosen:**
- The enforcement path (ext_proc, ext_authz, transparent egress) must be redesigned anyway, so most of the hard work is shared with this PRD.
- The operator, 16 CRDs, pod pools, PVCs and NFS stay, and with them most of the install weight and the Windows friction.
- It does not reach the goal of running keelgate without a cluster.

### Alternative 2: Docker Swarm or Nomad

**Description:** Use another orchestrator that is lighter than Kubernetes and supports several hosts.

**Why not chosen:**
- Multi-host is a non-goal, so the extra machinery has no payoff.
- It adds a new scheduler to learn and a new API to integrate with, with no reuse from the current code.

### Alternative 3: Run agents as host processes

**Description:** Start session runners directly on the host with Landlock and namespaces, with no container engine.

**Why not chosen:**
- It removes the image-based sandbox environments that agents use today.
- It gives up the network isolation that makes the proxy guarantee enforceable.
- It stays open as a later, lighter profile.

---

## Open Questions

Decided on 2026-12-15:

1. **Remove Kubernetes or keep it as a second runtime?**
   - **Status:** Resolved. Kubernetes is removed entirely and first. There is no second runtime and no transition.
   - **Owner:** evoelsewhere

2. **Which engine is supported first?**
   - **Status:** Resolved. All three: Docker Engine, Docker Desktop and rootless Podman.
   - **Owner:** evoelsewhere

3. **Baseline sandbox isolation.**
   - **Status:** Resolved. A hardened container with Landlock. gVisor, Sysbox and microVMs are a later option.
   - **Owner:** evoelsewhere

4. **Proxy implementation.**
   - **Status:** Resolved. A Go proxy that reuses the egress gateway's broker and the identity proxy's token cache. Envoy is not used.
   - **Owner:** evoelsewhere

5. **Container identity binding.**
   - **Status:** Resolved. Attribution by network address on the tenant network.
   - **Owner:** evoelsewhere

6. **Migration from Kubernetes installations.**
   - **Status:** Resolved. None. No installation exists, so nothing migrates.
   - **Owner:** evoelsewhere

---

## Timeline and Milestones

### Phases

Durations count from approval of the plan.

**Phase 1: Removal** (1 week)
- Kubernetes, Istio, SPIRE, charts and operator code deleted. The repository builds and its checks pass without them.

**Phase 2: Runtime interface and Docker driver** (3 to 4 weeks)
- `Runtime`, the driver, the engine preflight, per-run volumes, pool, bind, warm and cold, sandboxes.

**Phase 3: Proxy and identity** (3 to 4 weeks)
- Enforcement proxy in Go, the instance registry, the identity exchange, the bypass test.

**Phase 4: Declarative files and distribution** (2 weeks)
- `keelgate apply`, the Compose bundle, `make up`, the WSL2 guide.

**Phase 5: Documentation and hardening** (1 week)
- Superseded ADRs marked, architecture pages rewritten, the CI matrix.

### Key Milestones

- [x] PRD Approved: 2026-12-15
- [ ] ADR Created
- [ ] Kubernetes code removed
- [ ] Docker runtime passes the P0 list

---

## Appendix

### Related Documents

- [Kubernetes-only local development](../adr/2026-07-10-kubernetes-only-local-development.md), to be superseded
- [Service mesh and network enforcement](../adr/2026-03-05-service-mesh-and-network-enforcement-infrastructure.md), to be superseded
- [SPIFFE and SPIRE workload attestation](../adr/2026-03-05-spiffe-spire-workload-attestation.md), to be superseded
- [Envoy ext_proc sidecar token injection](../adr/2026-03-21-envoy-ext-proc-sidecar-token-injection.md)
- [Enforcement sidecar injection and preflight](../adr/2026-09-04-enforcement-sidecar-injection-and-preflight.md)
- [Sandbox provisioning and shell proxy](../adr/2026-05-11-sandbox-provisioning-and-shell-proxy.md)
- [Declarative resources](declarative-resources.md)
- [Agent control plane](agent-control-plane.md)
- [Install and distribution](install-and-distribution.md)

### Glossary

- **Runtime interface:** the set of operations `keelgate-agents` needs from whatever runs containers or pods.
- **Enforcement proxy:** the per-host process that attributes, authorizes and credentials every outbound call of an agent.
- **Warm and cold:** the two idle states of an agent, defined in [agent execution](../architecture/agent-execution.md).

---

**Approval Signatures:**

- [ ] Product Owner: _________________ Date: _______
- [ ] Technical Lead: _________________ Date: _______
- [ ] Security Review: _________________ Date: _______
