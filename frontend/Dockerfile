# =============================================================================
# keelgate Frontend — multi-stage Docker build
# =============================================================================
#
# Build context: frontend/  (self-contained pnpm workspace)
#
# Usage (from repo root):
#   docker build -t keelgate-frontend:latest \
#     --build-arg NEXT_PUBLIC_APP_URL=https://local.keelgate.evoelsewhere.asia:8443 \
#     frontend/
#
# NEXT_PUBLIC_APP_URL must be provided as a build arg because Next.js inlines
# NEXT_PUBLIC_* variables into the client-side JavaScript bundle at build time.
# It is also injected at runtime by the Compose file for
# server-side code that reads process.env.NEXT_PUBLIC_APP_URL directly.
# =============================================================================

# ── Stage 1: deps ─────────────────────────────────────────────────────────────
# Install all workspace dependencies with a frozen lockfile.
# Separated from the build stage so Docker layer caching skips re-installs
# when only source files change (not package.json or pnpm-lock.yaml).
# deps and builder run on the build platform, and only the runner stage builds
# per target. The standalone output traces sharp for /_next/image, so pnpm
# installs its linux musl binaries for both image architectures.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS deps

WORKDIR /app

# Enable corepack and pin pnpm to the version locked in package.json.
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./

# Copy workspace package manifests before installing so pnpm can resolve the
# @keelgate/hades workspace dependency without copying all source files.
COPY src/packages/hades/package.json ./src/packages/hades/

RUN --mount=type=cache,target=/root/.local/share/pnpm/store/v3 \
    corepack prepare pnpm@10.32.1 --activate && \
    pnpm install --frozen-lockfile --os=linux --cpu=x64 --cpu=arm64 --libc=musl

# ── Stage 2: builder ──────────────────────────────────────────────────────────
# Copy all source files and produce a standalone Next.js build.
FROM deps AS builder

WORKDIR /app

COPY . .

# NEXT_PUBLIC_APP_URL is inlined into the client bundle at build time.
ARG NEXT_PUBLIC_APP_URL=https://local.keelgate.evoelsewhere.asia:8443
ENV NEXT_PUBLIC_APP_URL=${NEXT_PUBLIC_APP_URL}

# KEELGATE_API_URL and BFF_SESSION_SECRET are server-side only, but Next.js
# evaluates server modules during `next build` to collect page data, so they
# must be present at build time to pass validation. These placeholder values
# are never used at runtime — the Compose file injects the real values.
ARG KEELGATE_API_URL=http://identity:8080/api/v1
ARG INFERENCE_GATEWAY_URL=http://inference-gateway:8081/v1
ARG POLICY_GATEWAY_URL=http://policy-service:8084/v1
ARG POLICY_SERVICE_URL=http://policy-service:8083/api/v1
ARG KEELGATE_AGENTS_URL=http://agents:8080
ARG KEELGATE_TRIGGERS_URL=http://triggers:8097/api/v1
ARG TOOL_GATEWAY_URL=http://tool-gateway:8096
ARG SKILLS_SERVICE_URL=http://skills-service:8098/v1
ARG KEELGATE_EVENTS_URL=http://events:8099/v1
# hadolint ignore=DL3025
# BFF_SESSION_SECRET is a placeholder value only — Next.js evaluates server
# modules at build time to collect page data, so the variable must be present
# to pass validation. The real secret is set in the container's environment at
# runtime and never baked into the image.
ARG BFF_SESSION_SECRET=build-time-placeholder-not-used-at-runtime
ENV KEELGATE_API_URL=${KEELGATE_API_URL} \
    INFERENCE_GATEWAY_URL=${INFERENCE_GATEWAY_URL} \
    POLICY_GATEWAY_URL=${POLICY_GATEWAY_URL} \
    POLICY_SERVICE_URL=${POLICY_SERVICE_URL} \
    KEELGATE_AGENTS_URL=${KEELGATE_AGENTS_URL} \
    KEELGATE_TRIGGERS_URL=${KEELGATE_TRIGGERS_URL} \
    TOOL_GATEWAY_URL=${TOOL_GATEWAY_URL} \
    SKILLS_SERVICE_URL=${SKILLS_SERVICE_URL} \
    KEELGATE_EVENTS_URL=${KEELGATE_EVENTS_URL} \
    BFF_SESSION_SECRET=${BFF_SESSION_SECRET}

# Standalone output traces all runtime dependencies and produces a self-contained
# server.js entry point — no separate node_modules install needed in the runner.
ENV NEXT_OUTPUT=standalone

RUN pnpm build

# Bundle the theme validator as /app/validate-theme.mjs, to check a theme before it is mounted.
RUN node scripts/bundle-validate-theme.mjs

# ── Stage 3: runner ───────────────────────────────────────────────────────────
# Minimal production image — only the standalone output, static assets, and public dir.
FROM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS runner

WORKDIR /app

# Non-root user matching uid/gid 65532 used by all other keelgate service containers.
RUN addgroup --system --gid 65532 keelgate && \
    adduser  --system --uid 65532 --ingroup keelgate keelgate

# Standalone output: server.js, traced node_modules and validate-theme.mjs.
COPY --from=builder --chown=keelgate:keelgate /app/.next/standalone ./

# Static assets must be copied separately — standalone output does not include them.
COPY --from=builder --chown=keelgate:keelgate /app/.next/static ./.next/static

# Public directory (favicon, robots.txt, etc.).
COPY --from=builder --chown=keelgate:keelgate /app/public ./public

USER keelgate

EXPOSE 3000

ENV PORT=3000 \
    HOSTNAME=0.0.0.0 \
    NODE_ENV=production

# The release tag the image is built for, shown in the top bar. The server reads it when it runs. It is
# declared last because the tag changes on every commit, and a build argument is part of the cache key of
# every later RUN step: in the builder stage it repeated the Next.js build for each new tag.
ARG KEELGATE_VERSION=dev
ENV KEELGATE_VERSION=${KEELGATE_VERSION}

CMD ["node", "server.js"]
