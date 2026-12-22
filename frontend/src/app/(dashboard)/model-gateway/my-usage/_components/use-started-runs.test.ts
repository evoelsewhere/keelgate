import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useStartedRuns } from './use-started-runs';

afterEach(() => vi.unstubAllGlobals());

function serve(body: unknown, ok = true) {
  const fetchMock = vi.fn().mockResolvedValue({ ok, statusText: 'x', json: async () => body });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('useStartedRuns', () => {
  it('counts the runs the Runs page lists as mine in the period', async () => {
    const fetchMock = serve({ data: [{}, {}, {}], next_cursor: null });
    const { result } = renderHook(() => useStartedRuns(30));
    await waitFor(() => expect(result.current).toBe('3'));
    const url = new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://localhost');
    expect(url.pathname).toBe('/api/agents/runs');
    expect(url.searchParams.get('mine')).toBe('true');
    expect(url.searchParams.get('created_after')).not.toBeNull();
  });

  it('says there are more than it counted', async () => {
    serve({ data: Array.from({ length: 200 }, () => ({})), next_cursor: 'c' });
    const { result } = renderHook(() => useStartedRuns(7));
    await waitFor(() => expect(result.current).toBe('200+'));
  });

  it('says the figure is unavailable when the runs could not be read', async () => {
    serve({}, false);
    const { result } = renderHook(() => useStartedRuns(7));
    await waitFor(() => expect(result.current).toBe('Unavailable'));
  });
});
