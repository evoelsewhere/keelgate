import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';
import { AnalyticsDashboard, type AnalyticsDashboardProps } from './analytics-dashboard';
import { analyticsResponse, emptyAnalytics } from '../gateway-mock-data';
import { stubViewport } from './viewport-stub';

// Rendering six charts is slow on a loaded machine.
vi.setConfig({ testTimeout: 30_000 });

// jsdom has no ResizeObserver, which the chart container measures with.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
  stubViewport(false);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function renderDashboard(props: Partial<AnalyticsDashboardProps> = {}) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <AnalyticsDashboard
        data={null}
        status="idle"
        error={null}
        days={7}
        granularity="daily"
        periodPrefKey="analytics.defaultPeriod"
        onSetDays={vi.fn()}
        onSetGranularity={vi.fn()}
        {...props}
      />
    </PreferencesProvider>,
  );
}

describe('AnalyticsDashboard', () => {
  it('shows one strip of figures and every chart for a period with traffic', () => {
    renderDashboard({ data: analyticsResponse('tenant', 7, 500), status: 'success' });
    const strip = document.querySelector('[data-slot="metric-strip"]') as HTMLElement;
    for (const label of ['Spend', 'Requests', 'Failed', 'Tokens', 'Latency']) {
      expect(within(strip).getByText(label)).toBeInTheDocument();
    }
    for (const chart of [
      'Spend per day',
      'Spend by model',
      'Tokens by model',
      'Tokens per day',
      'Requests per day',
      'Failed requests per day',
      'Response time',
    ]) {
      expect(screen.getByText(chart)).toBeInTheDocument();
    }
  });

  it('puts the figures of the old cards beside the chart they explain', () => {
    renderDashboard({ data: analyticsResponse('tenant', 7, 500), status: 'success' });
    for (const fact of ['Input', 'Output', 'Cache read', 'Cache write', '95th percentile']) {
      expect(screen.getAllByText(fact).length).toBeGreaterThan(0);
    }
  });

  it('names each series in its legend, and draws failed requests on their own', () => {
    renderDashboard({ data: analyticsResponse('tenant', 7, 500), status: 'success' });
    const legends = [...document.querySelectorAll('[data-slot="series-legend"]')].map(
      (el) => el.textContent,
    );
    expect(legends).toContain('InputOutputCache readCache write');
    expect(legends).toContain('p50p95p99');
    expect(legends.join()).not.toContain('Successful');
  });

  it('titles the charts by the size of their points', () => {
    renderDashboard({
      data: { ...analyticsResponse('tenant', 90, 500), granularity: 'monthly' },
      status: 'success',
      days: 90,
      granularity: 'monthly',
    });
    expect(screen.getByText('Spend per month')).toBeInTheDocument();
  });

  it('shows a loading shape while the first data loads', () => {
    renderDashboard({ status: 'loading' });
    expect(screen.getByRole('status', { name: 'Loading usage' })).toBeInTheDocument();
  });

  it('shows one empty state for a quiet period, no zero figure, and offers 90 days', async () => {
    const onSetDays = vi.fn();
    const user = userEvent.setup();
    renderDashboard({ data: emptyAnalytics('tenant', 7), status: 'success', onSetDays });
    expect(screen.getByText('No requests in the last 7 days')).toBeInTheDocument();
    expect(document.querySelector('[data-slot="metric-strip"]')).toBeNull();
    expect(screen.queryByText('Spend per day')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Show 90 days' }));
    expect(onSetDays).toHaveBeenCalledWith(90);
  });

  it('offers no longer period than the longest', () => {
    renderDashboard({ data: emptyAnalytics('tenant', 90), status: 'success', days: 90 });
    expect(screen.queryByRole('button', { name: 'Show 90 days' })).not.toBeInTheDocument();
  });

  it('says why the data did not load, and tries again', async () => {
    const onRetry = vi.fn();
    const user = userEvent.setup();
    renderDashboard({ status: 'error', error: 'Failed to reach inference gateway', onRetry });
    expect(screen.getByRole('alert')).toHaveTextContent('Usage did not load');
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to reach inference gateway');
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalled();
  });

  it.each([
    [7, []],
    [30, ['Daily', 'Weekly']],
    [90, ['Daily', 'Weekly', 'Monthly']],
  ] as const)('offers the point sizes that suit %i days', (days, sizes) => {
    renderDashboard({ data: emptyAnalytics('tenant', days), status: 'success', days });
    const group = screen.queryByRole('group', { name: 'Granularity' });
    expect(
      group === null
        ? []
        : within(group)
            .getAllByRole('button')
            .map((b) => b.textContent),
    ).toEqual(sizes);
  });

  it('marks the chosen period and point size as pressed', () => {
    renderDashboard({ data: emptyAnalytics('tenant', 30), status: 'success', days: 30 });
    expect(screen.getByRole('button', { name: '30d' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: '7d' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('button', { name: 'Daily' })).toHaveAttribute('aria-pressed', 'true');
  });
});
