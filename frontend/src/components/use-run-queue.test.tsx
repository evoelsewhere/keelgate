import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { useRunQueue } from './use-run-queue';

const answer = (ids: string[]) =>
  Response.json({ data: ids.map((run_id) => ({ run_id, reason: 'turn' })) });
const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

describe('useRunQueue', () => {
  const fetchMock = vi.fn();
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('fetch', fetchMock);
    fetchMock.mockReset();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('asks for nothing while no run is queued', async () => {
    renderHook(() => useRunQueue([]));
    await settle(20_000);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('reads again every five seconds, and stops when the run starts', async () => {
    fetchMock.mockImplementation(async () => answer(['a']));
    const { result, rerender } = renderHook(({ ids }) => useRunQueue(ids), {
      initialProps: { ids: ['a'] },
    });
    await settle();
    expect(result.current.queue.get('a')?.reason).toBe('turn');
    expect(fetchMock).toHaveBeenCalledWith('/api/agents/runs/queue?run_id=a', {
      cache: 'no-store',
    });
    await settle(5_000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    rerender({ ids: [] });
    expect(result.current.queue.size).toBe(0);
    await settle(10_000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('reads at once when it is told to, and keeps the newest answer', async () => {
    let first = (_: Response) => {};
    fetchMock.mockReturnValueOnce(new Promise<Response>((resolve) => (first = resolve)));
    fetchMock.mockImplementation(async () => answer(['a']));
    const { result } = renderHook(() => useRunQueue(['a']));
    act(() => result.current.reload());
    await settle();
    expect(result.current.queue.size).toBe(1);
    first(answer([]));
    await settle();
    expect(result.current.queue.size).toBe(1);
  });

  it('shows no old reason after a read that failed', async () => {
    fetchMock.mockImplementationOnce(async () => answer(['a']));
    fetchMock.mockImplementation(async () => new Response(null, { status: 502 }));
    const { result } = renderHook(() => useRunQueue(['a']));
    await settle();
    expect(result.current.queue.size).toBe(1);
    await settle(5_000);
    expect(result.current.queue.size).toBe(0);
  });
});
