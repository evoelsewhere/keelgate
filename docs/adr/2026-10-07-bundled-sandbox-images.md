# Bundled Sandbox Images

**Status:** Accepted  
**Date:** 2026-10-07  
**Deciders:** Platform Engineering  
**Technical Story:** [Bundled Sandbox Images PRD](../prd/bundled-sandbox-images.md)  

---

## Context

The change touches _How does it connect?_ by adding images that sandboxes run in. Identity, policy and egress for a sandbox stay as they are for any registered image.

keelgate ships one sandbox image, `keelgate-sandbox-base`, built from `backend/Dockerfile.sandbox-exec`. It carries general command-line tools, Go and Python, and has no Node. The operator registers it in every tenant as the `SandboxImage` `keelgate-base` (`backend/internal/operator/tenant_sandboximage.go`). A platform team that needs another toolchain builds an image on the base in its own pipeline and registers it per tenant.

The operator accepts a `SandboxImage` only when the image runs as uid 100 and carries the `io.keelgate.sandbox.base` label (`backend/internal/operator/sandboximage_registry.go`). `docker-bake.hcl` defines every published image, and the release signs every image it lists (`.github/scripts/stamp-release-charts.sh`).

A run keeps its build caches on its own volume. `runfs.InstallEnv` points `GOMODCACHE`, `GOCACHE` and the npm paths at the run-local volume, sandbox-exec moves `HOME` into the run's workspace, and the sandbox root filesystem is read-only. pnpm also writes to its store on every install. A dependency cache baked into an image at its default path is therefore never used. Measured with empty caches on 2026-10-07:

*   `go mod download` in `backend/` fills a 1.13 GiB module cache (378 MB with zstd). In a sandbox it takes about 38 s.
*   `pnpm install --frozen-lockfile` in `frontend/` fills an 884 MiB store (208 MB with zstd). In a sandbox it takes about 27 s.
*   A Go build cache for `backend/` is 2.0 GiB (399 MB with zstd).
*   `keelgate-sandbox-base` is about 340 MB compressed.

### Goals

*   keelgate ships Go, Python and Node sandbox images built on `keelgate-sandbox-base` and released with it.
*   Platform teams choose which bundled images every tenant receives and which of them stay warm.
*   keelgate publishes `keelgate-dev` with keelgate's development tools at the versions the repository pins.

### Non-Goals

*   Changes to `SandboxImage` validation, warming or environments.

---

## Decision Drivers

None at this time.

---

## Considered Options

### D1. Where the Images Are Built

*   **Same repository and pipeline (chosen):** The images live in this repository and are built, versioned, signed and released with `keelgate-sandbox-base`.
*   **Separate images repository (rejected):** A separate repository builds and releases the images. The base label version would need coordination across repositories, and the images would need a second release and signing pipeline.

### D2. What the Language Images Add

*   **Toolchain extras on the base (chosen):** `keelgate-sandbox-base` keeps Go and Python as common scripting languages, and each language image adds its toolchain extras.
*   **Runtimes out of the base (rejected):** Go and Python move into the language images. Agents would lose the common scripting languages in the default environment.

### D3. How Tenants Receive the Images

*   **Chart-registered images (chosen):** The chart registers each bundled image in every tenant with per-image `enabled` and `warm` values.
*   **Documented examples only (rejected):** keelgate documents example images that platform teams build themselves. Every organization would rebuild the same images.

### D4. Where `keelgate-dev` Is Registered

*   **Outside the chart (chosen):** `keelgate-dev` is published with the other images and stays out of the chart.
*   **In the chart (rejected):** Every tenant would receive `keelgate-dev`. The image serves keelgate development and does not serve tenants.

### D5. What `keelgate-dev` Pre-Caches

*   **Tools only (chosen):** `keelgate-dev` carries the pinned tools and no dependencies.
*   **Caches at their default paths (rejected):** Runs do not read them and still download every dependency.
*   **Go modules through a `file://` GOPROXY (rejected):** The image holds the module download cache, and Go copies modules from it into the run-local cache. It adds about 378 MB compressed to save about 38 s per run.
*   **pnpm store seeded at sandbox start (rejected):** sandbox-exec copies a store from the image into the run-local volume. It needs a change to sandbox-exec, and every `keelgate-dev` sandbox start copies about 884 MiB of small files.
*   **Modules, pnpm store and Go build cache (rejected):** The image grows to about four times the base, and the build cache goes stale first.

---

## Decision

keelgate will build `keelgate-go`, `keelgate-python`, `keelgate-node` and `keelgate-dev` on `keelgate-sandbox-base` in the existing image pipeline, and the chart will register the three language images in every tenant.

### 1. Images

Each image has its own Dockerfile in `backend/` that builds `FROM keelgate-sandbox-base`, installs as root and ends with `USER 100:100`. Each image inherits the base label.

