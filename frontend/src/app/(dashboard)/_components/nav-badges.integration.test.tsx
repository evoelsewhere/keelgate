/**
 * Tests for the sidebar's live figures: what the run stats turn into, and the provider that reads
 * them from `/api/agents/runs/stats` once the session is known.
 */
import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { Text } from '@keelgate/hades';
import { renderWithProviders } from '@keelgate/test-utils';
import type { AgentRunStats } from '@keelgate/shared/api';
import { server } from '../../../test-utils/msw/server';
import { NavBadgesProvider, badgesFromRunStats, useNavBadges } from './nav-badges';

vi.mock('./permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./permissions-provider')>()),
  useSession: vi.fn().mockReturnValue({ scopes: [], user: null, loaded: true }),
}));

function stats(over: Partial<AgentRunStats> & { live?: number; byAgent?: Record<string, number> }) {
  const { live = 0, byAgent = {}, ...rest } = over;
  return {
    total: 0,
    triggered: 0,
    completed: 0,
    failed: 0,
    durations: {
      median_ms: 0,
      p95_ms: 0,
      p99_ms: 0,
      longest_ms: 0,
      capped: false,
      buckets: [],
      overflow: 0,
    },
    current: {
      total: live,
      by_state: {},
      live,
      live_by_agent_type: byAgent,
      longest_live_ms: 0,
    },
    ...rest,
  } satisfies AgentRunStats;
}

describe('badgesFromRunStats', () => {
  it('shows nothing when no run is running and none failed', () => {
    expect(badgesFromRunStats(stats({}))).toEqual({});
  });

  it('counts running runs, agents with a run in flight, and runs that failed lately', () => {
    expect(
      badgesFromRunStats(stats({ live: 3, byAgent: { a: 2, b: 1, c: 0 }, failed: 2 })),
    ).toEqual({
      'runs-running': { count: 3, tone: 'pending', label: '3 runs running' },
      'agents-running': { count: 2, tone: 'pending', label: '2 agents running' },
      'runs-attention': { count: 2, tone: 'error', label: '2 runs failed in the last 24 hours' },
    });
  });

  it('words one run in the singular', () => {
    const badges = badgesFromRunStats(stats({ live: 1, byAgent: { a: 1 }, failed: 1 }));
    expect(badges['runs-running']?.label).toBe('1 run running');
    expect(badges['agents-running']?.label).toBe('1 agent running');
    expect(badges['runs-attention']?.label).toBe('1 run failed in the last 24 hours');
  });
});

function Show() {
  const badges = useNavBadges();
  return <Text>{JSON.stringify(Object.keys(badges).sort())}</Text>;
}

describe('NavBadgesProvider', () => {
  it('reads the stats for the last 24 hours and provides the figures', async () => {
    let period: string | null = null;
    server.use(
      http.get('/api/agents/runs/stats', ({ request }) => {
        period = new URL(request.url).searchParams.get('period');
        return HttpResponse.json({ data: stats({ live: 2, byAgent: { a: 2 }, failed: 1 }) });
      }),
    );
    renderWithProviders(
      <NavBadgesProvider>
        <Show />
      </NavBadgesProvider>,
    );
    await waitFor(() =>
      expect(
        screen.getByText('["agents-running","runs-attention","runs-running"]'),
      ).toBeInTheDocument(),
    );
    expect(period).toBe('24h');
  });

  it('shows no figure when the read fails', async () => {
    let asked = false;
    server.use(
      http.get('/api/agents/runs/stats', () => {
        asked = true;
        return HttpResponse.json({ code: 'unavailable' }, { status: 502 });
      }),
    );
    renderWithProviders(
      <NavBadgesProvider>
        <Show />
      </NavBadgesProvider>,
    );
    await waitFor(() => expect(asked).toBe(true));
    expect(screen.getByText('[]')).toBeInTheDocument();
  });

  it('shows no figure when the viewer can read no runs', async () => {
    server.use(http.get('/api/agents/runs/stats', () => HttpResponse.json({ data: null })));
    renderWithProviders(
      <NavBadgesProvider>
        <Show />
      </NavBadgesProvider>,
    );
    await waitFor(() => expect(screen.getByText('[]')).toBeInTheDocument());
  });
});
