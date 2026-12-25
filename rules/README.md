# keelgate Lint Rules

Custom static-analysis rules that enforce keelgate's architectural decisions at CI time. Backend changes run lint and the relevant Go tests through `make check`.

[Architecture tests](../backend/tests/architecture/boundaries_test.go) parse production imports across build tags. Each top-level package under `backend/internal` may import its own tree and platform packages. The egress gateway also owns the credentials package and imports its root directly. Platform packages cannot import feature code.

The tests also reject direct `Repository` parameters on functions and methods in feature roots. This is a syntactic guard for wiring unions. It does not resolve type aliases or measure whether a narrower interface has unused methods. Run `go test ./tests/architecture` from `backend/` for fast feedback.

The two lint tiers cover individual call sites and package bans.

| Tier | Mechanism | File | What it can catch |
|------|-----------|------|-------------------|
| 1 | `gocritic` / `ruleguard` AST matcher | `rules/keelgate_rules.go` | Call-site patterns, argument shapes, expression forms |
| 2 | `depguard` import ban | `.golangci.yml` | Whole-package imports |

---

## Tier 1: AST rules (`rules/keelgate_rules.go`)

Each function in the file is one rule. The rule name is the function name. Violation messages say what to use instead.

| Rule | What it bans |
|------|-------------|
| `spanSetStatusLocalErr` | `span.SetStatus(_, err.Error())`: dynamic local error string in span status |
| `spanSetStatusCtxErr` | `span.SetStatus(_, ctx.Err().Error())`: dynamic context error in span status |
| `spanSetStatusErrorDirect` | `span.SetStatus(<pkg>.Error, _)` under any import alias outside `internal/platform/observability`: use `observability.RecordFailure`, which also sets `error.type` |
| `spanAttrStringLocalErr` | `attribute.String(_, err.Error())`: raw error string in a span attribute |
| `spanAttrStringCtxErr` | `attribute.String(_, ctx.Err().Error())`: context error string in a span attribute |
| `spanAttrKeyVocabulary` | `attribute.String("run_id", ...)`: a string literal as an attribute key instead of a semconv or `internal/platform/observability` constant |
| `noRawJsonDecodeRequest` | `json.NewDecoder(r.Body).Decode(...)`: raw body decode bypassing `api.DecodeJSON` |
| `noFmtErrorfStringErr` | `fmt.Errorf("...: %s", err)`: `%s` formatting that discards the error chain |
| `noRawHttpClientLiteral` | `http.Client{...}` composite literal outside the httpclient base package |
| `noHttpErrorInHandler` | `http.Error(w, ...)`: plain-text error response bypassing `api.ErrorResponse` |
| `noDirectWriteHeader` | `w.WriteHeader(code)`: bare status code bypassing `api.JSON` / `api.ErrorResponse` |
| `noProductNameLiteral` | a prose `keelgate` / `keelgate` string literal in a speaking package: the product name must come from `internal/platform/brand` |
| `noPgxpoolInEventProducers` | `*pgxpool.Pool` in an event producer package outside tests: a producer holds a `*storage.Pool` to join the context transaction |

### Span telemetry rules

Span status descriptions and span attributes are indexed by observability backends (Jaeger, Tempo, Datadog). A dynamic `err.Error()` string leaks internal hostnames, connection strings, and upstream messages into those indexes, a security and cardinality problem. The mandatory pattern is:

```go
observability.RecordFailure(span, err, errSentinel) // err as an exception event; sentinel as status and error.type
```

The rules target the literal identifier `err` and the `ctx.Err()` chain, which covers all realistic violations without false-positives against correctly named package-level sentinels.

### HTTP handler rules

`api.DecodeJSON`, `api.ErrorResponse`, and `api.JSON` each do three things in one call: write the standard `{code, message, details}` JSON envelope, record the outcome on the active OTel span, and emit a structured log line. Using raw stdlib equivalents silently drops all three signals.

### Error wrapping rule

`%s` in `fmt.Errorf` discards the error chain. `errors.Is` and `errors.As` become useless against the resulting error. Always use `%w`.

### Service-to-service HTTP rule

`httpclient.Base` is the sole legitimate owner of `*http.Client`. It injects W3C `traceparent`/`tracestate` headers, opens a `SpanKindClient` OTel span, and logs transport outcomes. A raw `http.Client{}` literal bypasses all of this.

### Product name rule

A white-labelled install must never show the keelgate name in text its people or agents read, so every such string takes the name from `internal/platform/brand`. The rule matches the whole word `keelgate`, case-insensitively, not adjacent to `-`, `_` or `/`, nor to a `.` followed by a letter or digit: `keelgate.evoelsewhere.asia`, `keelgate-base`, `keelgate-system` and `KEELGATE_RUN_ID` pass, prose fails, including a sentence ending `keelgate.`. It is scoped to `internal/agents`, `internal/keelgatemcp`, `internal/egressgw` and `internal/platform/sandboximages` through `m.File().PkgPath`, and skips a literal passed directly to a `logging.Logger` method, since log lines keep the keelgate name.

Two limits of the bundled ruleguard shape the rule. A bare `$s` pattern never visits a literal, so the rule names each position a literal can occupy (call argument, composite-literal element, const or var initialiser, return, assignment, operand of `+`). And gogrep has no pattern for a struct field's tag, so the rule does not see a `jsonschema:"..."` description. `scripts/check-brand-tags.go`, run by `make brand-tags-check` as part of `make check`, parses the same packages and fails on a struct tag that matches the same word pattern. Keep tag text neutral and put the product-specific sentence in code, as `internal/keelgatemcp/tools_agents.go` does.

### Event producer rule