*   **`keelgate-go`:** `golangci-lint`, `buf` and `protoc`.
*   **`keelgate-python`:** `ruff` and `pytest` on top of the `uv` in the base.
*   **`keelgate-node`:** Node 24 LTS and `pnpm`.
*   **`keelgate-dev`:** builds on `keelgate-sandbox-node`, copies `golangci-lint` and `buf` from `keelgate-sandbox-go`, and adds `protoc-gen-go`, `protoc-gen-go-grpc`, `deadcode`, `gitleaks`, `helm` and the `gh stack` extension. It carries no dependency caches.

### 2. Tool Versions

The tool versions and `GO_VERSION` move from the `Makefile` to `versions.hcl` at the repository root. The `Makefile` and `docker buildx bake` both read it. `keelgate-sandbox-node` pins its full Node release in its Dockerfile. `make check-versions` fails when `GO_VERSION` differs from the `go` directive in `backend/go.mod`, and `make check` runs it.

### 3. Names, Tags and Architectures

The image repositories are `keelgate-sandbox-go`, `keelgate-sandbox-python`, `keelgate-sandbox-node` and `keelgate-sandbox-dev`. The registered `SandboxImage` names are `keelgate-go`, `keelgate-python`, `keelgate-node` and `keelgate-dev`. Every image is tagged with the keelgate release and builds for `linux/amd64` and `linux/arm64`. Each bake target builds on the base from the same commit through `contexts = { keelgate-sandbox-base = "target:keelgate-sandbox-base" }`.

### 4. Chart Values

Every bundled image is enabled by default and not warm:

```yaml
agents:
  sandboxImages:
    bundled:
      go:
        enabled: true
        warm: false
        image: ""
      python:
        enabled: true
        warm: false
        image: ""
      node:
        enabled: true
        warm: false
        image: ""
```

A non-empty `image` replaces the reference, the same as `agents.config.sandboxImage`. The chart does not pin digests. The operator resolves each tag to a digest when it validates the `SandboxImage`.

### 5. Operator

On every tenant reconcile, the operator creates or patches each enabled bundled `SandboxImage` and deletes each disabled one. It labels them `app.kubernetes.io/managed-by: keelgate-operator` and `keelgate.evoelsewhere.asia/component: bundled-sandbox-image`, and it changes only a `SandboxImage` that carries both labels. If a tenant registered its own `SandboxImage` under a bundled name, the operator leaves it in place, does not register the bundled image in that tenant, and logs the conflict at debug level. A failure on one image does not stop the others.

### 6. Disabled Images

An environment keeps its image name when the image is disabled. Provisioning a sandbox in it returns a 409 that names the unregistered image. Running sandboxes keep running, and edits to the environment fail validation until it selects another image.

### 7. `keelgate-dev` Registration

keelgate's own deployment registers `keelgate-dev` with `warm: true` through its GitOps repository.

### Rationale

None at this time.

---

## Consequences

### Positive

*   A new installation offers Go, Python and Node sandboxes without an image pipeline of its own.
*   The release signs the bundled images with the other images.
*   `versions.hcl` keeps the `Makefile`, the base image and `keelgate-dev` on one set of tool versions.

### Negative

*   Every release builds four more images.
*   Every enabled bundled image adds a `SandboxImage` to each tenant, and every warm one adds a pre-pull DaemonSet.
*   Every `keelgate-dev` run downloads keelgate's Go modules and frontend packages.
*   A tenant that registered an image under a bundled name does not receive that bundled image.

### Neutral

*   `keelgate-base` and `agents.config.sandboxImage` are unchanged.

---

## Implementation

*   Dockerfiles: `backend/Dockerfile.sandbox-go`, `Dockerfile.sandbox-python`, `Dockerfile.sandbox-node` and `Dockerfile.sandbox-dev`.
*   Build: `versions.hcl`, `docker-bake.hcl` and `docker-bake.local.hcl`.
*   Chart: `charts/keelgate/values.yaml` and `charts/keelgate/templates/operator/config.yaml`.
*   Operator: `backend/internal/operator/tenant_sandboximage.go`.

---

## Validation

None at this time.

---

## Related Decisions

*   [Sandbox environments](2026-10-03-sandbox-environments.md)
*   [Install and distribution model](2026-09-04-install-and-distribution-model.md)

## References

*   [Sandbox Environments PRD](../prd/sandbox-environments.md)

---

**Last Updated:** 2026-10-08

## Amendment 2026-12-23

`keelgate-dev` is no longer built by default or published with a release. No stack registers it since keelgate runs on Docker Compose, and it made every build heavier. The Dockerfile and its bake target stay: `docker buildx bake -f docker-bake.hcl -f versions.hcl --load keelgate-sandbox-dev` builds it for an environment that works on keelgate itself.
