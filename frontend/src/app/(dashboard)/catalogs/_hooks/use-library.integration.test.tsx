/**
 * Integration tests for useLibrary: each change of a filter writes the address and sends one BFF
 * request, served here by MSW.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { delay, http, HttpResponse } from 'msw';
import { server } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { answerLibraryRequest, storyLibrary } from '../_components/library-story-fixtures';
import { EMPTY_LIBRARY, WHOLE_LIBRARY } from '../_types';
import { useLibrary } from './use-library';

vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

const FAVOURITES = ['anthropic-skills:skills/pdf'];

/** Records each BFF request's query and answers with the fixture page. */
function serveLibrary(
  respond: (query: URLSearchParams) => Response | Promise<Response> = (query) =>
    HttpResponse.json({ data: answerLibraryRequest(query, { favourites: FAVOURITES }) }),
) {
  const requests: Record<string, string>[] = [];
  server.use(
    http.get('/api/skills/library', ({ request }) => {
      const query = new URL(request.url).searchParams;
      requests.push(Object.fromEntries(query));
      return respond(query);
    }),
    http.get('/api/preferences', () =>
      HttpResponse.json({ skills: { favouriteSkills: FAVOURITES } }),
    ),
    http.put('/api/preferences', () => {
      requests.push({ saved: 'preferences' });
      return HttpResponse.json({});
    }),
  );
  return requests;
}

/** useLibrary reads the favourites from the preferences, so it renders inside their provider. */
function renderLibrary(initial = storyLibrary()) {
  return renderHook((props) => useLibrary(props), {
    initialProps: initial,
    wrapper: ({ children }) => (
      <PreferencesProvider
        initialPreferences={{ ...PREFERENCE_DEFAULTS, skills: { favouriteSkills: FAVOURITES } }}
      >
        {children}
      </PreferencesProvider>
    ),
  });
}

beforeEach(() => window.history.replaceState(null, '', '/catalogs'));
afterEach(() => vi.useRealTimers());

