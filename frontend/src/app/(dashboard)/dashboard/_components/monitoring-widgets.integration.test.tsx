/** Integration tests for the monitoring widgets: what each says, where it leads, and its states. */
import type { ReactElement } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { ModelHealth, PlatformHealth, RunActivity, TriggerList } from '@keelgate/shared/api';
import { runFilterParams, runFiltersFromUrl } from '../../runs/_types';
import { ResourceProvider } from '../_hooks/use-resource';
import {
  mockActivity,
  mockCapacity,
  mockEnvironments,
  mockFailures,
  mockInsightsStub,
  mockModelHealth,
  mockPlatformHealth,
  mockQueue,
} from './monitoring-mock-data';
import { TriggersWidget } from './platform-widgets';
import {
  AgentHealthWidget,
  FailuresWidget,
  QueueWidget,
  RunTrendWidget,
} from './monitoring-run-widgets';
import {
  CapacityWidget,
  ModelFailuresWidget,
  ModelHealthWidget,
  SandboxesWidget,
  ServicesWidget,
} from './monitoring-platform-widgets';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

const answer = (path: string, data: unknown, rest = {}) =>
  server.use(http.get(path, () => HttpResponse.json({ data, ...rest } as object)));
const refuse = (path: string, status: number) =>
  server.use(http.get(path, () => HttpResponse.json({}, { status })));
const show = (widget: ReactElement, scopes?: string[]) =>
  renderWithProviders(<ResourceProvider>{widget}</ResourceProvider>, {
    ...(scopes && { scopes }),
  });

const ACTIVITY = '/api/agents/runs/activity';
const HEALTH = '/api/analytics/model-health';

describe('RunTrendWidget', () => {
  it('leads to the failed runs of the period, and as a table to the runs of each day', async () => {
    const data = mockActivity('7d');
    answer(ACTIVITY, data);
    show(<RunTrendWidget period="7d" />);
    expect(await screen.findByText('138')).toBeInTheDocument();
    expect(screen.getByText('ended, up 8% on the previous 7 days')).toBeInTheDocument();
    const params = (link: HTMLElement) =>
      new URL(link.getAttribute('href')!, 'http://x').searchParams;
    const failed = params(screen.getByRole('link', { name: 'Failed 9' }));
    expect([failed.get('quick'), failed.get('ended_after')]).toEqual([
      'failed',
      data.buckets[0]!.start,
    ]);
    // Each link opens the runs that its figure counts, and no others.
    const states = (link: HTMLElement) =>
      runFilterParams(runFiltersFromUrl(params(link))).get('state');
    expect(states(screen.getByRole('link', { name: 'Failed 9' }))).toBe('failed');
    expect(params(screen.getByRole('link', { name: 'Stopped at budget 3' })).get('error')).toBe(
      'budget_exhausted',
    );

    await userEvent.click(screen.getByRole('button', { name: 'Show table' }));
    const rows = screen.getAllByRole('row').slice(1);
    expect(rows).toHaveLength(data.buckets.length);
    const day = within(rows[5]!);
    expect(
      day
        .getAllByRole('cell')
        .slice(1)
        .map((c) => c.textContent),
    ).toEqual(['27', '5', '1']);
    const link = params(day.getByRole('link'));
    expect([link.get('ended_after'), link.get('ended_before')]).toEqual([
      data.buckets[5]!.start,
      data.buckets[5]!.end,
    ]);
    expect(states(day.getByRole('link'))).toBe('completed,failed,budget_exhausted');
  });

  it('says that nothing ended, and does not draw zeros', async () => {
    const none = { completed: 0, failed: 0, budget_exhausted: 0 };
    answer(ACTIVITY, { ...mockActivity('7d'), ...none } satisfies RunActivity);
    show(<RunTrendWidget period="7d" />);
    expect(await screen.findByText('No run ended in this period')).toBeInTheDocument();
  });
});