An event producer package holds a `*storage.Pool`. The rule matches the `*pgxpool.Pool` type in any non-test file of a package in `eventProducerPackages`. The pattern lists `internal/agents`, `internal/triggers`, `internal/identity` and the policy-service repositories `internal/policyservice/grants`, `internal/policyservice/roles` and `internal/policyservice/tenantbudget`. The reference feature is included so new services copy transaction-aware storage. Add a package to that pattern when its repositories move to `storage.Pool`.

### Exclusions

Some call sites are legitimately exempt. Rather than scattering `//nolint` directives, all exceptions are centrally declared as path-scoped rules in the `exclusions:` block of `.golangci.yml` with documented rationale. Notable examples:

- `internal/platform/api/`: owns `DecodeJSON` and `api.JSON`; permitted to call `json.NewDecoder` and `w.WriteHeader` directly
- `internal/platform/clients/httpclient/`: owns `*http.Client`; permitted to construct one
- `internal/identity/service.go`: constructs `*http.Client` for coreos/go-oidc provider discovery (external IdP, not a platform service)
- `internal/platform/middleware/`: uses `http.Error` in the defensive nil-handler guard that fires before any request context exists
- `internal/platform/middleware/metrics.go` and `internal/triggers/metrics.go`: metric labels (`method`, `route`, `status`, `state`) are not span attributes and keep their names
- `internal/egressgw/tlsca/`: the X.509 subject of the per-tenant CA's leaf certificates is an identifier, not prose, and keeps the keelgate name
- `internal/agents/sessionmanager/acp_profile_codex.go` and `acp_profile_opencode.go`, scoped by `source:` to the one declaration line each, and `acp_profile_evo.go` for `evoProvider`: these are the config-table keys the runtimes key on; the provider display name beside them reads the brand

There is deliberately no exclusion for ruleguard's `used Run() with an empty rule set` message. It appears on every file when `rules/keelgate_rules.go` fails to load, which is how a DSL construct the bundled ruleguard rejects surfaces, and never when it loads; excluding it would switch every Tier 1 rule off without a signal.

---

## Tier 2: Import bans (`depguard` in `.golangci.yml`)

| Rule name | Banned package(s) | Allowed in |
|-----------|------------------|------------|
| `no-stdlib-log` | `log`, `log/slog` | `cmd/` and `platform/logging/slog.go` only |
| `no-otel-span-mgmt-in-service-clients` | `go.opentelemetry.io/otel/codes`, `.../otel/trace` | `httpclient/base.go` only |
| `no-database-sql` | `database/sql` | `platform/storage/` only |
| `no-raw-viper` | `github.com/spf13/viper` | `platform/config/` only |
| `no-raw-yaml` | `gopkg.in/yaml.v2`, `gopkg.in/yaml.v3`, `go.yaml.in/yaml/v3` | `platform/config/` only |
| `no-third-party-routers` | `gin`, `chi`, `echo`, `gorilla/mux` | nowhere |

### Why depguard instead of ruleguard for these?

Import bans don't need AST inspection: the presence of the import path is the violation. `depguard` handles this more reliably than a ruleguard pattern because it operates on the resolved import graph, not on call-site text.

### `no-stdlib-log`

Stdlib `log` and `log/slog` produce unstructured output and have no access to the OTel trace ID in context. All application code must use the injected `*logging.Logger`. `cmd/` entrypoints are exempt because `log.Fatal` is the only option for bootstrap panics that occur before the logger is constructed. `platform/logging/slog.go` is exempt because it adapts `*logging.Logger` to `*slog.Logger` for libraries that accept only slog, such as `acp-go-sdk`.

### `no-otel-span-mgmt-in-service-clients`

`httpclient.Base` owns span lifecycle for all outbound HTTP calls. Individual typed service clients (e.g. `platform/clients/identity/client.go`) call `Base.Do`, `Base.HandleErrorResponse`, and `Base.RecordError`. They never open or close spans themselves. Importing `otel/codes` or `otel/trace` in a service client is a signal that it is doing work it should delegate to the base.

### `no-database-sql`

`pgx/v5` is the sole database driver. `database/sql` loses `pgx`-specific types (`pgtype.UUID`, `pgtype.Timestamptz`, JSONB arrays), bypasses `pgxpool` connection pooling, and cannot use `pgx` pipeline mode. Feature packages receive a `*storage.DB` (which wraps `pgxpool.Pool`) injected at startup.

### `no-raw-viper` and `no-raw-yaml`

All YAML loading goes through `config.Load[T]` or `config.MustLoadService[T]`. These loaders merge the base, environment and chart-rendered YAML layers, decode strictly (unknown keys fail fast), and enforce `yaml:"-"` secret field protection. Importing viper or yaml directly bypasses every one of those guarantees.

### `no-third-party-routers`

Routes use the internal `api.Mux` / `api.Controller` pattern. Third-party routers are invisible to the platform middleware chain, so requests routed through them are never instrumented with OTel spans or structured logs.

---

## Adding a new rule

**Tier 1 (call-site pattern):** Add a new `func ruleName(m dsl.Matcher)` to `rules/keelgate_rules.go`. Follow the existing doc-comment convention: state what is banned, and show a Bad/Good example. If the rule has legitimate exceptions, add a path-scoped entry to the `exclusions:` block in `.golangci.yml` rather than using an inline `//nolint` directive.

**Tier 2 (import ban):** Add a new named rule under `linters-settings.depguard.rules` in `.golangci.yml`. Use the `files:` key to scope exceptions. Add a comment block above the `depguard:` key following the existing `# Rule: name` documentation format.

Run `make check` to verify the rule compiles, fires correctly, and doesn't produce false positives against the existing codebase.
