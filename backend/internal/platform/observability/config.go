package observability

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
)

// SamplingRateString renders the configured sampling rate for passing to a
// container this process creates, so it samples at the same rate.
// Empty when unset, which leaves that image on its own per-environment default.
func SamplingRateString() string {
	if DefaultConfig.SamplingRate == nil {
		return ""
	}
	return strconv.FormatFloat(*DefaultConfig.SamplingRate, 'f', -1, 64)
}

// The enforcement proxy answers this name and port on every tenant network and
// forwards OTLP over gRPC to the collector. An agent container has no other
// route to it.
const (
	CollectorAlias = "telemetry"
	CollectorPort  = 4317
)

// CollectorURL is the collector agents export to, as the control network reaches
// it: the configured tenantOtlpEndpoint. It is nil when none is configured, or
// when the value is not an http or https URL. It is one shared setting, so the
// proxy route, the containers' environment and the policy bundle always agree.
func CollectorURL() *url.URL {
	u, err := url.Parse(DefaultConfig.TenantOTLPEndpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil
	}
	return u
}

// CollectorAuthority is the host:port an agent container's exporters call, which
// is the proxy's. Empty when no collector is configured. The policy bundle
// carries it so the policy can recognize telemetry export calls; see
// docs/adr/2026-09-18-telemetry-collector-platform-destination.md.
func CollectorAuthority() string {
	if CollectorURL() == nil {
		return ""
	}
	return net.JoinHostPort(CollectorAlias, strconv.Itoa(CollectorPort))
}

// TenantOTLPEnv is the exporter configuration of a session-manager container.
// Without a collector the endpoint is empty, which turns the export off.
func TenantOTLPEnv() []string {
	endpoint, protocol := "", ""
	if authority := CollectorAuthority(); authority != "" {
		endpoint, protocol = "http://"+authority, protocolGRPC
	}
	return []string{"OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint, "OTEL_EXPORTER_OTLP_PROTOCOL=" + protocol}
}

// OTLPEndpoint is this process's own OTEL_EXPORTER_OTLP_ENDPOINT. The
// session-manager passes it to the agent it runs.
func OTLPEndpoint() string { return os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") }

// OTLPProtocol is this process's own supported OTEL_EXPORTER_OTLP_PROTOCOL, or
// the specification default http/protobuf.
func OTLPProtocol() string {
	protocol, _ := otlpProtocol("OTEL_EXPORTER_OTLP_PROTOCOL")
	return protocol
}

// ObservabilityConfig holds the shared observability tunables that are identical
// across every service binary. Loaded from
// internal/platform/observability/config/base.yaml, its environment overlay and
// the rendered config file.
type ObservabilityConfig struct {
	// TenantOTLPEndpoint is the OTLP/gRPC URL of the collector agents export to; see CollectorURL.
	TenantOTLPEndpoint string `yaml:"tenantOtlpEndpoint"`

	// SamplingRate is the fraction of root spans to sample (0.0–1.0).
	SamplingRate *float64 `yaml:"samplingRate,omitempty"`

	// LogFormat controls log output style: "console" or "json".
	LogFormat string `yaml:"logFormat"`
}

// MetricExporters is the set of metric exporters a service runs.
type MetricExporters struct {
	OTLP       bool
	Prometheus bool
	Console    bool
}

// MetricExportersFromEnv reads OTEL_METRICS_EXPORTER. ignored lists the names
// the service does not run. The caller logs them.
func MetricExportersFromEnv() (exporters MetricExporters, ignored []string) {
	return parseMetricExporters(os.Getenv("OTEL_METRICS_EXPORTER"))
}

// parseMetricExporters reads an OTEL_METRICS_EXPORTER value as the
// OpenTelemetry SDK specification defines: a case-insensitive, comma-separated
// list of otlp, prometheus, console and none. Empty means otlp.
// An unrecognized name is ignored. A value with no recognized name is ignored as a whole and means otlp.
// none alone selects no exporter. Combined with other names it is ignored.
func parseMetricExporters(v string) (exporters MetricExporters, ignored []string) {
	if strings.TrimSpace(v) == "" {
		return MetricExporters{OTLP: true}, nil
	}
	names := strings.Split(v, ",")
	none := false
	for _, name := range names {
		name = strings.TrimSpace(name)
		switch strings.ToLower(name) {
		case "":
			// An empty entry, as from a trailing comma, names nothing.
		case "otlp":
			exporters.OTLP = true
		case "prometheus":
			exporters.Prometheus = true
		case "console":
			exporters.Console = true
		case "none":
			none = true
		default:
			ignored = append(ignored, name)
		}
	}
	switch {
	case exporters != MetricExporters{}:
		if none {
			ignored = append(ignored, "none")
		}
	case none:
		// none alone, or with only unrecognized names, selects no exporter.
	default:
		exporters.OTLP = true
	}
	return exporters, ignored
}

// DefaultConfig holds the shared observability configuration loaded at startup.
// Service binaries and the logging package read from this instead of
// re-declaring platform tunables in every service config.
var DefaultConfig = mustLoadConfig()

func mustLoadConfig() *ObservabilityConfig {
	cfg, err := config.LoadService[ObservabilityConfig]("internal/platform/observability", config.Environment())
	if err == nil {
		err = applyInstanceEnv(cfg, os.Getenv)
	}
	if err != nil {
		panic(fmt.Errorf("observability: load config: %w", err))
	}
	return cfg
}

// applyInstanceEnv reads the sampling rate keelgate-agents sets on the
// session-manager containers it creates, which have no rendered config file
// (docs/adr/2026-10-06-rendered-service-config-files.md).
func applyInstanceEnv(cfg *ObservabilityConfig, getenv func(string) string) error {
	if v := getenv("KEELGATE_SAMPLING_RATE"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("KEELGATE_SAMPLING_RATE %q is not a number: %w", v, err)
		}
		cfg.SamplingRate = &f
	}
	return nil
}
