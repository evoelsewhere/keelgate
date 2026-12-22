# Observability configuration

Every keelgate service writes logs to stdout and can export traces and metrics over OTLP. Two places configure it: a YAML module for the settings all services share, and the standard OpenTelemetry environment variables for the collector. [Monitor keelgate](../guides/monitor-keelgate.md) shows how to set them on the Compose bundle.

## Shared settings

The `internal/platform/observability` module holds them. It loads `config/base.yaml`, then `config/{APP_ENV}.yaml`, then the file the bundle renders to `/etc/keelgate/config/internal/platform/observability.yaml`. In the bundle, edit `config/internal.platform.observability.yaml`.

- **`samplingRate`:** the fraction of root spans to sample, from 0.0 to 1.0. It is 0.1 in `production.yaml` and 0 in `local.yaml`. A rate of 0 samples no traces.
- **`logFormat`:** `console` or `json`. It is `json` in `production.yaml` and `console` in `local.yaml`. The bundle sets `json`.
- **`tenantOtlpEndpoint`:** the collector that agent containers export to, as an `http://` or `https://` URL that serves OTLP over gRPC. It is empty by default, and agents then export nothing. See [Agent telemetry](#agent-telemetry).

```yaml
logFormat: json
samplingRate: 0.5
```

The Compose bundle runs with `APP_ENV=production`. Set `KEELGATE_APP_ENV` in `.env` to change it. Recreate the services after a change with `docker compose up -d --force-recreate`.

## Service identity

Service name and version come from each binary's own config:

```yaml
# backend/cmd/<binary>/config/base.yaml
app:
  version: "0.1.0"           # → service.version resource attribute
observability:
  serviceName: keelgate-identity # → service.name resource attribute
```

`APP_ENV` sets the `deployment.environment.name` resource attribute. It is `local` or `production`, and defaults to `production` when unset. `service.instance.id` is a random UUID that changes at every start. `OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES` override these values, as the OpenTelemetry SDK specification defines.

## The collector

The OTLP exporters read the standard variables. A signal exports over OTLP only when it has an endpoint.

| Variable | Sets |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | The collector for traces and metrics |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | The collector for one signal |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` or `http/protobuf`. The default is `http/protobuf`. An unsupported protocol is logged and ignored. |
| `OTEL_EXPORTER_OTLP_TRACES_PROTOCOL`, `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL` | The protocol for one signal |
| `OTEL_METRICS_EXPORTER` | `otlp`, `prometheus`, `console`, `none`, or a comma-separated list. The default is `otlp`. An unknown name is logged and ignored. |

An `https://` endpoint uses TLS and an `http://` endpoint is plaintext.

With `prometheus` in the list, the service serves its metrics on `metrics.port`, 9464 by default, at `/metrics`.

## Agent telemetry

With `tenantOtlpEndpoint` set, each session-manager exports its traces and metrics, and Claude Code its traces, metrics and logs. Agent containers have no route out of their network, so they send to `telemetry:4317`, which is the enforcement proxy. The proxy forwards the export to the collector over gRPC, without the agent's token.

Policy lets every agent of every tenant make OTLP export calls to that address, and no other call. The collector cannot tell which agent sent an export, so treat its content as the agent's own claim. See the [collector decision](../adr/2026-09-18-telemetry-collector-platform-destination.md).

## Where traces go

The trace exporter is chosen at startup, in this order:

1.  **OTLP**, when an endpoint is set, in any `APP_ENV`.
2.  **stdout**, when `APP_ENV` is `local` and no endpoint is set. Spans are pretty-printed. Set a `samplingRate` above 0 to see any.
3.  **None**, otherwise. Spans are created and not exported, and log lines still carry `trace_id` and `span_id`.

## Choose a sampling rate

- **`1.0`** records every run. Use it while you investigate a problem.
- **`0.1`** is the production default.
- **`0.01`** suits very high traffic.

A run that was not sampled has no `trace_id`.

## Check the settings

```powershell
docker compose exec identity sh -c 'env | grep OTEL_'
docker compose logs identity
```

The first command shows the `OTEL_*` variables the service has. A warning in the startup logs names any telemetry setting it ignored.

## Troubleshooting

### No traces appear

1.  Is `OTEL_EXPORTER_OTLP_ENDPOINT` set on the service?
2.  Can the service reach the collector? A collector container must be on the `keelgate-control` network.
3.  Is `samplingRate` above 0? At 0.1, nine of ten runs have no trace.

### TLS or protocol errors

1.  For a collector that serves plaintext, use an `http://` endpoint.
2.  Check that the port matches the protocol: usually 4317 for `grpc` and 4318 for `http/protobuf`.
3.  Verify that the collector's certificate is valid for its name.

### High overhead

Lower `samplingRate`.

## Related documentation

- [Tracing implementation](../contributing/tracing.md)
- [Logging implementation](../contributing/logging.md)
- [OpenTelemetry environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/)
