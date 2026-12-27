/** Integration tests for the dashboard: arranging it, what it may read, and failures. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import type { MockRequest } from '@keelgate/storybook/mock-api';
import { renderWithProviders, server } from '@keelgate/test-utils';
import {
  mockInsightsResponse,
  withoutBudgets,
} from '../../agents/_components/agents-insights-mock-data';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { NEWEST_SET } from '../_lib/widgets';
import { dashboardRoutes } from './dashboard-mock-data';
import { DashboardPage } from './dashboard-page';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

let requested: string[] = [];
let saved: Record<string, unknown>[] = [];
/** What the person has saved before; a save changes it. */
let stored: object | null = {};

beforeEach(() => {
  requested = [];
  saved = [];
  stored = {};
  server.use(
    ...Object.entries(dashboardRoutes())
      .filter(([route]) => route.startsWith('GET '))
      .map(([route, answer]) =>
        http.get(route.slice(4), ({ request }) => {
          const url = new URL(request.url);
          requested.push(url.pathname);
          const body =
            typeof answer === 'function'
              ? (answer as (r: MockRequest) => unknown)({ url, method: 'GET', body: undefined })
              : answer;
          return HttpResponse.json(body as object);
        }),
      ),
    http.get('/api/catalog/providers', () => HttpResponse.json({}, { status: 403 })),
    http.get('/api/policy/roles', () => HttpResponse.json({}, { status: 403 })),
    http.get('/api/preferences', () => HttpResponse.json(stored, { status: stored ? 200 : 502 })),
    http.put('/api/preferences', async ({ request }) => {
      saved.push((await request.json()) as Record<string, unknown>);
      return new HttpResponse(null, { status: 204 });
    }),
  );
});

const SCOPES = ['agents:read', 'triggers:read', 'events:read'];
const widgets = () =>
  screen
    .getAllByRole('region')
    .map((r) => r.getAttribute('aria-label'))
    .filter((name) => name !== 'Add widgets');
const customize = () => userEvent.click(screen.getByRole('button', { name: 'Customize' }));

