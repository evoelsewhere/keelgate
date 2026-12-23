# Monitor keelgate

Every keelgate service writes structured logs and OpenTelemetry traces and metrics. The console shows what runs, models and triggers are doing. keelgate does not ship dashboards or alerts. You send its telemetry to the observability stack you already run, and build alerts there.

Run the commands in this guide from the folder that holds `compose.yaml`.

## Keep events

keelgate deletes events older than the retention of their tenant, at the hourly sweep. A tenant sets its own with [`events.retentionDays`](tenants.md). For the others, a platform admin saves the [platform setting](white-labelling.md#change-it-in-the-console) `event_retention_days`, 1 to 3650 and 30 without one. `retention.defaultDays` in `config/cmd.keelgate-events.yaml` of the bundle wins over it. A shorter time deletes events at the next sweep, and they cannot be restored.

## Export traces and metrics

The services export over OTLP when they have an endpoint. Set it in a `compose.override.yaml` next to `compose.yaml`. Compose reads that file by itself.

```yaml
x-telemetry: &telemetry
  environment:
    OTEL_EXPORTER_OTLP_ENDPOINT: http://otel-collector:4317
    OTEL_EXPORTER_OTLP_PROTOCOL: grpc

services:
  identity: *telemetry
  policy-service: *telemetry
  inference-gateway: *telemetry
  egress-gateway: *telemetry
  tool-gateway: *telemetry
  tool-gateway-publisher: *telemetry
  skills-service: *telemetry
  agents: *telemetry
  triggers: *telemetry
  events: *telemetry
  mcp: *telemetry
  slack-mcp: *telemetry
```

```powershell
docker compose up -d --wait
```

- **`OTEL_EXPORTER_OTLP_ENDPOINT`:** the collector, with `http://` for plaintext and `https://` for TLS. For a collector in a container, put it on the `keelgate-control` network and use its name.
- **`OTEL_EXPORTER_OTLP_PROTOCOL`:** `grpc`, usually port 4317, or `http/protobuf`, usually port 4318.

Set the share of traces to keep in `config/internal.platform.observability.yaml` of the bundle, from 0 to 1. The default is 0.1:

```yaml
samplingRate: 0.5
```

[Telemetry configuration](../reference/telemetry.md) lists every setting.

A run is one trace, from the request or trigger fire that started it through every call to a gateway. The run resource returns its `trace_id`. It is null when the run was not sampled. See [one trace per agent run](../adr/2026-10-31-one-trace-per-run.md).

### Export telemetry from agents

The calls an agent makes appear in the trace through the gateways that served them. To add the agent's own spans, metrics and logs, set the collector in `config/internal.platform.observability.yaml` of the bundle:

```yaml
tenantOtlpEndpoint: http://otel-collector:4317
```

It must serve OTLP over gRPC. Then recreate the services:

```powershell
docker compose up -d --force-recreate --wait
```

The enforcement proxy carries the export, because agent containers have no route out. Sandboxes export nothing. [Agent telemetry](../reference/telemetry.md#agent-telemetry) describes what policy allows.

### Link to your trace viewer

Set `KEELGATE_TRACE_URL_TEMPLATE` on the `frontend` service to a URL with `{trace_id}` where the trace ID goes. The console then links to the trace. Without it no link shows.

```yaml
services:
  frontend:
    environment:
      KEELGATE_TRACE_URL_TEMPLATE: https://grafana.example.com/explore?trace={trace_id}
```

## Scrape metrics

Services push metrics over OTLP by default. To have each one serve Prometheus metrics on port 9464 at `/metrics`, add this to the `environment` block above:

```yaml
OTEL_METRICS_EXPORTER: prometheus,otlp
```

Run Prometheus on the `keelgate-control` network and use the service names as targets, such as `identity:9464`. The port is not published on the host.

| Metric | What it measures |
| --- | --- |
| `keelgate_<service>_http_requests_total` | Requests to each service, by route, method and status |
| `keelgate_<service>_http_request_duration_seconds` | Request latency for each service, by route |
| `keelgate_agents_runs_total` | Runs that reached a terminal state, by state and by whether a person or a trigger started them |
| `keelgate_agents_run_duration_seconds` | Time from run creation to its terminal state |
| `keelgate_agents_runtime_memory_budget_bytes` | The most memory agent and sandbox containers may hold together |
| `keelgate_agents_runtime_memory_reserved_bytes` | The memory limits of the containers that run now, added up |
| `keelgate_agents_runtime_instances` | Containers by kind: `pool`, `agent` or `sandbox` |
| `keelgate_agents_wake_bound_duration_seconds` | Time a run of a released agent waits for its new container |
| `keelgate_agents_wake_first_model_event_duration_seconds` | Time from the start of that wait to the run's first model event |
| `keelgate_proxy_denied_total` | Requests of agents that the enforcement proxy refused, by reason |
| `keelgate_triggers_queue_depth` | Trigger deliveries waiting and claimed |
| `keelgate_triggers_queue_oldest_unclaimed_age_seconds` | How long the oldest waiting delivery has waited |
| `keelgate_triggers_auto_pauses_total` | Triggers paused after repeated failures |
| `keelgate_triggers_events_chain_fail_open_total` | Agent events that reached the event triggers without their run's chain, because keelgate-agents refused the read |
| `keelgate_triggers_sender_resolutions_total` | Lookups of the person behind an integration's delivery, by provider and result. The result `failed` counts lookups identity did not answer |
| `keelgate_inference_gateway_tokens_total` | Tokens of persisted inference usage, by provider model and token type |
| `keelgate_inference_gateway_cost_usd_total` | Estimated cost in USD of persisted inference usage, by provider model |
| `keelgate_redis_available` | Whether each service can reach Redis |

Policy decisions are in the logs, traces and the console.

## Read the logs

```powershell
docker compose logs -f agents
```

keelgate logs JSON to stdout. A line logged inside a traced request carries the trace's `trace_id`. These messages are worth searching or alerting on:

| Message | Means |
| --- | --- |
| `egress denied by policy` | A request through a connection was refused by policy |
| `scope enforcement: denied` | A request was refused for a missing scope |
| `tools/call denied` | An MCP tool call was refused |
| `reaped stale runs` | Runs nothing else would end were closed: silent while active for 15 minutes, never queued for 30 minutes, or idle for more than 24 hours and 30 minutes |
| `async provisioning failed` | An agent's identity or access could not be set up |

## Check health

```powershell
docker compose ps
```

Every service with a health check should be `healthy`. `migrate` and `render-config` run once and exit with code 0.

Agent and sandbox containers are not Compose services. `keelgate-agents` starts them and labels them:

```powershell
docker ps --filter label=keelgate.managed=true --format 'table {{.Names}}\t{{.Status}}\t{{.Label "keelgate.tenant"}}\t{{.Label "keelgate.kind"}}'
```

- A name that starts with `kg-i-` is a container that runs agents. Each tenant keeps some that no agent uses yet, two by default.
- `sandbox-<run>` is the sandbox of one run.

The state of what a platform team declares is in the output of [`keelgate apply`](declarative-resources.md#read-the-result). These also show their state in the console:

| Resource | Where |
| --- | --- |
| `InferenceProvider` | **Catalog**, **Providers**, or `GET /v1/catalog/providers` |
| `Integration`, `Connection`, `MCPServer` | **Integrations** |
| `SandboxImage` | The image step of **Environments**, or `GET /api/v1/sandbox-images` |

## When runs stay pending

A run waits as `pending` until its agent has a container with room. After 180 seconds without one it fails. The setting is `agents.scheduling.startBudgetSecs` in `config/cmd.keelgate-agents.yaml` of the bundle.

A start that fails for a reason a retry could cure, such as a container that does not answer, is tried again after a wait that doubles from 1 second to 60 seconds. After 10 failures the run fails with `start_failed`, and its message says which step failed. Waiting for memory or for the agent's concurrency total does not count. A session may take 5 minutes to start.

Check these in order:

1.  Memory. Compare `keelgate_agents_runtime_memory_reserved_bytes` with the budget. Raise `KEELGATE_HOST_MEMORY_BUDGET` in `.env` when the host has memory to spare, or stop other runs.
2.  The engine. `docker compose logs agents` shows its errors, such as an image that cannot be pulled.

See [Deploying keelgate](deployment.md) for the settings of the host.

## Watch runs

A run that stops early records why. `budget_exhausted` is its own state. Errors such as `sandbox_lost`, `loop_detected`, `subprocess_exit` or `run_stalled` appear in the run's events on its page, or through `GET /api/v1/runs/{id}/events`. A `sandbox_lost` message names the cause when the sandbox did not start. keelgate closes an active run that records no events for 15 minutes as `run_stalled` and ends its session, and a pending run after 30 minutes. A run whose tool still reports progress, or whose subagents or background tasks still run, is not silent: it stays `active` until that work ends or you stop the run. When an agent's container stops unexpectedly, its active runs fail with `subprocess_exit` and its idle runs complete, usually within 20 seconds. When an agent is deleted, its open runs fail with `agent_deleted` and its idle runs complete.

In the console, **Model Gateway** shows requests, spend, latency and error rates, with a log of every model call. **Triggers** shows each delivery and its outcome over the last 24 hours, the last 7 days or all history. **Policy** → **Evaluate** explains why a principal can or cannot reach something.
