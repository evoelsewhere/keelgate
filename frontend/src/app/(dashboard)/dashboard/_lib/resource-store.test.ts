import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MAX_READS, REFRESH_MS, ResourceStore, SLOW_REFRESH_MS } from './resource-store';

const fetchMock = vi.fn();
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal('fetch', fetchMock);
});
afterEach(() => vi.unstubAllGlobals());

describe('ResourceStore', () => {
  it('sends one request for a URL that two widgets need', async () => {
    fetchMock.mockImplementation(async () => json({ n: 1 }));
    const store = new ResourceStore();
    const listener = vi.fn();
    store.subscribe('/a', listener);
    store.subscribe('/a', vi.fn());
    expect(store.get('/a')).toEqual({ status: 'loading' });
    await settle();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(listener).toHaveBeenCalled();
    expect(store.get('/a')).toEqual({ status: 'ready', data: { n: 1 } });
  });

  it('keeps what it read when a repeat fails', async () => {
    fetchMock.mockResolvedValueOnce(json({ n: 1 })).mockResolvedValueOnce(json({}, 502));
    const store = new ResourceStore();
    store.subscribe('/a', vi.fn());
    await settle();
    store.refresh(Date.now() + REFRESH_MS);
    await settle();
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(store.get('/a')).toEqual({ status: 'ready', data: { n: 1 } });
  });

  it('says that a read failed, and reads again on request', async () => {
    fetchMock.mockRejectedValueOnce(new Error('down')).mockResolvedValueOnce(json({ n: 2 }));
    const store = new ResourceStore();
    store.subscribe('/a', vi.fn());
    await settle();
    expect(store.get('/a')).toEqual({ status: 'failed', code: 0 });
    store.retry('/a');
    expect(store.get('/a')).toEqual({ status: 'loading' });
    await settle();
    expect(store.get('/a')).toEqual({ status: 'ready', data: { n: 2 } });
  });

  it('does not repeat a read that no shown widget needs', async () => {
    fetchMock.mockImplementation(async () => json({}));
    const store = new ResourceStore();
    const leave = store.subscribe('/a', vi.fn());
    await settle();
    leave();
    store.refresh(Date.now() + REFRESH_MS);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('reads figures over months less often than those of now', async () => {
    fetchMock.mockImplementation(async () => json({}));
    const store = new ResourceStore();
    store.subscribe('/live?period=24h', vi.fn());
    store.subscribe('/history?period=30d', vi.fn());
    await settle();
    const later = async (ms: number) => {
      fetchMock.mockClear();
      store.refresh(Date.now() + ms);
      await settle();
      return fetchMock.mock.calls.map(([url]) => url as string);
    };
    expect(await later(REFRESH_MS / 2)).toEqual([]);
    expect(await later(REFRESH_MS)).toEqual(['/live?period=24h']);
    expect(await later(SLOW_REFRESH_MS)).toEqual(['/live?period=24h', '/history?period=30d']);
  });

  it('sends no more than a few requests at once', async () => {
    const answers: (() => void)[] = [];
    fetchMock.mockImplementation(
      () => new Promise((resolve) => answers.push(() => resolve(json({})))),
    );
    const store = new ResourceStore();
    for (let i = 0; i < MAX_READS + 2; i++) store.subscribe(`/r${i}`, vi.fn());
    await settle();
    expect(fetchMock).toHaveBeenCalledTimes(MAX_READS);
    answers[0]!();
    await settle();
    expect(fetchMock).toHaveBeenCalledTimes(MAX_READS + 1);
    for (const answer of answers.slice(1)) answer();
    await settle();
    expect(fetchMock).toHaveBeenCalledTimes(MAX_READS + 2);
  });

  it('says how old the oldest figure is, and when one cannot be read again', async () => {
    fetchMock.mockImplementation(async (url: string) =>
      url === '/refused' ? json({}, 403) : json({}),
    );
    const store = new ResourceStore();
    const watcher = vi.fn();
    store.watch(watcher);
    expect(store.freshness()).toEqual({ readAt: null, failing: false });
    store.subscribe('/a', vi.fn());
    store.subscribe('/refused', vi.fn());
    await settle();
    const first = store.freshness();
    expect(first.readAt).toBeGreaterThan(0);
    // A figure the person has no right to is no failure of the page.
    expect(first.failing).toBe(false);
    expect(watcher).toHaveBeenCalled();
    expect(store.freshness()).toBe(first);

    fetchMock.mockImplementation(async () => json({}, 502));
    store.refresh(Date.now() + REFRESH_MS);
    await settle();
    expect(store.freshness()).toEqual({ readAt: first.readAt, failing: true });
  });
});
