// docker-bake.hcl
//
// Uses matrix targets to enumerate every backend image built by the generic
// backend/Dockerfile. Each expanded target maps 1:1 to a directory under
// backend/cmd/ and supplies the SERVICE build arg that selects the correct
// main package.

variable "REGISTRY" {
  default = "ghcr.io"
}

variable "IMAGE_NAMESPACE" {
  default = "keelgate"
}

variable "IMAGE_TAG" {
  default = "latest"
}

variable "REPOSITORY_URL" {
  default = "https://github.com/evoelsewhere/keelgate"
}

variable "NEXT_PUBLIC_APP_URL" {
  default = "https://local.keelgate.evoelsewhere.asia:8443"
}

// Set from versions.hcl, which every build passes as a second file. A build
// without them fails at the step that needs them. `bake --print` works without
// them, for the release scripts that only read tags.
variable "GO_VERSION" {}
variable "GOLANGCI_LINT_VERSION" {}
variable "BUF_VERSION" {}
variable "PNPM_VERSION" {}
variable "PROTOC_GEN_GO_VERSION" {}
variable "PROTOC_GEN_GO_GRPC_VERSION" {}
variable "DEADCODE_VERSION" {}
variable "GITLEAKS_VERSION" {}
variable "GH_STACK_VERSION" {}

target "_backend-default" {
  context    = "./backend"
  dockerfile = "Dockerfile"
  pull       = true
}

target "backend-images" {
  inherits = ["_backend-default"]
  name     = "keelgate-${item.service}"
  matrix = {
    item = [
      { service = "identity" },
      { service = "inference-gateway" },
      { service = "policy-service" },
      { service = "egress-gateway" },
      { service = "tool-gateway" },
      { service = "skills-service" },
      { service = "migrate" },
    ]
  }
  args = {
    SERVICE = item.service
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-${item.service}"
    "org.opencontainers.image.description" = "keelgate backend service image for ${item.service}"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-${item.service}:${IMAGE_TAG}"]
}

target "backend-tenant-images" {
  inherits = ["_backend-default"]
  name     = "keelgate-${item.service}"
  matrix = {
    item = [
      { service = "example" },
    ]
  }
  args = {
    SERVICE = item.service
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-${item.service}"
    "org.opencontainers.image.description" = "keelgate backend service image for ${item.service}"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-${item.service}:${IMAGE_TAG}"]
}

target "keelgate-config" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-config"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-config"
    "org.opencontainers.image.description" = "keelgate apply: applies declared resources (tenants, agents, models, roles) from files"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-config:${IMAGE_TAG}"]
}

target "keelgate-agents" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-agents"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-agents"
    "org.opencontainers.image.description" = "keelgate agents service — agent type registry and run lifecycle management"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-agents:${IMAGE_TAG}"]
}

target "keelgate-triggers" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-triggers"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-triggers"
    "org.opencontainers.image.description" = "keelgate triggers service — webhook ingestion, trigger management API, manual fire, and the cron scheduler"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-triggers:${IMAGE_TAG}"]
}

target "keelgate-events" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-events"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-events"
    "org.opencontainers.image.description" = "keelgate events service: the event log relay, the event read API and the event streams"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-events:${IMAGE_TAG}"]
}

target "keelgate-shell" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-shell"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-shell"
    "org.opencontainers.image.description" = "keelgate shell proxy for agent sandbox environments"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-shell:${IMAGE_TAG}"]
}

// Not a matrix entry: the matrix names images "keelgate-${service}", which would
// yield "keelgate-keelgate-mcp" for the keelgate-mcp service directory.
target "keelgate-mcp" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-mcp"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-mcp"
    "org.opencontainers.image.description" = "keelgate MCP server — keelgate's management surface as MCP tools over Streamable HTTP"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-mcp:${IMAGE_TAG}"]
}

target "keelgate-slack-mcp" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-slack-mcp"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-slack-mcp"
    "org.opencontainers.image.description" = "Slack MCP server: Slack tools over Streamable HTTP with the token of each request"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-slack-mcp:${IMAGE_TAG}"]
}

