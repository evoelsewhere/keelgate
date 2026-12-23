# Remove Kubernetes Connections

**Status:** Accepted
**Date:** 2026-12-23
**Deciders:** khuonghung
**Technical Story:** keelgate runs on Docker images and uses no Kubernetes. Supersedes [kubernetes-connection-bearer-adapter-and-gateway-ca-trust](2026-07-06-kubernetes-connection-bearer-adapter-and-gateway-ca-trust.md).

---

## Context

keelgate runs on Docker ([docker-runtime](2026-12-15-docker-runtime.md)). What remains of Kubernetes is a feature for agents: a `kubernetes` connection type with its own adapter and action vocabulary, a kubeconfig written into each sandbox, a Kubernetes error body on denials, and `kubectl` and `kustomize` in the sandbox base image.

The product owner decided that keelgate has nothing to do with Kubernetes. Nobody uses the product yet, so there is no data or configuration to migrate.

---

## Options

1. **Keep the connection type.** Agents keep resource-category grants on a cluster. keelgate keeps an adapter that follows the Kubernetes API, and the base image keeps two tools that most agents never run.
2. **Keep the adapter, remove the tools from the image.** A team builds its own image with `kubectl`. The adapter, the kubeconfig and the denial body stay.
3. **Remove all of it.** keelgate has two connection types for agents, `github_app` and `apikey`.

---

## Decision

Option 3. The `kubernetes` connection type, its adapter, the sandbox kubeconfig and the Kubernetes denial body are removed. The sandbox base image carries no `kubectl` or `kustomize`, and no optional language runtime: a team adds tools by building its image on the base image.

The CA certificate of a connection stays. It belongs to every connection type whose host has a private certificate authority.

---

## Consequences

* keelgate has no Kubernetes-aware connection. Agents can no longer reach a Kubernetes API with a brokered credential that keelgate understands. A team that needs a cluster uses an MCP server or an API key connection.
* An API key connection grants `read` and `write` by HTTP method only. `read` on a cluster's API server covers Secrets, so the cluster's own access rules have to narrow the token.
* A `Connection` that declares `adapter: kubernetes` has no adapter, and the gateway refuses its calls.
* The base image is smaller and pins fewer downloads.
