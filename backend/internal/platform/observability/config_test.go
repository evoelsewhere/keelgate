package observability

import (
	"slices"
	"testing"
)

// Agents reach the collector under the proxy's name, whatever its own address is.
// A value that is not an http or https URL configures none.
func TestCollector(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://own:4317")
	saved := *DefaultConfig
	t.Cleanup(func() { *DefaultConfig = saved })

	on := []string{"OTEL_EXPORTER_OTLP_ENDPOINT=http://telemetry:4317", "OTEL_EXPORTER_OTLP_PROTOCOL=grpc"}
	off := []string{"OTEL_EXPORTER_OTLP_ENDPOINT=", "OTEL_EXPORTER_OTLP_PROTOCOL="}
	for endpoint, host := range map[string]string{
		"http://collector:4317":         "collector:4317",
		"https://otel.example.org:4317": "otel.example.org:4317",
		"collector:4317":                "",
		"grpc://collector:4317":         "",
		"http://":                       "",
		"":                              "",
	} {
		DefaultConfig.TenantOTLPEndpoint = endpoint
		u, authority, env := CollectorURL(), CollectorAuthority(), TenantOTLPEnv()
		if host == "" {
			if u != nil || authority != "" || !slices.Equal(env, off) {
				t.Errorf("%q: url %v, authority %q, env %v; want none", endpoint, u, authority, env)
			}
			continue
		}
		if u == nil || u.Host != host || authority != "telemetry:4317" || !slices.Equal(env, on) {
			t.Errorf("%q: url %v, authority %q, env %v", endpoint, u, authority, env)
		}
	}
}

func TestApplyGoSetEnv(t *testing.T) {
	cfg := &ObservabilityConfig{}
	if err := applyInstanceEnv(cfg, func(k string) string { return map[string]string{"KEELGATE_SAMPLING_RATE": "0.25"}[k] }); err != nil {
		t.Fatalf("applyInstanceEnv() error: %v", err)
	}
	if cfg.SamplingRate == nil || *cfg.SamplingRate != 0.25 {
		t.Errorf("sampling %v, want 0.25", cfg.SamplingRate)
	}

	bad := map[string]string{"KEELGATE_SAMPLING_RATE": "most"}
	if err := applyInstanceEnv(&ObservabilityConfig{}, func(k string) string { return bad[k] }); err == nil {
		t.Error("a malformed KEELGATE_SAMPLING_RATE must fail")
	}
}

func TestParseMetricExporters(t *testing.T) {
	tests := []struct {
		value       string
		want        MetricExporters
		wantIgnored []string
	}{
		{value: "", want: MetricExporters{OTLP: true}},
		{value: "  ", want: MetricExporters{OTLP: true}},
		{value: "otlp", want: MetricExporters{OTLP: true}},
		{value: "OTLP", want: MetricExporters{OTLP: true}},
		{value: "prometheus", want: MetricExporters{Prometheus: true}},
		{value: "Console", want: MetricExporters{Console: true}},
		{value: "none", want: MetricExporters{}},
		{value: "NONE", want: MetricExporters{}},
		{value: "prometheus,otlp", want: MetricExporters{OTLP: true, Prometheus: true}},
		{value: " otlp , Prometheus ", want: MetricExporters{OTLP: true, Prometheus: true}},
		{value: "none,otlp", want: MetricExporters{OTLP: true}, wantIgnored: []string{"none"}},
		{value: "none,statsd", want: MetricExporters{}, wantIgnored: []string{"statsd"}},
		{value: "statsd", want: MetricExporters{OTLP: true}, wantIgnored: []string{"statsd"}},
		{value: "prometheus, statsd", want: MetricExporters{Prometheus: true}, wantIgnored: []string{"statsd"}},
		{value: "otlp,", want: MetricExporters{OTLP: true}},
	}
	for _, tt := range tests {
		got, ignored := parseMetricExporters(tt.value)
		if got != tt.want || !slices.Equal(ignored, tt.wantIgnored) {
			t.Errorf("parseMetricExporters(%q) = %+v, ignored %q; want %+v, ignored %q", tt.value, got, ignored, tt.want, tt.wantIgnored)
		}
	}
}

// MetricExportersFromEnv reads OTEL_METRICS_EXPORTER and reports the names it ignores.
func TestMetricExportersFromEnv(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "")
	if got, ignored := MetricExportersFromEnv(); got != (MetricExporters{OTLP: true}) || ignored != nil {
		t.Errorf("unset = %+v, ignored %q; want otlp", got, ignored)
	}
	t.Setenv("OTEL_METRICS_EXPORTER", "Prometheus")
	if got, _ := MetricExportersFromEnv(); got != (MetricExporters{Prometheus: true}) {
		t.Errorf("Prometheus = %+v", got)
	}
	t.Setenv("OTEL_METRICS_EXPORTER", "statsd")
	if got, ignored := MetricExportersFromEnv(); got != (MetricExporters{OTLP: true}) || len(ignored) != 1 {
		t.Errorf("statsd = %+v, ignored %q; want otlp and statsd ignored", got, ignored)
	}
}

// The protocol passed to the agent follows the process's own, with the specification default.
func TestOTLPProtocol(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", " GRPC ")
	if got := OTLPProtocol(); got != "grpc" {
		t.Errorf("own protocol = %q, want grpc", got)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "")
	if got := OTLPProtocol(); got != "http/protobuf" {
		t.Errorf("unset protocol = %q, want the default http/protobuf", got)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/json")
	if got := OTLPProtocol(); got != "http/protobuf" {
		t.Errorf("unsupported protocol = %q, want the default http/protobuf", got)
	}
}