describe('useLibrary', () => {
  it('goes to a page with one request and writes it to the URL', async () => {
    const requests = serveLibrary();
    const { result } = renderLibrary();

    act(() => result.current.goToPage(2));

    expect(window.location.search).toBe('?page=2');
    await waitFor(() => expect(result.current.status).toBe('success'));
    expect(requests).toEqual([{ page: '2' }]);
  });

  it('filters back on page 1, one filter beside another, and leaves a skill that is no favourite any more out of them', async () => {
    const requests = serveLibrary();
    window.history.replaceState(null, '', '/catalogs?page=2');
    const { result } = renderLibrary(storyLibrary({ page: 2 }));

    act(() => result.current.filter({ source: 'anthropic-skills' }));
    expect(window.location.search).toBe('?source=anthropic-skills');
    act(() => result.current.filter({ show: 'favourites' }));
    expect(window.location.search).toBe('?source=anthropic-skills&favourites=1');

    await waitFor(() => expect(result.current.page.total).toBe(1));
    expect(requests.at(-1)).toEqual({ source: 'anthropic-skills', favourites: '1' });
    act(() => result.current.toggleFavourite(FAVOURITES[0]));
    expect(result.current.page.items).toEqual([]);
    expect(result.current.page).toMatchObject({ total: 0, kinds: { skill: 0 } });
  });

  it('searches 300 ms after typing stops, from three characters, back on page 1', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.history.replaceState(null, '', '/catalogs?page=2');
    const requests = serveLibrary();
    const { result } = renderLibrary(storyLibrary({ page: 2 }));

    act(() => result.current.setSearchText('pd'));
    await act(() => vi.advanceTimersByTimeAsync(300));
    expect(requests).toHaveLength(0);

    act(() => result.current.setSearchText('pdf'));
    await act(() => vi.advanceTimersByTimeAsync(300));
    await waitFor(() => expect(requests).toEqual([{ search: 'pdf' }]));
    expect(window.location.search).toBe('?search=pdf');
  });

  it('keeps the Bundles page open when a search of the library finishes after the switch', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    serveLibrary();
    const { result } = renderLibrary();
    act(() => result.current.setSearchText('pdf'));
    window.history.replaceState(null, '', '/catalogs?tab=bundles');
    await act(() => vi.advanceTimersByTimeAsync(300));
    expect(window.location.search).toBe('?tab=bundles&search=pdf');
  });

  it('shows only the latest page when an earlier response arrives last', async () => {
    let calls = 0;
    serveLibrary(() => {
      calls += 1;
      const page = { ...EMPTY_LIBRARY, total: calls };
      return calls === 1
        ? delay(50).then(() => HttpResponse.json({ data: page }))
        : HttpResponse.json({ data: page });
    });
    const { result } = renderLibrary();

    act(() => result.current.goToPage(2));
    await waitFor(() => expect(calls).toBe(1));
    act(() => result.current.goToPage(3));

    await waitFor(() => expect(result.current.page.total).toBe(2));
    await act(() => delay(80));
    expect(result.current.page.total).toBe(2);
  });

  it('loads the page in the address when Back restores stale first-render props', async () => {
    window.history.replaceState(null, '', '/catalogs?marketplace=anthropic-skills&page=2');
    const requests = serveLibrary();
    const { result } = renderLibrary();

    await waitFor(() => expect(result.current.status).toBe('success'));
    expect(requests).toEqual([{ page: '2', source: 'anthropic-skills' }]);
    expect(result.current.browse.source).toBe('anthropic-skills');
  });

  it('follows a link to another address, and drops the search that was typed', async () => {
    const requests = serveLibrary();
    window.history.replaceState(null, '', '/catalogs?type=plugins');
    const { result, rerender } = renderLibrary(storyLibrary({ kind: 'plugin' }));
    act(() => result.current.setSearchText('re'));

    window.history.replaceState(null, '', '/catalogs');
    rerender(storyLibrary());

    await waitFor(() => expect(result.current.page.total).toBe(storyLibrary().page.total));
    expect(result.current.browse).toEqual(WHOLE_LIBRARY);
    expect(result.current.searchText).toBe('');
    expect(requests).toEqual([{}]);
  });

  it('keeps its filters when it is only given its first props again', async () => {
    const requests = serveLibrary();
    const { result, rerender } = renderLibrary();
    act(() => result.current.filter({ kind: 'plugin' }));
    await waitFor(() => expect(result.current.status).toBe('success'));

    rerender(storyLibrary());

    expect(result.current.browse.kind).toBe('plugin');
    expect(result.current.page.total).toBe(5);
    expect(requests).toEqual([{ type: 'plugins' }]);
  });

  it('clears every filter and the search at once', async () => {
    const requests = serveLibrary();
    window.history.replaceState(null, '', '/catalogs?type=plugins&used=no&search=review');
    const { result } = renderLibrary(
      storyLibrary({ kind: 'plugin', show: 'unused', search: 'review' }),
    );

    act(() => result.current.clearFilters());

    expect(window.location.search).toBe('');
    expect(result.current.searchText).toBe('');
    await waitFor(() => expect(requests).toEqual([{}]));
  });

  it('keeps an error and retries the same page', async () => {
    let fail = true;
    const requests = serveLibrary((query) =>
      fail
        ? HttpResponse.json({ message: 'Credential unavailable.' }, { status: 502 })
        : HttpResponse.json({ data: answerLibraryRequest(query) }),
    );
    const { result } = renderLibrary();

    act(() => result.current.goToPage(2));
    await waitFor(() =>
      expect(result.current.error).toEqual({ status: 502, message: 'Credential unavailable.' }),
    );
    fail = false;
    act(() => result.current.retry());

    await waitFor(() => expect(result.current.error).toBeNull());
    expect(requests.map((query) => query.page)).toEqual(['2', '2']);
  });

  it('saves a new favourite before the favourites filter asks for the stored ones', async () => {
    const requests = serveLibrary();
    const { result } = renderLibrary();

    act(() => result.current.toggleFavourite('partner-skills:skills/tdd'));
    act(() => result.current.filter({ show: 'favourites' }));

    await waitFor(() => expect(requests).toHaveLength(2));
    expect(requests).toEqual([{ saved: 'preferences' }, { favourites: '1' }]);
  });

  it('adds and removes a favourite in the preferences', () => {
    serveLibrary();
    const { result } = renderLibrary();

    act(() => result.current.toggleFavourite('partner-skills:skills/tdd'));
    expect([...result.current.favourites]).toEqual([...FAVOURITES, 'partner-skills:skills/tdd']);
    act(() => result.current.toggleFavourite(FAVOURITES[0]));
    expect([...result.current.favourites]).toEqual(['partner-skills:skills/tdd']);
  });
});