describe('TriggersWidget', () => {
  const listed = (deliveries: number, [started, failed, other]: [number, number, number]) => ({
    triggers: [
      {
        id: 'trg_1',
        name: 'pr-review',
        kind: 'webhook',
        enabled: true,
        stats: {
          last_fired_at: null,
          deliveries: started + failed + other,
          started,
          failed,
          status_counts: {},
          buckets: [{ start: '2026-12-20T00:00:00Z', started, failed, other }],
        },
      },
    ],
    // The figures of the organization: also of repeats, of events nothing listens for and of
    // triggers that are gone.
    stats: {
      deliveries,
      started: started + 6,
      failed: failed + 2,
      dispatch_p50_ms: null,
      dispatch_p95_ms: null,
    } satisfies TriggerList['stats'],
  });

  it('says how the deliveries above the chart and the outcomes in it are counted', async () => {
    answer('/api/triggers', listed(40, [3, 0, 2]));
    show(<TriggersWidget period="24h" />);
    expect(await screen.findByText(/^40 deliveries received\. The chart counts/)).toBeVisible();
    // The outcomes stand in the legend alone, so no other figure can disagree with it.
    expect(screen.getByText('Started 3')).toBeInTheDocument();
    expect(screen.queryByText(/9 started/)).toBeNull();
  });

  it('explains nothing where the two are the same', async () => {
    answer('/api/triggers', listed(5, [3, 0, 2]));
    show(<TriggersWidget period="24h" />);
    expect(await screen.findByText('5 deliveries received')).toBeInTheDocument();
  });

  it('says that no delivery reached a trigger', async () => {
    answer('/api/triggers', listed(1, [0, 0, 0]));
    show(<TriggersWidget period="24h" />);
    expect(
      await screen.findByText('1 delivery received, none reached a trigger below'),
    ).toBeInTheDocument();
  });
});

describe('FailuresWidget', () => {
  it('names each reason with its agents and leads to those runs', async () => {
    const data = mockFailures('7d');
    answer('/api/agents/runs/failures', data);
    show(<FailuresWidget period="7d" />);
    const link = await screen.findByRole('link', { name: 'Ran out of memory' });
    const params = new URL(link.getAttribute('href')!, 'http://x').searchParams;
    expect(Object.fromEntries(params)).toEqual({
      error: 'out_of_memory',
      ended_after: new Date(data.from).toISOString(),
      ended_before: new Date(data.to).toISOString(),
    });
    expect(screen.getByText('Coder 2, Security Reviewer 1')).toBeInTheDocument();
    expect(screen.getByText('No known reason was recorded')).toBeInTheDocument();
  });

  it('says when only the newest failures were read', async () => {
    answer('/api/agents/runs/failures', { ...mockFailures('90d'), total: 2000, capped: true });
    show(<FailuresWidget period="90d" />);
    expect(
      await screen.findByText('runs did not complete, the newest of this period'),
    ).toBeInTheDocument();
  });
});

describe('QueueWidget', () => {
  it('says how many wait, for how long and for what', async () => {
    answer('/api/agents/runs/queue', mockQueue(), { total: 5 });
    show(<QueueWidget />);
    expect(await screen.findByText('runs wait, the longest for 14m')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Waiting for memory: needs 5.6 GB, 1.5 GB are free. Coder and other work on this host hold the rest.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '3 runs wait for memory' })).toHaveAttribute(
      'href',
      '/runs?quick=active',
    );
    expect(
      screen.getByRole('link', { name: '1 run of Coder waits for its limit' }),
    ).toHaveAttribute('href', '/agents/coder/runs/queued-limit');
  });

  it('is calm when nothing waits', async () => {
    answer('/api/agents/runs/queue', [], { total: 0 });
    show(<QueueWidget />);
    expect(await screen.findByText('No run waits')).toBeInTheDocument();
  });
});

describe('AgentHealthWidget', () => {
  const spend = () =>
    server.use(http.get('/api/agents/insights', () => HttpResponse.json(mockInsightsStub())));

  it('leads to each agent and leaves out the spend a person may not read', async () => {
    answer(ACTIVITY, mockActivity('7d'));
    show(<AgentHealthWidget period="7d" size="half" />, []);
    expect(await screen.findByRole('link', { name: 'Triage Bot' })).toHaveAttribute(
      'href',
      '/agents/triage-bot',
    );
    expect(screen.getByText('70% of 20 completed, 95% in 6m')).toBeInTheDocument();
    expect(screen.queryByText(/\$/)).toBeNull();
  });

  it('adds the spend of each agent', async () => {
    answer(ACTIVITY, mockActivity('7d'));
    spend();
    show(<AgentHealthWidget period="7d" size="half" />, ['agents:usage:read']);
    expect(await screen.findByText('91% of 53 completed, 95% in 29m, $12.50')).toBeInTheDocument();
  });
});