target "keelgate-runtime-mcp" {
  inherits = ["_backend-default"]
  args = {
    SERVICE = "keelgate-runtime-mcp"
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-runtime-mcp"
    "org.opencontainers.image.description" = "keelgate MCP server for agent runtime tooling"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-runtime-mcp:${IMAGE_TAG}"]
}

target "keelgate-session-manager" {
  context    = "./backend"
  dockerfile = "Dockerfile.session-manager"
  pull       = true
  labels = {
    "org.opencontainers.image.title" = "keelgate-session-manager"
    "org.opencontainers.image.description" = "keelgate session-manager — Go binary + Node.js for Claude Code integration"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-session-manager:${IMAGE_TAG}"]
}

target "keelgate-sandbox-base" {
  context    = "./backend"
  dockerfile = "Dockerfile.sandbox-exec"
  pull       = true
  args = {
    SANDBOX_BASE_VERSION = IMAGE_TAG
    GO_VERSION           = GO_VERSION
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-sandbox-base"
    "org.opencontainers.image.description" = "keelgate sandbox base image: sandbox-exec, general CLIs, Go and Python"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-sandbox-base:${IMAGE_TAG}"]
}

// Bundled sandbox images (docs/adr/2026-10-07-bundled-sandbox-images.md). Each
// builds FROM keelgate-sandbox-base, which the named context resolves to the base
// target in the same bake run. A matrix job never waits on a pushed base tag.
target "_sandbox-image" {
  context  = "./backend"
  contexts = {
    keelgate-sandbox-base = "target:keelgate-sandbox-base"
  }
  labels = {
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
}

target "keelgate-sandbox-go" {
  inherits   = ["_sandbox-image"]
  dockerfile = "Dockerfile.sandbox-go"
  args = {
    GOLANGCI_LINT_VERSION = GOLANGCI_LINT_VERSION
    BUF_VERSION           = BUF_VERSION
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-sandbox-go"
    "org.opencontainers.image.description" = "keelgate sandbox image: the base image plus golangci-lint, buf and protoc"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-sandbox-go:${IMAGE_TAG}"]
}

target "keelgate-sandbox-python" {
  inherits   = ["_sandbox-image"]
  dockerfile = "Dockerfile.sandbox-python"
  labels = {
    "org.opencontainers.image.title" = "keelgate-sandbox-python"
    "org.opencontainers.image.description" = "keelgate sandbox image: the base image plus ruff and pytest"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-sandbox-python:${IMAGE_TAG}"]
}

target "keelgate-sandbox-node" {
  inherits   = ["_sandbox-image"]
  dockerfile = "Dockerfile.sandbox-node"
  args = {
    PNPM_VERSION = PNPM_VERSION
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-sandbox-node"
    "org.opencontainers.image.description" = "keelgate sandbox image: the base image plus Node LTS and pnpm"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-sandbox-node:${IMAGE_TAG}"]
}

// keelgate-dev: keelgate's own development tools at the versions in versions.hcl. The
// release bundle does not register it.
target "keelgate-sandbox-dev" {
  inherits   = ["_sandbox-image"]
  dockerfile = "Dockerfile.sandbox-dev"
  contexts = {
    keelgate-sandbox-go   = "target:keelgate-sandbox-go"
    keelgate-sandbox-node = "target:keelgate-sandbox-node"
  }
  args = {
    PROTOC_GEN_GO_VERSION      = PROTOC_GEN_GO_VERSION
    PROTOC_GEN_GO_GRPC_VERSION = PROTOC_GEN_GO_GRPC_VERSION
    DEADCODE_VERSION           = DEADCODE_VERSION
    GITLEAKS_VERSION           = GITLEAKS_VERSION
    GH_STACK_VERSION           = GH_STACK_VERSION
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-sandbox-dev"
    "org.opencontainers.image.description" = "keelgate sandbox image for keelgate development: keelgate's pinned development tools"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-sandbox-dev:${IMAGE_TAG}"]
}

target "keelgate-frontend" {
  context    = "./frontend"
  dockerfile = "Dockerfile"
  pull       = true
  args = {
    NEXT_PUBLIC_APP_URL = NEXT_PUBLIC_APP_URL
    KEELGATE_VERSION        = IMAGE_TAG
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-frontend"
    "org.opencontainers.image.description" = "keelgate frontend service image"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
    "org.opencontainers.image.licenses" = "Apache-2.0"
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-frontend:${IMAGE_TAG}"]
}

// The tools of the software catalogue (docs/adr/2026-12-23-environment-software-and-sizes.md, D4), one image for
// each folder software/<name>/<version>, built by the generic backend/Dockerfile.software. They are in the software
// group, not in default: `make up` does not build them. Each has its own layer cache, so a build repeats only the tools
// whose folder changed. A test of backend/internal/platform/software holds this list to tools.yaml.
target "software-images" {
  context    = "./software"
  dockerfile = "../backend/Dockerfile.software"
  name       = "keelgate-software-${item.name}-${replace(item.version, ".", "_")}"
  matrix = {
    item = [
      { name = "awscli", version = "2" },
      { name = "azure-cli", version = "2" },
      { name = "chromium", version = "156" },
      { name = "cpp", version = "23" },
      { name = "dotnet", version = "10" },
      { name = "ffmpeg", version = "8" },
      { name = "firefox", version = "1.65" },
      { name = "firefox", version = "1.66" },
      { name = "gitleaks", version = "8" },
      { name = "go", version = "1.25" },
      { name = "go", version = "1.26" },
      { name = "google-cloud-sdk", version = "596" },
      { name = "graphviz", version = "14" },
      { name = "imagemagick", version = "7" },
      { name = "java", version = "21" },
      { name = "java", version = "25" },
      { name = "k6", version = "2" },
      { name = "libreoffice", version = "26.2" },
      { name = "mongosh", version = "2" },
      { name = "mysql-client", version = "9.7" },
      { name = "nats-cli", version = "0.5" },
      { name = "node", version = "22" },
      { name = "node", version = "24" },
      { name = "opentofu", version = "1.13" },
      { name = "pandoc", version = "3" },
      { name = "php", version = "8.5" },
      { name = "playwright", version = "1" },
      { name = "postgresql-client", version = "18" },
      { name = "python", version = "3.12" },
      { name = "python", version = "3.14" },
      { name = "redis-client", version = "8" },
      { name = "ruby", version = "3.4" },
      { name = "rust", version = "1.100" },
      { name = "semgrep", version = "1" },
      { name = "shellcheck", version = "0.11" },
      { name = "sqlcmd", version = "1" },
      { name = "trivy", version = "0.77" },
      { name = "webkit", version = "1.65" },
      { name = "webkit", version = "1.66" },
    ]
  }
  args = {
    NAME    = item.name
    VERSION = item.version
  }
  labels = {
    "org.opencontainers.image.title" = "keelgate-software-${item.name}-${item.version}"
    "org.opencontainers.image.description" = "keelgate software catalogue: ${item.name} ${item.version}"
    "org.opencontainers.image.source" = REPOSITORY_URL
    "org.opencontainers.image.url" = REPOSITORY_URL
  }
  tags = ["${REGISTRY}/${IMAGE_NAMESPACE}/keelgate-software-${item.name}-${item.version}:${IMAGE_TAG}"]
}

// Default group — all images built by CI and `docker buildx bake`.
// Adding a new image here automatically includes it in the CI matrix.
group "default" {
  targets = [
    "backend-images",
    "keelgate-config",
    "keelgate-agents",
    "keelgate-triggers",
    "keelgate-events",
    "keelgate-shell",
    "keelgate-mcp",
    "keelgate-slack-mcp",
    "keelgate-runtime-mcp",
    "keelgate-session-manager",
    "keelgate-sandbox-base",
    "keelgate-sandbox-go",
    "keelgate-sandbox-python",
    "keelgate-sandbox-node",
    "keelgate-sandbox-dev",
    "keelgate-frontend",
  ]
}

// Every tool of the software catalogue. The release builds it beside default.
group "software" {
  targets = ["software-images"]
}
