package agents

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/metric"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// RegisterRuntimeMetrics exports the host memory budget, the memory the runtime's containers hold against it, and the
// number of instances by kind (docs/adr/2026-12-15-docker-runtime.md, Monitoring). The gauges read the engine and the
// registry when the exporter collects them.
func (p *RuntimeProvisioner) RegisterRuntimeMetrics(meter metric.Meter) error {
	budget, err := meter.Int64ObservableGauge("keelgate.agents.runtime.memory.budget",
		metric.WithDescription("The most memory, as the sum of container hard limits, the runtime may hold"), metric.WithUnit("By"))
	if err != nil {
		return fmt.Errorf("create runtime memory budget gauge: %w", err)
	}
	reserved, err := meter.Int64ObservableGauge("keelgate.agents.runtime.memory.reserved",
		metric.WithDescription("The sum of the hard limits of the runtime's containers"), metric.WithUnit("By"))
	if err != nil {
		return fmt.Errorf("create runtime memory reserved gauge: %w", err)
	}
	instances, err := meter.Int64ObservableGauge("keelgate.agents.runtime.instances",
		metric.WithDescription("Runtime instances by kind"), metric.WithUnit("{instance}"))
	if err != nil {
		return fmt.Errorf("create runtime instances gauge: %w", err)
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		used, limit, memErr := p.driver.MemoryInUse(ctx)
		if memErr != nil {
			return memErr
		}
		o.ObserveInt64(budget, limit)
		o.ObserveInt64(reserved, used)
		counts, countErr := p.driver.Counts(ctx)
		if countErr != nil {
			return countErr
		}
		for kind, n := range counts {
			o.ObserveInt64(instances, int64(n), metric.WithAttributes(observability.RuntimeInstanceKindKey.String(string(kind))))
		}
		return nil
	}, budget, reserved, instances)
	if err != nil {
		return fmt.Errorf("register runtime metrics: %w", err)
	}
	return nil
}