describe('DashboardPage', () => {
  it('shows the default widgets with their data', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    expect(widgets()).toEqual([
      'At a glance',
      'Needs attention',
      'Running now',
      'Factories',
      'Runs over time',
      'Queue',
      'Spend over time',
      'Spend by agent',
      'Recent runs',
      'Run results',
      'Triggers',
      'Latest events',
    ]);
    expect(await screen.findByText('up 7%, 93% completed')).toBeInTheDocument();
    const attention = screen.getByRole('region', { name: 'Needs attention' });
    expect(await within(attention).findByText('nightly-sync paused itself')).toBeInTheDocument();
  });

  it('neither shows nor reads what the scopes do not cover', async () => {
    renderWithProviders(<DashboardPage />, { scopes: [] });
    await screen.findByText(/93% completed/);
    expect(widgets()).not.toContain('Latest events');
    await customize();
    expect(screen.queryByRole('button', { name: 'Add Latest events' })).toBeNull();
    expect(new Set(requested)).toEqual(
      new Set([
        '/api/agents/runs/stats',
        '/api/agents/runs',
        '/api/agents/runs/activity',
        '/api/agents/runs/queue',
      ]),
    );
  });

  it('saves a removed, an added and a moved widget once, on Save', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    await customize();
    await userEvent.click(screen.getByRole('button', { name: 'Remove Latest events' }));
    await userEvent.click(screen.getByRole('button', { name: 'Add My usage' }));
    const earlier = screen.getByRole('button', { name: 'Move Running now earlier' });
    await userEvent.click(earlier);
    expect(widgets().slice(0, 3)).toEqual(['At a glance', 'Running now', 'Needs attention']);
    expect(document.activeElement).toBe(
      screen.getByRole('button', { name: 'Move Running now earlier' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Make Running now full width' }));
    expect(saved).toEqual([]);

    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(saved).toHaveLength(1));
    const { dashboard } = saved[0] as { dashboard: { widgets: { id: string; size: string }[] } };
    expect(dashboard.widgets.slice(0, 3)).toEqual([
      { id: 'overview', size: 'full' },
      { id: 'live', size: 'full' },
      { id: 'attention', size: 'half' },
    ]);
    expect(dashboard.widgets.map((w) => w.id)).not.toContain('events');
    expect(dashboard.widgets.at(-1)).toEqual({ id: 'my-usage', size: 'half' });
  });

  it('brings back what was there on Cancel, and saves nothing', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    const before = widgets();
    await customize();
    await userEvent.click(screen.getByRole('button', { name: 'Remove Run results' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(widgets()).toEqual(before);
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(saved).toEqual([]);
  });

  it('says that an emptied dashboard is empty, and resets to the default', async () => {
    renderWithProviders(<DashboardPage />, { scopes: [] });
    await customize();
    for (const button of screen.getAllByRole('button', { name: /^Remove / }))
      await userEvent.click(button);
    expect(screen.getByText('Your dashboard is empty')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Reset to default' }));
    expect(widgets()).toHaveLength(7);
  });

  it('names what did not load, keeps the rest, and tries again', async () => {
    let fail = true;
    server.use(
      http.get('/api/agents/insights', () =>
        fail ? HttpResponse.json({}, { status: 502 }) : undefined,
      ),
    );
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    const spend = screen.getByRole('region', { name: 'Spend over time' });
    expect(await within(spend).findByText('Spend did not load')).toBeInTheDocument();
    const attention = screen.getByRole('region', { name: 'Needs attention' });
    expect(await within(attention).findByText('Did not load: budgets.')).toBeInTheDocument();
    expect(within(attention).getByText('nightly-sync paused itself')).toBeInTheDocument();
    fail = false;
    await userEvent.click(within(spend).getByRole('button', { name: 'Try again' }));
    expect(await within(spend).findByText(/previous 7 days/)).toBeInTheDocument();
  });

  it('keeps the figures when the comparison does not load', async () => {
    server.use(http.get('/api/agents/runs/activity', () => HttpResponse.json({}, { status: 502 })));
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    expect(await screen.findByText('93% completed')).toBeInTheDocument();
    const trend = screen.getByRole('region', { name: 'Runs over time' });
    expect(await within(trend).findByText('Runs over time did not load')).toBeInTheDocument();
  });

  it('says that the budgets did not load when the figures arrive without them', async () => {
    server.use(
      http.get('/api/agents/insights', () =>
        HttpResponse.json(withoutBudgets(mockInsightsResponse('7d'))),
      ),
    );
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    const attention = screen.getByRole('region', { name: 'Needs attention' });
    expect(await within(attention).findByText('Did not load: budgets.')).toBeInTheDocument();
  });

  it('remembers the period, and names the one a widget covers instead', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    await userEvent.click(screen.getByRole('button', { name: '30d' }));
    const triggers = screen.getByRole('region', { name: 'Triggers' });
    expect(within(triggers).getByText('last 7 days')).toBeInTheDocument();
    await waitFor(() => expect(saved).toEqual([{ dashboard: { period: '30d' } }]));
  });

  it('shows the arrangement for operators once it is chosen and saved', async () => {
    renderWithProviders(<DashboardPage />, { scopes: [...SCOPES, 'agents:environments:read'] });
    await customize();
    await userEvent.click(screen.getByRole('button', { name: 'Operations' }));
    expect(screen.getByRole('button', { name: 'Operations' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(widgets().slice(0, 5)).toEqual([
      'At a glance',
      'Queue',
      'Capacity',
      'Runs over time',
      'Why runs failed',
    ]);
    // The preset is saved by its name, so a widget it gains later shows by itself.
    await waitFor(() => expect(saved).toEqual([{ dashboard: { preset: 'operations' } }]));
  });

  it('can change a preset, which makes it the person’s own', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    await customize();
    await userEvent.click(screen.getByRole('button', { name: 'Operations' }));
    await userEvent.click(screen.getByRole('button', { name: 'Remove Queue' }));
    for (const name of ['Overview', 'Operations'])
      expect(screen.getByRole('button', { name })).toHaveAttribute('aria-pressed', 'false');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(saved).toHaveLength(1));
    const { dashboard } = saved[0] as {
      dashboard: { widgets: { id: string }[]; toldOf: number };
    };
    expect(dashboard.widgets.map((w) => w.id)).not.toContain('queue');
    expect(dashboard.toldOf).toBe(NEWEST_SET);
  });

  it('keeps an arrangement of before, and tells of the new widgets once', async () => {
    const own = [
      { id: 'recent', size: 'half' as const },
      { id: 'overview', size: 'full' as const },
    ];
    const preferences = {
      ...PREFERENCE_DEFAULTS,
      dashboard: { ...PREFERENCE_DEFAULTS.dashboard, widgets: own },
    };
    stored = { dashboard: { widgets: own } };
    renderWithProviders(<DashboardPage />, { scopes: SCOPES, preferences });
    expect(widgets()).toEqual(['Recent runs', 'At a glance']);
    const note = screen.getByRole('note');
    expect(note).toHaveTextContent('There are 7 new widgets, such as Runs over time');
    await userEvent.click(within(note).getByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByRole('note')).toBeNull();
    expect(widgets()).toEqual(['Recent runs', 'At a glance']);
    await waitFor(() =>
      expect(saved).toEqual([{ dashboard: { widgets: own, toldOf: NEWEST_SET } }]),
    );
  });

  it('lets nobody rearrange the defaults while the saved dashboard could not be read', async () => {
    stored = null;
    renderWithProviders(<DashboardPage />, { scopes: SCOPES, preferences: null });
    expect(screen.getByRole('button', { name: 'Customize' })).toBeDisabled();
    stored = { dashboard: { widgets: [{ id: 'recent', size: 'half' }] } };
    await waitFor(() => expect(widgets()).toEqual(['Recent runs']), { timeout: 4000 });
    expect(screen.getByRole('button', { name: 'Customize' })).toBeEnabled();
  });

  it('says nothing of new widgets to who keeps the default', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    await screen.findByText(/93% completed/);
    expect(screen.queryByRole('note')).toBeNull();
  });

  it('says that it is live, and how old its figures are', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    expect(await screen.findByText(/^Live, updated \d+ s ago$/)).toBeInTheDocument();
  });

  it('reads shared figures once for every widget that needs them', async () => {
    renderWithProviders(<DashboardPage />, { scopes: SCOPES });
    await screen.findByText(/93% completed/);
    expect(requested.filter((path) => path === '/api/agents/runs/activity')).toHaveLength(1);
  });
});
