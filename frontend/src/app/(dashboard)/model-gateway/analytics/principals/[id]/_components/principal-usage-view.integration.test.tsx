import type { ComponentProps } from 'react';
import { describe, it, expect } from 'vitest';
import { http, HttpResponse } from 'msw';
import userEvent from '@testing-library/user-event';
import { screen, waitFor } from '@testing-library/react';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../../../_preferences/preferences.schema';
import { PrincipalUsageView } from './principal-usage-view';
import type { AnalyticsResponse } from '../../../../_types';

/**
 * Integration tests for PrincipalUsageView — the admin drill-down page body
 * added for the "view usage" link on the Principals table.
 *
 * Renders the full tree (AnalyticsDashboard -> PeriodRow), so a
 * <PreferencesProvider> ancestor is required: PeriodRow calls usePreferences()
 * on every render, whichever control is used.
 */

function analyticsResponse(overrides: Partial<AnalyticsResponse> = {}): AnalyticsResponse {
  return {
    scope: 'tenant',
    period_days: 30,
    granularity: 'daily',
    time_zone: 'UTC',
    kpis: {
      total_requests: 10,
      total_tokens: 100,
      prompt_tokens: 60,
      completion_tokens: 40,
      cache_read_tokens: 0,
      cache_creation_tokens: 0,
      estimated_cost_usd: 0.5,
      avg_latency_ms: 100,
      p95_latency_ms: 200,
      p99_latency_ms: 300,
      error_rate: 0,
      cache_hit_rate: 0,
    },
    buckets: [],
    cost_by_model: [],
    tokens_by_model: [],
    ...overrides,
  };
}

function renderView(props: Partial<ComponentProps<typeof PrincipalUsageView>> = {}) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <PrincipalUsageView
        principalId="principal-1"
        displayName={null}
        email={null}
        initialData={null}
        initialError={null}
        notFound={false}
        {...props}
      />
    </PreferencesProvider>,
  );
}

describe('PrincipalUsageView — header', () => {
  const title = () => screen.getByRole('heading', { level: 1 }).textContent;

  it('names a person, with the email and the id as facts', () => {
    renderView({ displayName: 'Alice Admin', email: 'alice@example.com' });

    expect(title()).toBe('Alice Admin');
    expect(screen.getByText('User')).toBeInTheDocument();
    expect(screen.getByText('alice@example.com')).toBeInTheDocument();
    expect(screen.getByText('principal-1')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Copy/ })).toBeInTheDocument();
  });

  it('uses the email as the name when there is no display name', () => {
    renderView({ email: 'alice@example.com' });

    expect(title()).toBe('alice@example.com');
  });

  it('gives no type to an id that names neither a person nor an agent', () => {
    renderView();

    expect(title()).toBe('principal-1');
    expect(screen.queryByText('User')).not.toBeInTheDocument();
    expect(screen.queryByText('Agent')).not.toBeInTheDocument();
  });
});

describe('PrincipalUsageView — back link', () => {
  it('goes back to the Callers tab', () => {
    renderView();

    const link = screen.getByRole('link', { name: 'Callers' });
    expect(link).toHaveAttribute('href', '/model-gateway/analytics?tab=principals');
  });
});

describe('PrincipalUsageView — not found', () => {
  it('renders a not-found empty state instead of the dashboard when notFound is true', () => {
    renderView({ principalId: 'dev-user-2', notFound: true });

    expect(screen.getByText('Principal not found')).toBeInTheDocument();
    expect(screen.getByText(/dev-user-2/)).toBeInTheDocument();
    // The dashboard title never renders in the not-found state: the state's own title is the h1.
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Principal not found');
    expect(screen.getByRole('link', { name: 'Callers' })).toBeInTheDocument();
    // A second CTA back to Analytics is offered inside the empty state.
    expect(screen.getByRole('link', { name: 'Back to Analytics' })).toBeInTheDocument();
  });

  it('renders the dashboard, not the not-found state, when notFound is false even with no usage', () => {
    renderView({
      notFound: false,
      initialData: analyticsResponse({ kpis: { ...analyticsResponse().kpis, total_requests: 0 } }),
    });

    expect(screen.queryByText('Principal not found')).not.toBeInTheDocument();
  });
});

describe('PrincipalUsageView — period controls drive a live refetch', () => {
  it('loads and renders KPI data after switching granularity', async () => {
    let capturedUrl = '';
    server.use(
      http.get('/api/analytics/principals/:id', ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json(analyticsResponse({ granularity: 'weekly' }));
      }),
    );

    renderView();

    // No data yet — the strip is gated on `data` being non-null.
    expect(screen.queryByText('Spend')).not.toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Weekly' }));

    await waitFor(() => expect(screen.getByText('Spend')).toBeInTheDocument());

    const url = new URL(capturedUrl, 'http://localhost');
    expect(url.pathname).toBe('/api/analytics/principals/principal-1');
    // No initialData was provided, so days falls back to the 30-day default.
    expect(url.searchParams.get('days')).toBe('30');
    expect(url.searchParams.get('granularity')).toBe('weekly');
  });

  it('shows the error banner and preserves the previous view when the refetch fails', async () => {
    server.use(
      http.get('/api/analytics/principals/:id', () =>
        HttpResponse.json({ message: 'Principal not found' }, { status: 404 }),
      ),
    );

    // Month points are offered for 90 days only.
    renderView({ initialData: analyticsResponse({ period_days: 90, granularity: 'daily' }) });

    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Monthly' }));

    await waitFor(() => expect(screen.getByText('Principal not found')).toBeInTheDocument());

    // The KPI cards from the prior successful load are still shown alongside
    // the error banner — the hook does not clear `data` on a failed refetch.
    expect(screen.getByText('Spend')).toBeInTheDocument();
  });
});
