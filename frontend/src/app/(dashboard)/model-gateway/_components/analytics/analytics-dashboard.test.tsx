import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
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
  it('shows the headline figures and every chart for a period with traffic', () => {
    renderDashboard({
      title: 'Analytics',
      description: 'What the tenant spent.',
      data: analyticsResponse('tenant', 7, 500),
      status: 'success',
    });
    expect(screen.getByRole('heading', { name: 'Analytics' })).toBeInTheDocument();
    for (const card of ['Cost', 'Requests', 'Tokens', 'Latency']) {
      expect(screen.getByText(card)).toBeInTheDocument();
    }
    for (const chart of [
      'Spend over time',
      'Token usage over time',
      'Requests over time',
      'Token usage by model',
      'Cost by model',
      'Latency distribution',
    ]) {
      expect(screen.getByText(chart)).toBeInTheDocument();
    }
  });

  it('leaves the heading to the page when it is given no title', () => {
    renderDashboard({ data: analyticsResponse('tenant', 7, 500), status: 'success' });
    expect(screen.queryByRole('heading', { level: 1 })).not.toBeInTheDocument();
  });

  it('names each series in its legend', () => {
    renderDashboard({ data: analyticsResponse('tenant', 7, 500), status: 'success' });
    const legends = [...document.querySelectorAll('[data-slot="series-legend"]')].map(
      (el) => el.textContent,
    );
    expect(legends).toContain('PromptCompletionCache readCache write');
    expect(legends).toContain('TotalSuccessfulFailed');
    expect(legends).toContain('P50P95P99');
  });

  it('shows a loading shape while the first data loads', () => {
    renderDashboard({ status: 'loading' });
    expect(screen.getByRole('status', { name: 'Loading usage' })).toBeInTheDocument();
  });

  it('says there was no traffic instead of drawing zeroed figures', () => {
    renderDashboard({ data: emptyAnalytics('tenant', 7), status: 'success' });
    expect(screen.getByText('No inference activity yet for this period')).toBeInTheDocument();
    expect(screen.queryByText('Spend over time')).not.toBeInTheDocument();
    expect(screen.queryByText('Cache hit rate')).not.toBeInTheDocument();
  });

  it('announces why the data could not be loaded', () => {
    renderDashboard({ status: 'error', error: 'Failed to reach inference gateway' });
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to reach inference gateway');
  });

  it('marks the chosen period and granularity as pressed', () => {
    renderDashboard({ data: emptyAnalytics('tenant', 7), status: 'success', days: 30 });
    expect(screen.getByRole('button', { name: '30d' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: '7d' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('button', { name: 'Daily' })).toHaveAttribute('aria-pressed', 'true');
  });
});