describe('CapacityWidget', () => {
  it('says what is free and who holds the rest, for who cannot see the bar', async () => {
    answer('/api/runtime-capacity', mockCapacity());
    show(<CapacityWidget />);
    expect(await screen.findByText('1.5 GB free')).toBeInTheDocument();
    expect(
      screen.getByRole('img', {
        name: 'Memory: Agents 3.5 GB, Sandboxes 7 GB, Other work 2 GB, free 1.5 GB',
      }),
    ).toBeInTheDocument();
  });

  it('gives no figures before the host was read', async () => {
    answer('/api/runtime-capacity', {
      ...mockCapacity(),
      known: false,
      read_at: undefined,
      free_bytes: 0,
    });
    show(<CapacityWidget />);
    expect(
      await screen.findByText('The figures of the host were not read yet'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/free/)).toBeNull();
  });
});

describe('ModelHealthWidget and ModelFailuresWidget', () => {
  it('compares each figure with the previous period, and lists the worst models', async () => {
    answer(HEALTH, mockModelHealth('7d'));
    show(<ModelHealthWidget period="7d" size="full" />);
    expect(await screen.findByText('was 1.2%')).toBeInTheDocument();
    expect(screen.getByText('26 of 210 failed, 12%, 95% within 11.4s')).toBeInTheDocument();
    expect(
      screen.getByRole('group', { name: /^95% answered within over the/ }),
    ).toBeInTheDocument();
  });

  it('has no figure where none was measured', async () => {
    const quiet = { requests: 0, failed: 0, p95_latency_ms: null, cache_hit_rate: null };
    answer(HEALTH, {
      ...mockModelHealth('7d'),
      cache_hit_rate: null,
      previous: quiet,
    } satisfies ModelHealth);
    show(<ModelHealthWidget period="7d" size="full" />);
    expect(await screen.findByText('–')).toBeInTheDocument();
    expect(screen.getAllByText('no figure before')).toHaveLength(4);
  });

  it('leads from a kind of failure to its requests', async () => {
    answer(HEALTH, mockModelHealth('7d'));
    show(<ModelFailuresWidget period="7d" />);
    expect(await screen.findByRole('link', { name: 'Timed out' })).toHaveAttribute(
      'href',
      '/model-gateway/logs?status=timeout',
    );
  });
});

describe('SandboxesWidget', () => {
  it('puts what ran out of memory first', async () => {
    answer('/api/agents/environments', mockEnvironments());
    show(<SandboxesWidget />);
    expect(await screen.findByText('3 of 28 runs ran out of memory')).toBeInTheDocument();
    expect(screen.getByText('The setup script failed for 2 agents')).toBeInTheDocument();
    expect(screen.getAllByRole('progressbar').map((b) => b.getAttribute('aria-label'))).toEqual([
      'Highest memory use of Monorepo against its limit',
      'Highest memory use of Data jobs against its limit',
      'Highest memory use of Web app against its limit',
    ]);
    expect(screen.queryByText('Fresh one')).toBeNull();
  });
});

describe('ServicesWidget', () => {
  it('says how each part answers, and never that one is down', async () => {
    answer('/api/platform-health', mockPlatformHealth());
    show(<ServicesWidget />);
    expect(await screen.findByText('9 of 11')).toBeInTheDocument();
    expect(screen.getByText('no answer')).toBeInTheDocument();
    expect(screen.queryByText(/down/)).toBeNull();
    expect(
      screen.getByText('14 events wait to be recorded, the oldest for 2 min'),
    ).toBeInTheDocument();
  });

  it('does not say that no event waits when that was not read', async () => {
    answer('/api/platform-health', {
      ...mockPlatformHealth(),
      event_relay: null,
    } satisfies PlatformHealth);
    show(<ServicesWidget />);
    expect(
      await screen.findByText('The events on their way to the log could not be read'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/No event waits/)).toBeNull();
  });

  it('tells another organization why it sees nothing, and offers no retry', async () => {
    refuse('/api/platform-health', 403);
    show(<ServicesWidget />);
    expect(
      await screen.findByText('Only the organization that manages the platform sees its services'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  });

  it('offers to try again when the answer did not come', async () => {
    refuse('/api/platform-health', 502);
    show(<ServicesWidget />);
    expect(await screen.findByText('The services did not load')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});
