import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { recordCard } from '@keelgate/test-utils/record-card';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { NO_FILTERS, eventSummary, principalName } from '../_types';
import type { EventFilters } from '../_types';
import type { EventFeed } from '../_hooks/use-event-feed';
import { EventsPage, RECONNECT_QUIET_MS } from './events-page';
import { TRACE_URL_TEMPLATE, buildEvents } from './events-story-data';

const EVENTS = buildEvents(Date.parse('2026-11-06T08:00:00Z'));

function feed(over: Partial<EventFeed> = {}): EventFeed {
  return {
    events: EVENTS,
    loading: false,
    error: null,
    olderError: null,
    retry: vi.fn(),
    hasMore: true,
    loadingMore: false,
    loadOlder: vi.fn(),
    stream: 'live',
    setPaused: vi.fn(),
    pending: 0,
    showPending: vi.fn(),
    freshIds: new Set(),
    principals: EVENTS.map((e) => ({
      subject: e.keelgateprincipal,
      name: principalName(e),
      type: e.keelgateprincipaltype,
    })),
    agents: ['triage'],
    types: [],
    ...over,
  };
}

function renderPage(
  f: EventFeed,
  filters: EventFilters = NO_FILTERS,
  onChange = vi.fn(),
  eventTypes = [...new Set(EVENTS.map((e) => e.type))],
) {
  renderWithProviders(
    <EventsPage
      feed={f}
      filters={filters}
      onFiltersChange={onChange}
      eventTypes={eventTypes}
      traceUrlTemplate={TRACE_URL_TEMPLATE}
    />,
  );
  return onChange;
}

