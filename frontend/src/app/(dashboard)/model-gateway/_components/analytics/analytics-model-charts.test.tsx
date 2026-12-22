import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { AnalyticsCostByModelChart } from './analytics-cost-by-model-chart';
import { AnalyticsTokensByModelChart } from './analytics-tokens-by-model-chart';
import { stubViewport } from './viewport-stub';

// Rendering six charts is slow on a loaded machine.
vi.setConfig({ testTimeout: 30_000 });

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
  stubViewport(true);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const costs = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ model_id: `model-${i}`, estimated_cost_usd: 100 - i }));

describe('AnalyticsCostByModelChart', () => {
  it('lists models by spend, largest first, each with its cost and share', () => {
    render(
      <AnalyticsCostByModelChart
        costByModel={[
          { model_id: 'small', estimated_cost_usd: 10 },
          { model_id: 'large', estimated_cost_usd: 30 },
        ]}
      />,
    );
    const rows = screen.getAllByRole('progressbar');
    expect(rows.map((r) => r.getAttribute('aria-label'))).toEqual(['large spend', 'small spend']);
    expect(screen.getByText('$30.00')).toBeInTheDocument();
    expect(screen.getByText('75%')).toBeInTheDocument();
    expect(screen.getByText('25%')).toBeInTheDocument();
  });

  it('sums the models past the eighth row as Other, so no spend is left out', () => {
    render(<AnalyticsCostByModelChart costByModel={costs(10)} />);
    expect(screen.getAllByRole('progressbar')).toHaveLength(8);
    expect(screen.getByText('Other')).toBeInTheDocument();
    // models 7, 8 and 9 cost 93 + 92 + 91
    expect(screen.getByText('$276.00')).toBeInTheDocument();
  });

  it('says so when there is nothing to show', () => {
    render(<AnalyticsCostByModelChart costByModel={[]} />);
    expect(screen.getByText('No data for this period')).toBeInTheDocument();
  });
});

describe('AnalyticsTokensByModelChart', () => {
  const rows = (models: string[]) =>
    models.flatMap((model_id, i) => [
      { date: '2026-12-01', model_id, total_tokens: 1000 - i * 10 },
      { date: '2026-12-02', model_id, total_tokens: 900 - i * 10 },
    ]);

  it('names the top four models in the legend', () => {
    render(<AnalyticsTokensByModelChart tokensByModel={rows(['a', 'b', 'c', 'd'])} />);
    for (const name of ['a', 'b', 'c', 'd']) expect(screen.getByText(name)).toBeInTheDocument();
    expect(screen.queryByText(/^Other/)).not.toBeInTheDocument();
  });

  it('names the rest of the models as one Other series', () => {
    render(<AnalyticsTokensByModelChart tokensByModel={rows(['a', 'b', 'c', 'd', 'e', 'f'])} />);
    expect(screen.getByText('Other (2 models)')).toBeInTheDocument();
    expect(screen.queryByText('e')).not.toBeInTheDocument();
  });
});
