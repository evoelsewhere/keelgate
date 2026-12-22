import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import type { AgentRunStats, RunWithAttribution } from '@keelgate/shared/api';

const api = vi.hoisted(() => ({ fetchRunCounts: vi.fn() }));
vi.mock('../_services/runs-api', () => api);
const session = vi.hoisted(() => ({ loaded: true }));
vi.mock('../../_components/permissions-provider', () => ({ useSession: () => session }));

import { useRunCounts } from './use-run-counts';

const stats = (total: number) => ({ current: { total } }) as AgentRunStats;
const run = (state: RunWithAttribution['state']) => ({ id: 'run-1', state }) as RunWithAttribution;
const feed = (runs: RunWithAttribution[] = [], live: string[] = [], freshCount = 0) => ({
  runs,
  liveIds: new Set(live),
  freshCount,
});

const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers();
  session.loaded = true;
  api.fetchRunCounts.mockReset();
  api.fetchRunCounts.mockResolvedValue(stats(1));
});
afterEach(() => vi.useRealTimers());

describe('useRunCounts', () => {
  it('waits for the session, then reads the counts', async () => {
    session.loaded = false;
    const { result, rerender } = renderHook(() => useRunCounts(feed()));
    await settle();
    expect(api.fetchRunCounts).not.toHaveBeenCalled();
    expect(result.current.status).toBe('loading');
    session.loaded = true;
    rerender();
    await settle();
    expect(result.current).toEqual({ status: 'ready', stats: stats(1) });
  });

  it('reports counts it cannot read, and keeps the last ones when a later read fails', async () => {
    api.fetchRunCounts.mockResolvedValueOnce(null);
    const { result } = renderHook(() => useRunCounts(feed()));
    await settle();
    expect(result.current).toEqual({ status: 'unavailable', stats: null });
    await settle(30_000);
    expect(result.current.status).toBe('ready');
    api.fetchRunCounts.mockResolvedValue(null);
    await settle(30_000);
    expect(result.current).toEqual({ status: 'ready', stats: stats(1) });
  });

  it('reads again two seconds after a listed run changes state', async () => {
    const { rerender } = renderHook((props) => useRunCounts(props), {
      initialProps: feed([run('active')]),
    });
    await settle();
    expect(api.fetchRunCounts).toHaveBeenCalledTimes(1);
    rerender(feed([run('idle')]));
    await settle(1_900);
    expect(api.fetchRunCounts).toHaveBeenCalledTimes(1);
    await settle(100);
    expect(api.fetchRunCounts).toHaveBeenCalledTimes(2);
  });

  it.each([
    ['a run is created', feed([run('active')], ['run-2'])],
    ['a new run waits off the page', feed([run('active')], [], 1)],
  ])('reads again when %s', async (_name, next) => {
    const { rerender } = renderHook((props) => useRunCounts(props), {
      initialProps: feed([run('active')]),
    });
    await settle();
    rerender(next);
    await settle(2_000);
    expect(api.fetchRunCounts).toHaveBeenCalledTimes(2);
  });

  it('does not read again when a page of other runs is shown', async () => {
    const { rerender } = renderHook((props) => useRunCounts(props), {
      initialProps: feed([run('active')]),
    });
    await settle();
    rerender(feed([{ ...run('failed'), id: 'run-9' }]));
    await settle(5_000);
    expect(api.fetchRunCounts).toHaveBeenCalledTimes(1);
  });
});
