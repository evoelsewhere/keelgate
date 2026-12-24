import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ResourceStore } from './resource-store';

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
    store.refresh();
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
    store.refresh();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