describe('EventsPage', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));
  afterEach(() => vi.restoreAllMocks());

  const openMenu = async (name: RegExp | string) => {
    screen.getByRole('button', { name }).focus();
    await userEvent.keyboard('{Enter}');
  };

  it('offers All and the four most used areas, the rest behind More', async () => {
    const onChange = renderPage(feed());
    const areas = screen.getByRole('group', { name: 'Filter events by area' });
    expect(
      within(areas)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['All', 'Runs', 'Triggers', 'Policy', 'Identity']);
    await openMenu('More areas');
    expect(screen.getAllByRole('menuitem').map((i) => i.textContent)).toEqual([
      'Sandboxes',
      'Agents',
      'Environments',
      'Skills & plugins',
      'Budgets',
      'Declared',
    ]);
    await userEvent.click(screen.getByRole('menuitem', { name: 'Budgets' }));
    expect(onChange).toHaveBeenCalledWith({ ...NO_FILTERS, tab: 'budgets' });
  });

  it('shows a chosen area from the menu in place of More', () => {
    renderPage(feed(), { ...NO_FILTERS, tab: 'declared' });
    expect(
      screen.getByRole('button', { name: 'More areas, showing Declared' }),
    ).toBeInTheDocument();
  });

  it('puts an event on one line, with its technical type out of the way', () => {
    renderPage(feed());
    expect(screen.queryByText(EVENTS[0]!.type)).toBeNull();
    expect(screen.getByRole('columnheader', { name: /By$/ })).toBeInTheDocument();
    expect(screen.queryByRole('columnheader', { name: 'Type' })).toBeNull();
  });

  it('leads from an event to the one that caused it', () => {
    const effect = EVENTS.find((e) => EVENTS.some((c) => c.id === e.keelgatecausedby))!;
    const cause = EVENTS.find((c) => c.id === effect.keelgatecausedby)!;
    renderPage(feed());

    fireEvent.click(
      screen.getAllByRole('button', { name: `Caused by ${eventSummary(cause)}` })[0]!,
    );

    expect(screen.getByRole('heading', { name: eventSummary(cause) })).toBeInTheDocument();
  });

  it('passes the search text up for the server', () => {
    const onChange = renderPage(feed());
    fireEvent.change(screen.getByPlaceholderText('Search events…'), {
      target: { value: 'triage' },
    });
    expect(onChange).toHaveBeenCalledWith({ ...NO_FILTERS, query: 'triage' });
  });

  it('says a search pauses the feed, with no pause button', () => {
    renderPage(feed({ stream: 'search' }), { ...NO_FILTERS, query: 'triage' });
    expect(screen.getByText('Paused (search active)')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Pause/ })).toBeNull();
  });

  it('shows the held-back count while paused', () => {
    renderPage(feed({ stream: 'paused', pending: 3 }));
    expect(screen.getByRole('button', { name: /3 new events/ })).toBeInTheDocument();
  });

  it('keeps the header and offers a way back when filters match nothing', () => {
    const onChange = renderPage(feed({ events: [] }), { ...NO_FILTERS, tab: 'declared' });
    expect(screen.getByText('No events match these filters')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: /By$/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onChange).toHaveBeenCalledWith(NO_FILTERS);
  });

  it('opens a failed delivery with links to its trigger and delivery on the Triggers page', () => {
    renderPage(feed());
    fireEvent.click(
      screen.getByRole('row', { name: /Open event Delivery could not start its run/ }),
    );
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('link', { name: 'sentry-new-issue-triage' })).toHaveAttribute(
      'href',
      '/triggers?trigger=trg_01JC7Q2M',
    );
    expect(within(dialog).getByRole('link', { name: 'dlv_920ff1e7' })).toHaveAttribute(
      'href',
      '/triggers?tab=deliveries&delivery=dlv_920ff1e7',
    );
  });

  it('names who started and who messaged a run, and never shows an outside id', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ data: { usr_8c1f20: 'Maya Chen', usr_42b7e9: 'Dev Operator' } }),
    });
    vi.stubGlobal('fetch', fetchMock);
    const joined = EVENTS.find((e) => e.data.entity.message_sender_user_id !== undefined)!;
    renderPage(feed({ events: [joined] }));
    fireEvent.click(screen.getByRole('row', { name: /^Open event/ }));
    const dialog = screen.getByRole('dialog');
    expect(await within(dialog).findByText('Maya Chen')).toBeInTheDocument();
    expect(within(dialog).getByText('Started by')).toBeInTheDocument();
    expect(within(dialog).getByText('From')).toBeInTheDocument();
    expect(within(dialog).getByText('Dev Operator')).toBeInTheDocument();
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain('/api/identity/user-names?ids=');
    expect(dialog.textContent).not.toContain('58213');
    expect(dialog.textContent).not.toContain('77104');
    vi.unstubAllGlobals();
  });

  it('steps to the next older event without closing', () => {
    renderPage(feed());
    fireEvent.click(screen.getAllByRole('row', { name: /^Open event/ })[0] as HTMLElement);
    expect(screen.getByRole('heading', { name: eventSummary(EVENTS[0]!) })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Older event' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: eventSummary(EVENTS[1]!) })).toBeInTheDocument();
  });

  it('leads with a sentence and the changed values, with the raw event closed', () => {
    const grant = EVENTS.find((e) => e.type === 'policy.grant.updated.v1')!;
    renderPage(feed({ events: [grant] }));
    fireEvent.click(screen.getByRole('row', { name: /^Open event/ }));
    const dialog = within(screen.getByRole('dialog'));

    expect(dialog.getByText(/^Dev Operator updated grant grt_7f3a91c4, /)).toBeInTheDocument();
    expect(dialog.getByText('What changed')).toBeInTheDocument();
    expect(dialog.getByText('$50.00 a month')).toBeInTheDocument();
    expect(dialog.getByText('mcp:github:issues:write')).toBeInTheDocument();
    expect(dialog.getByRole('button', { name: /Raw event/ })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  });

  it('gives a delivery\u2019s failure in words and leaves out a value the event lacks', () => {
    const failed = EVENTS.find((e) => e.type === 'triggers.delivery.failed.v1')!;
    const forbidden = {
      ...failed,
      data: {
        ...failed.data,
        entity: { ...failed.data.entity, reason: 'forbidden' },
        changed: ['status', 'completed_at'],
      },
    };
    renderPage(feed({ events: [forbidden] }));
    fireEvent.click(screen.getByRole('row', { name: /^Open event/ }));
    const dialog = within(screen.getByRole('dialog'));
    expect(
      dialog.getByRole('heading', { name: /token lacks the required run scope$/ }),
    ).toBeInTheDocument();
    expect(dialog.getByText('Failed')).toBeInTheDocument();
    expect(dialog.queryByText('Completed at')).toBeNull();
  });

  it('steps between events with the arrow keys', async () => {
    renderPage(feed());
    fireEvent.click(screen.getAllByRole('row', { name: /^Open event/ })[0] as HTMLElement);
    await userEvent.keyboard('{ArrowRight}');
    expect(screen.getByRole('heading', { name: eventSummary(EVENTS[1]!) })).toBeInTheDocument();
    await userEvent.keyboard('{ArrowLeft}');
    expect(screen.getByRole('heading', { name: eventSummary(EVENTS[0]!) })).toBeInTheDocument();
  });

  it('says nothing about a reconnect until it has lasted', () => {
    vi.useFakeTimers();
    renderPage(feed({ stream: 'reconnecting' }));
    expect(screen.queryByText(/is reconnecting/)).toBeNull();
    act(() => vi.advanceTimersByTime(RECONNECT_QUIET_MS));
    expect(screen.getByText(/is reconnecting/)).toBeInTheDocument();
    vi.useRealTimers();
  });

  it('offers the types the feed has shown until the catalog arrives', () => {
    renderPage(feed({ types: ['agents.run.failed.v1'] }), NO_FILTERS, vi.fn(), []);
    fireEvent.click(screen.getByRole('button', { name: 'Filter the Event column' }));
    const options = screen.getByLabelText('Filter options');
    expect(
      within(options)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Run failed']);
  });

  it('adds the catalog to the types the feed has shown', () => {
    renderPage(feed({ types: ['agents.run.failed.v1'] }), NO_FILTERS, vi.fn(), [
      'policy.grant.created.v1',
    ]);
    fireEvent.click(screen.getByRole('button', { name: 'Filter the Event column' }));
    const options = screen.getByLabelText('Filter options');
    expect(
      within(options)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Grant created', 'Run failed']);
    // The words hide the code, but the code still finds them.
    fireEvent.change(screen.getByLabelText('Search filter options'), {
      target: { value: 'policy.grant' },
    });
    expect(within(options).getAllByRole('button')).toHaveLength(1);
  });
});

describe('EventsPage on a phone', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.phone));
  afterEach(() => vi.restoreAllMocks());

  it('lists a row per event with who and on what, and no table', () => {
    renderPage(feed());
    expect(screen.queryByRole('table')).toBeNull();
    const first = recordCard(/^Open event/);
    expect(within(first).getByText(eventSummary(EVENTS[0]!))).toBeInTheDocument();
    expect(first.textContent).toContain(principalName(EVENTS[0]!));
  });

  it('keeps the column filters behind one button', async () => {
    const onChange = renderPage(feed({ types: ['agents.run.failed.v1'] }), NO_FILTERS, vi.fn(), []);
    await userEvent.click(screen.getByRole('button', { name: 'Filters' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Run failed' }));
    expect(onChange).toHaveBeenCalledWith({ ...NO_FILTERS, types: ['agents.run.failed.v1'] });
  });

  it('clears every chosen filter at once', async () => {
    const chosen = { ...NO_FILTERS, agents: ['triage'], types: ['agents.run.failed.v1'] };
    const onChange = renderPage(feed(), chosen);
    await userEvent.click(screen.getByRole('button', { name: 'Filters (2)' }));
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onChange).toHaveBeenCalledWith(NO_FILTERS);
  });

  it('opens the event from a row', () => {
    renderPage(feed());
    fireEvent.click(screen.getAllByRole('button', { name: /^Open event/ })[0] as HTMLElement);
    expect(screen.getByRole('heading', { name: eventSummary(EVENTS[0]!) })).toBeInTheDocument();
  });
});
