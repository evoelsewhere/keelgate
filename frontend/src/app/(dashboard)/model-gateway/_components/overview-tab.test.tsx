import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { OverviewTab, type OverviewData } from './overview-tab';
import { analyticsResponse } from './gateway-mock-data';
import { MODEL_ROWS, RECENT_USAGE } from './model-mock-data';
import { stubViewport } from './set-viewport';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));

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

const DAY_MS = 86_400_000;
const daysAgo = (n: number) => new Date(Date.now() - n * DAY_MS).toISOString().slice(0, 10);

interface Traffic {
  requests: number;
  failed: number;
}

/**
 * Thirty UTC days of traffic. The last seven complete days carry `week`, the days before them 100
 * requests and 2 failed, and today, which is not over, 10. The week call's figures are its own.
 */
function data(week: Traffic, since = 29): OverviewData {
  const base = analyticsResponse('tenant', 30, 100);
  const bucket = base.buckets[0]!;
  const days = Array.from({ length: since + 1 }, (_, i) => since - i).map((back) => {
    const { requests, failed } =
      back === 0 ? { requests: 10, failed: 0 } : back <= 7 ? week : { requests: 100, failed: 2 };
    return { ...bucket, date: daysAgo(back), requests, failed_requests: failed };
  });
  return {
    timeZone: 'UTC',
    month: { buckets: days, costByModel: base.cost_by_model },
    week: {
      buckets: days.slice(-7),
      kpis: {
        ...base.kpis,
        total_requests: week.requests * 7,
        error_rate: week.requests > 0 ? week.failed / week.requests : 0,
        estimated_cost_usd: 42,
        total_tokens: 7_000_000,
        avg_latency_ms: 1100,
        cache_hit_rate: 0.58,
      },
    },
  };
}

const view = (overview: OverviewData | null) =>
  render(<OverviewTab models={MODEL_ROWS} data={overview} recentRecords={RECENT_USAGE} />);

const strip = () => document.querySelector('[data-slot="metric-strip"]') as HTMLElement;

describe('OverviewTab figures', () => {
  it('takes every figure from the seven-day call', () => {
    view(data({ requests: 150, failed: 3 }));
    for (const text of ['1.1K', '2.0%', '1.1s', '$42.00', '7.00M', '58% from cache', 'average']) {
      expect(within(strip()).getByText(text)).toBeInTheDocument();
    }
  });

  it('compares the last seven complete days with the seven before, today left out', () => {
    view(data({ requests: 150, failed: 3 }));
    // Requests moved. Three failed in 150 is the rate of two in 100, and the spend is the same.
    expect(within(strip()).getByText('up 50.0% on the week before')).toBeInTheDocument();
    expect(within(strip()).getAllByText('no change on the week before')).toHaveLength(2);
  });

  it('gives the change of the error rate in points', () => {
    view(data({ requests: 100, failed: 1 }));
    expect(within(strip()).getByText('down 1.0 points on the week before')).toBeInTheDocument();
  });

  it('compares nothing for a tenant with fewer than fourteen days of data', () => {
    view(data({ requests: 150, failed: 3 }, 5));
    expect(within(strip()).queryByText(/week before/)).not.toBeInTheDocument();
  });

  it('draws requests and errors in two charts, each with its own title', () => {
    view(data({ requests: 100, failed: 2 }));
    expect(screen.getByText('Requests per day, last 14 days')).toBeInTheDocument();
    expect(screen.getByText('Errors per day, last 14 days')).toBeInTheDocument();
  });

  it('says why the gateway is degraded', () => {
    view(data({ requests: 100, failed: 12 }));
    expect(screen.getByText('Degraded: 12% of requests failed')).toBeInTheDocument();
  });

  it('shows one empty state for a quiet week, no zero figures and no status', () => {
    view(data({ requests: 0, failed: 0 }));
    expect(screen.getByText('No requests in the last 7 days')).toBeInTheDocument();
    expect(strip()).toBeNull();
    expect(screen.queryByText('Operational')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open Analytics' })).toBeInTheDocument();
  });

  it('keeps the week, without the change, when the month did not load', () => {
    view({ ...data({ requests: 150, failed: 3 }), month: null });
    expect(within(strip()).getByText('1.1K')).toBeInTheDocument();
    expect(within(strip()).queryByText(/week before/)).not.toBeInTheDocument();
    expect(screen.getByText('Requests per day, last 7 days')).toBeInTheDocument();
    expect(screen.getByText('Not available')).toBeInTheDocument();
  });

  it('counts the last 7 days, and says what it cannot, when the week did not load', () => {
    view({ ...data({ requests: 150, failed: 3 }), week: null });
    // Today's 10 and six days of 150.
    expect(within(strip()).getByText('910')).toBeInTheDocument();
    expect(within(strip()).getByText('Not available')).toBeInTheDocument();
    expect(within(strip()).queryByText(/from cache/)).not.toBeInTheDocument();
  });

  it('says the usage did not load, and offers to try again', () => {
    view(null);
    expect(screen.getByRole('alert')).toHaveTextContent('Usage did not load');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    expect(screen.queryByText('Operational')).not.toBeInTheDocument();
  });
});

describe('OverviewTab recent requests', () => {
  it('dates a request that is not from today', () => {
    const at = new Date(Date.now() - 2 * DAY_MS);
    const old = { ...RECENT_USAGE[0]!, created_at: at.toISOString() };
    render(
      <OverviewTab models={[]} data={data({ requests: 150, failed: 3 })} recentRecords={[old]} />,
    );
    const day = at.toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
    expect(
      screen.getByText(new RegExp(`^${day}.*, \\d\\d:\\d\\d:\\d\\d [AP]M$`)),
    ).toBeInTheDocument();
  });
});

describe('OverviewTab models', () => {
  it('counts the available models and names the unavailable ones', () => {
    const models = [1, 2, 3, 4, 5].map((i) => ({
      ...MODEL_ROWS[0]!,
      id: `m${i}`,
      name: `model-${i}`,
      status: i === 1 ? ('available' as const) : ('unavailable' as const),
    }));
    render(<OverviewTab models={models} data={null} recentRecords={[]} />);
    expect(screen.getByText('1 of 5 models available')).toBeInTheDocument();
    expect(
      screen.getByText('Unavailable: model-2, model-3, model-4 and 1 more'),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'View models' })).toBeInTheDocument();
  });
});
