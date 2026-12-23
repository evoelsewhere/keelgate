/** Integration tests for useIntegrationPeople: each view is one BFF request, served here by MSW. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { delay, http, HttpResponse } from 'msw';
import { server } from '@keelgate/test-utils';
import { MEMBERS_PAGE_SIZE, PEOPLE_PAGE_SIZES } from '../_types';
import { UNKNOWN_RETRIES, UNKNOWN_RETRY_MS, useIntegrationPeople } from './use-integration-people';

const TOTAL = MEMBERS_PAGE_SIZE + 10;

/** Serves `TOTAL` members in pages and records each requested page. */
function serveMembers() {
  const pages: number[] = [];
  server.use(
    http.get('/api/integrations/:name/members', ({ request }) => {
      const page = Number(new URL(request.url).searchParams.get('page'));
      pages.push(page);
      const from = (page - 1) * MEMBERS_PAGE_SIZE;
      const count = Math.min(MEMBERS_PAGE_SIZE, TOTAL - from);
      const members = Array.from({ length: count }, (_, i) => ({
        id: `usr_${from + i}`,
        email: `person${from + i}@example.org`,
        display_name: `Person ${from + i}`,
        method: null,
      }));
      return HttpResponse.json({
        data: { members, total: TOTAL, linked: 3, page, limit: MEMBERS_PAGE_SIZE },
      });
    }),
  );
  return pages;
}

describe('useIntegrationPeople', () => {
  it('reads the first page, then one more page when asked', async () => {
    const pages = serveMembers();
    const { result } = renderHook(() => useIntegrationPeople('github-example-org'));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.members).toHaveLength(MEMBERS_PAGE_SIZE);
    expect(result.current.counts).toEqual({ linked: 3, everyone: TOTAL });
    expect(result.current.hasMore).toBe(true);

    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.members).toHaveLength(TOTAL));
    expect(result.current.hasMore).toBe(false);
    expect(pages).toEqual([1, 2]);
  });

  it('keeps the rows it has when the next page fails', async () => {
    serveMembers();
    const { result } = renderHook(() => useIntegrationPeople('github-example-org'));
    await waitFor(() => expect(result.current.loading).toBe(false));

    server.use(
      http.get('/api/integrations/:name/members', () => new HttpResponse(null, { status: 500 })),
    );
    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.loadingMore).toBe(false));

    expect(result.current.members).toHaveLength(MEMBERS_PAGE_SIZE);
    expect(result.current.error).toBeNull();
    expect(result.current.hasMore).toBe(true);
  });

  it('drops a next page that answers after the search changed', async () => {
    server.use(
      http.get('/api/integrations/:name/members', async ({ request }) => {
        const query = new URL(request.url).searchParams;
        if (query.get('page') === '2') await delay(400);
        const members = [
          {
            id: `usr_${query.toString()}`,
            email: 'a@example.org',
            display_name: 'A',
            method: null,
          },
        ];
        // A search has one match. Everyone is more than one page.
        const total = query.get('search') ? 1 : TOTAL;
        return HttpResponse.json({
          data: { members, total, linked: 3, page: 1, limit: MEMBERS_PAGE_SIZE },
        });
      }),
    );
    const { result } = renderHook(() => useIntegrationPeople('github-example-org'));
    await waitFor(() => expect(result.current.loading).toBe(false));

    act(() => {
      result.current.loadMore();
      result.current.setSearch('dana');
    });
    await waitFor(() =>
      expect(result.current.members.map((m) => m.id)).toEqual(['usr_page=1&search=dana']),
    );
    await new Promise((resolve) => setTimeout(resolve, 500));

    expect(result.current.members.map((m) => m.id)).toEqual(['usr_page=1&search=dana']);
    expect(result.current.loadingMore).toBe(false);
  });

  it('drops a next page that answers after the filter changed and changed back', async () => {
    const pages = serveMembers();
    const { result } = renderHook(() => useIntegrationPeople('github-example-org'));
    await waitFor(() => expect(result.current.loading).toBe(false));
    server.use(
      http.get('/api/integrations/:name/members', async ({ request }) => {
        if (new URL(request.url).searchParams.get('page') === '2') await delay(400);
        return undefined;
      }),
    );

    act(() => {
      result.current.loadMore();
      result.current.setFilter('linked');
    });
    await waitFor(() => expect(result.current.filter).toBe('linked'));
    act(() => result.current.setFilter(''));
    await waitFor(() => expect(result.current.loading).toBe(false));
    await new Promise((resolve) => setTimeout(resolve, 500));

    expect(pages).toContain(2);
    expect(result.current.members).toHaveLength(MEMBERS_PAGE_SIZE);
  });

  /** Answers 404 to the first `misses` reads, then one empty page. */
  function serveUnknown(misses: number) {
    const asked = { count: 0 };
    server.use(
      http.get('/api/integrations/:name/members', () => {
        asked.count += 1;
        if (asked.count <= misses) return new HttpResponse(null, { status: 404 });
        return HttpResponse.json({
          data: { members: [], total: 0, linked: 0, page: 1, limit: MEMBERS_PAGE_SIZE },
        });
      }),
    );
    return asked;
  }

  const passRetries = async () => {
    for (let i = 0; i <= UNKNOWN_RETRIES; i += 1) {
      await act(() => vi.advanceTimersByTimeAsync(UNKNOWN_RETRY_MS));
    }
  };

  afterEach(() => {
    vi.useRealTimers();
  });

  it('asks again while identity does not know a new integration', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const asked = serveUnknown(2);
    const { result } = renderHook(() => useIntegrationPeople('slack-new'));
    await passRetries();
    await vi.waitFor(() => expect(result.current.loading).toBe(false));

    expect(result.current.error).toBeNull();
    expect(asked.count).toBe(3);
  });

  it('ends in the error for an integration that is not there', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const asked = serveUnknown(Infinity);
    const { result } = renderHook(() => useIntegrationPeople('gone'));
    for (let i = 0; i <= UNKNOWN_RETRIES; i += 1) {
      await vi.waitFor(() => expect(asked.count).toBe(i + 1));
      await act(() => vi.advanceTimersByTimeAsync(UNKNOWN_RETRY_MS));
    }
    await vi.waitFor(() => expect(result.current.error?.status).toBe(404));

    await passRetries();
    expect(asked.count).toBe(UNKNOWN_RETRIES + 1);
  });

  it('offers only page sizes that divide one read', () => {
    expect(PEOPLE_PAGE_SIZES.every((size) => MEMBERS_PAGE_SIZE % size === 0)).toBe(true);
  });
});
