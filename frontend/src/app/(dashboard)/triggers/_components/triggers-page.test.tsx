import { Fragment } from 'react';
import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({
  replace: vi.fn(),
  refresh: vi.fn(),
  listeners: new Set<() => void>(),
}));
// The page reads the address and writes it through the history API, which Next syncs into
// `useSearchParams`, as it does going back and forward.
vi.mock('next/navigation', async () => {
  const { useSyncExternalStore } = await import('react');
  const subscribe = (listener: () => void) => {
    nav.listeners.add(listener);
    window.addEventListener('popstate', listener);
    return () => {
      nav.listeners.delete(listener);
      window.removeEventListener('popstate', listener);
    };
  };
  return {
    useRouter: () => ({ refresh: nav.refresh, replace: nav.replace }),
    usePathname: () => '/triggers',
    useSearchParams: () =>
      new URLSearchParams(useSyncExternalStore(subscribe, () => window.location.search)),
  };
});
const api = vi.hoisted(() => ({
  listDeliveryPage: vi.fn(),
  getDelivery: vi.fn(),
  listTriggers: vi.fn(),
  deleteTrigger: vi.fn(),
  deleteSource: vi.fn(),
  fireTrigger: vi.fn(),
  redeliverDelivery: vi.fn(),
  updateTrigger: vi.fn(),
}));
vi.mock('../_services/triggers-api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../_services/triggers-api')>()),
  ...api,
}));
api.listDeliveryPage.mockResolvedValue({ deliveries: [], nextCursor: null, error: null });

import { TriggersPage } from './triggers-page';
import type { SourceRow } from '../_types';
import { makeTrigger } from '../_types/fixtures';
import { PermissionsProvider } from '../../_components/permissions-provider';
import { mockViewport } from './viewport-test-support';

const SOURCE: Omit<SourceRow, 'id' | 'name' | 'provider' | 'category'> = {
  enabled: true,
  createdAt: '2026-07-01T00:00:00Z',
  rejectionCount: 0,
  lastRejectionAt: null,
  lastRejectionReason: null,
  declared: false,
};
const SOURCES: SourceRow[] = [
  { ...SOURCE, id: 'gh', name: 'acme/widgets', provider: 'github', category: 'webhook' },
  { ...SOURCE, id: 'sl', name: 'slack-example-org', provider: 'slack', category: 'chat' },
];
const TRIGGERS = [
  makeTrigger({ id: 'w1', name: 'on-push', sourceId: 'gh', eventType: 'push' }),
  makeTrigger({ id: 'c1', name: 'answer-mentions', sourceId: 'sl', eventType: 'mention' }),
  makeTrigger({ id: 'c2', name: 'dm-helper', sourceId: 'sl', eventType: 'direct_message' }),
];

/** Opens the page's address with this query, as a link or a reload does. */
const visit = (query: string) => window.history.replaceState(null, '', `/triggers?${query}`);

beforeEach(() => {
  mockViewport(true);
  for (const method of ['pushState', 'replaceState'] as const) {
    const write = window.history[method].bind(window.history);
    vi.spyOn(window.history, method).mockImplementation((...args) => {
      write(...args);
      nav.listeners.forEach((listener) => listener());
    });
  }
  api.listDeliveryPage.mockReset();
  api.listDeliveryPage.mockResolvedValue({ deliveries: [], nextCursor: null, error: null });
  api.getDelivery.mockReset();
});

function renderPage() {
  return renderWithProviders(
    <TriggersPage
      sources={SOURCES}
      triggers={TRIGGERS}
      stats={null}
      range="24h"
      agents={[]}
      error={null}
    />,
  );
}

afterEach(() => {
  vi.restoreAllMocks();
  nav.refresh.mockReset();
  window.history.replaceState(null, '', '/');
});

const PAGE_STATS = {
  deliveries: 63,
  started: 56,
  failed: 4,
  dispatchP50Ms: 840,
  dispatchP95Ms: 2200,
};

function page(props: Partial<ComponentProps<typeof TriggersPage>> = {}) {
  return (
    <TriggersPage
      sources={SOURCES}
      triggers={TRIGGERS}
      stats={PAGE_STATS}
      range="24h"
      agents={[]}
      error={null}
      {...props}
    />
  );
}

const FAILING = [
  ...TRIGGERS,
  makeTrigger({ id: 'f1', name: 'nightly-sync', sourceId: 'gh', consecutiveFailures: 3 }),
];
// "Deliveries" also names a tab, so a figure is looked for in the strip.
const figure = (label: string) =>
  within(document.querySelector<HTMLElement>('[data-slot="metric-strip"]')!)
    .getByText(label)
    .closest('[data-slot="metric"]')!;

describe('the kind filter', () => {
  it('counts chat commands apart from webhooks', () => {
    renderPage();
    const filter = screen.getByRole('group', { name: 'Filter triggers by kind' });
    expect(filter.textContent).toContain('Webhook1');
    expect(filter.textContent).toContain('Chat2');
  });

  it('lists only chat commands under Chat command', () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: /^Chat/ }));
    expect(screen.getByText('answer-mentions')).toBeTruthy();
    expect(screen.getByText('dm-helper')).toBeTruthy();
    expect(screen.queryByText('on-push')).toBeNull();
  });

  it('lists no chat command under Webhook', () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: /^Webhook/ }));
    expect(screen.getByText('on-push')).toBeTruthy();
    expect(screen.queryByText('answer-mentions')).toBeNull();
  });
});

describe('the source filter from a link', () => {
  it('lists only the triggers on the named source, and clears', () => {
    visit('source=slack-example-org');
    renderPage();
    expect(screen.getByText('answer-mentions')).toBeTruthy();
    expect(screen.getByText('dm-helper')).toBeTruthy();
    expect(screen.queryByText('on-push')).toBeNull();
    const filter = screen.getByRole('group', { name: 'Filter triggers by kind' });
    expect(filter.textContent).toContain('All2');

    fireEvent.click(screen.getByRole('button', { name: 'Clear source filter' }));
    expect(screen.getByText('on-push')).toBeTruthy();
  });
});

describe('a locked tenant', () => {
  it('explains the lock and offers no new trigger', () => {
    renderWithProviders(
      <TriggersPage
        sources={SOURCES}
        triggers={TRIGGERS}
        stats={null}
        range="24h"
        agents={[]}
        error={null}
      />,
      { apiAuthoring: false },
    );
    expect(screen.getByText(/Triggers and sources in this tenant are managed in git/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /New trigger/ })).toBeNull();
  });

  it('offers a new trigger when the tenant is not locked', () => {
    renderPage();
    expect(screen.queryByText(/are managed in git/)).toBeNull();
    expect(screen.getByRole('button', { name: /New trigger/ })).toBeTruthy();
  });
});

describe('the header', () => {
  it('offers "New trigger" once, in the header', () => {
    renderWithProviders(page());
    expect(screen.getByRole('heading', { level: 1, name: 'Triggers' })).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'New trigger' })).toHaveLength(1);
  });
});

describe('the figures', () => {
  it('shows five over a window, and says what failed', () => {
    renderWithProviders(page({ triggers: FAILING }));
    expect(figure('Needs attention')).toHaveTextContent('1failing or paused');
    expect(figure('Active')).toHaveTextContent('4across');
    expect(figure('Deliveries')).toHaveTextContent('63authenticated');
    expect(figure('Success')).toHaveTextContent('93%4 failed');
    expect(figure('Dispatch')).toHaveTextContent('840msp95 2.2s');
    expect(screen.getByText('Last 24 hours')).toBeInTheDocument();
  });

  it('cannot be pressed when nothing needs attention', () => {
    renderWithProviders(page());
    expect(figure('Needs attention')).toHaveTextContent('0nothing failing');
    expect(screen.queryByRole('button', { name: /Needs attention/ })).toBeNull();
  });

  it('shows only the two that have no window for All', () => {
    renderWithProviders(page({ range: 'all' }));
    expect(screen.getByText('Needs attention')).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
    expect(screen.queryByText('Success')).toBeNull();
    expect(screen.getByText('All history')).toBeInTheDocument();
    expect(api.listDeliveryPage.mock.lastCall?.[0]).not.toHaveProperty('receivedAfter');
  });

  it('keeps two figures on a phone, so the list starts sooner', () => {
    mockViewport(false);
    renderWithProviders(page());
    const strip = document.querySelector('[data-slot="metric-strip"]')!;
    expect([...strip.querySelectorAll('[data-slot="metric"]')]).toHaveLength(2);
    expect(strip.textContent).toContain('Needs attention');
    expect(strip.textContent).toContain('Success');
  });

  it('bounds the deliveries with the range, and navigates to the chosen one', () => {
    renderWithProviders(page({ range: '7d' }));
    expect(api.listDeliveryPage).toHaveBeenLastCalledWith(
      expect.objectContaining({ receivedAfter: expect.any(String) }),
    );
    fireEvent.click(
      within(screen.getByRole('group', { name: 'Period' })).getByRole('button', { name: 'All' }),
    );
    expect(nav.replace).toHaveBeenCalledWith('/triggers?window=all', { scroll: false });
  });
});

describe('the attention filter', () => {
  const press = () => fireEvent.click(screen.getByRole('button', { name: /Needs attention/ }));

  it('limits the list to the triggers that need attention, and goes back', () => {
    renderWithProviders(page({ triggers: FAILING }));
    press();
    expect(screen.getByText('nightly-sync')).toBeInTheDocument();
    expect(screen.queryByText('on-push')).toBeNull();
    expect(screen.getByRole('button', { name: /Needs attention/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(window.location.search).toBe('?attention=1');

    press();
    expect(screen.getByText('on-push')).toBeInTheDocument();
    expect(window.location.search).toBe('');
  });

  it('is on when the address says so, and keeps the rest of the address', () => {
    visit('window=7d&attention=1');
    renderWithProviders(page({ triggers: FAILING, range: '7d' }));
    expect(screen.queryByText('on-push')).toBeNull();
    press();
    expect(window.location.search).toBe('?window=7d');
  });

  it('goes from the deliveries to the triggers it lists', () => {
    visit('window=7d&tab=deliveries');
    renderWithProviders(page({ triggers: FAILING, range: '7d' }));
    expect(screen.getByRole('heading', { name: 'Deliveries' })).toBeInTheDocument();
    press();
    expect(window.location.search).toBe('?window=7d&attention=1');
  });

  it('closes a linked delivery to the deliveries, and forgets the link', async () => {
    visit('delivery=dlv-1');
    api.getDelivery.mockResolvedValue({ delivery: null, error: 'Not found.' });
    renderWithProviders(page({ triggers: FAILING }));
    await waitFor(() => expect(window.location.search).toBe('?tab=deliveries'));
  });

  it('is cleared with the other filters', () => {
    renderWithProviders(page({ triggers: FAILING }));
    press();
    fireEvent.click(screen.getByRole('button', { name: /^Webhook/ }));
    fireEvent.click(screen.getByRole('button', { name: /^Chat/ }));
    expect(screen.getByText('No triggers match')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(screen.getByText('on-push')).toBeInTheDocument();
    expect(window.location.search).toBe('');
  });
});

describe('with no triggers', () => {
  it('offers the first one in the empty state, without figures or filters', () => {
    renderWithProviders(page({ triggers: [] }));
    expect(screen.getByText('No triggers yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'New trigger' })).toHaveLength(1);
    expect(screen.queryByText('Needs attention')).toBeNull();
    expect(screen.queryByRole('group', { name: 'Filter triggers by kind' })).toBeNull();
  });
});

describe('a failed load', () => {
  it('says so and offers to try again, and nothing that reads as empty', () => {
    renderWithProviders(
      page({ sources: [], triggers: [], stats: null, error: 'Service is down.' }),
    );
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Triggers did not load');
    expect(alert).toHaveTextContent('Service is down.');
    expect(screen.queryByText('No triggers yet')).toBeNull();
    expect(screen.queryByText('Needs attention')).toBeNull();
    expect(screen.queryByRole('button', { name: 'New trigger' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(nav.refresh).toHaveBeenCalledOnce();
  });
});

describe('the person filter on deliveries', () => {
  const fromPerson = {
    id: 'dlv-1',
    kind: 'webhook',
    status: 'dispatched',
    event_type: 'mention',
    received_at: '2026-07-29T04:00:00Z',
    sender: {
      external_id: 'U012AB3CD',
      user_id: 'usr_9',
      user_name: 'Maya Chen',
      match: 'email',
    },
    runs: [],
  };

  it('asks for my deliveries, and offers the people the loaded deliveries came from', async () => {
    visit('tab=deliveries');
    api.listDeliveryPage.mockResolvedValue({
      deliveries: [fromPerson],
      nextCursor: null,
      error: null,
    });
    renderPage();
    const filter = screen.getByRole('combobox', { name: 'Filter deliveries by person' });
    await waitFor(() =>
      expect(within(filter).getByRole('option', { name: 'From Maya Chen' })).toBeTruthy(),
    );
    expect(screen.getAllByText('Maya Chen').length).toBeGreaterThan(0);
    expect(screen.queryByText('U012AB3CD')).toBeNull();

    fireEvent.change(filter, { target: { value: 'me' } });
    await waitFor(() =>
      expect(api.listDeliveryPage).toHaveBeenLastCalledWith(
        expect.objectContaining({ senderUser: 'me' }),
      ),
    );
    // A new filter remounts the table and its toolbar, so the control is found again.
    fireEvent.change(screen.getByRole('combobox', { name: 'Filter deliveries by person' }), {
      target: { value: 'usr_9' },
    });
    await waitFor(() =>
      expect(api.listDeliveryPage).toHaveBeenLastCalledWith(
        expect.objectContaining({ senderUser: 'usr_9' }),
      ),
    );
  });
});

describe('choosing a filter', () => {
  it.each([true, false])('keeps the focus and the search text (wide: %s)', (wide) => {
    mockViewport(wide);
    renderWithProviders(page());
    const search = screen.getByRole(wide ? 'textbox' : 'searchbox', { name: 'Search triggers…' });
    fireEvent.change(search, { target: { value: 'm' } });
    const chat = screen.getByRole('button', { name: /^Chat/ });
    chat.focus();
    fireEvent.click(chat);
    expect(document.activeElement).toBe(chat);
    expect(search).toHaveValue('m');
  });
});

describe('the filters in the address', () => {
  const status = () => screen.getByRole('combobox', { name: 'Filter deliveries by status' });
  const person = () => screen.getByRole('combobox', { name: 'Filter deliveries by person' });
  const kind = (name: RegExp) =>
    within(screen.getByRole('group', { name: 'Filter triggers by kind' })).getByRole('button', {
      name,
    });
  /** The page under another key, which is how the route shows another period. */
  const inPeriod = (range: '24h' | '7d') => <Fragment key={range}>{page({ range })}</Fragment>;

  it('keep the kind when the period changes', () => {
    const { rerender } = renderWithProviders(inPeriod('24h'));
    fireEvent.click(kind(/^Chat/));
    rerender(inPeriod('7d'));
    expect(kind(/^Chat/)).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByText('on-push')).toBeNull();
  });

  it('keep the status and the person when the period changes', async () => {
    visit('tab=deliveries');
    const { rerender } = renderWithProviders(inPeriod('24h'));
    fireEvent.change(status(), { target: { value: 'failed' } });
    fireEvent.change(person(), { target: { value: 'me' } });
    rerender(inPeriod('7d'));
    expect(status()).toHaveValue('failed');
    expect(person()).toHaveValue('me');
    await waitFor(() =>
      expect(api.listDeliveryPage).toHaveBeenLastCalledWith(
        expect.objectContaining({ status: 'failed', senderUser: 'me' }),
      ),
    );
  });

  it('leave the rest of the address, and leave it when they are cleared', async () => {
    visit('window=7d&tab=deliveries');
    renderWithProviders(page({ range: '7d' }));
    fireEvent.change(status(), { target: { value: 'failed' } });
    fireEvent.change(person(), { target: { value: 'me' } });
    expect(window.location.search).toBe('?window=7d&tab=deliveries&status=failed&person=me');
    fireEvent.click(await screen.findByRole('button', { name: 'Clear filters' }));
    expect(window.location.search).toBe('?window=7d&tab=deliveries');
    expect(status()).toHaveValue('all');
    expect(person()).toHaveValue('');
  });

  it('come back with the page when the viewer goes back and forward', async () => {
    visit('kind=chat');
    renderWithProviders(page());
    act(() => window.history.pushState(null, '', '/triggers?kind=webhook'));
    expect(kind(/^Webhook/)).toHaveAttribute('aria-pressed', 'true');
    act(() => window.history.back());
    await waitFor(() => expect(kind(/^Chat/)).toHaveAttribute('aria-pressed', 'true'));
    act(() => window.history.forward());
    await waitFor(() => expect(kind(/^Webhook/)).toHaveAttribute('aria-pressed', 'true'));
  });

  it('go back with the attention and the source filter too', async () => {
    visit('attention=1&source=acme%2Fwidgets');
    renderWithProviders(page({ triggers: FAILING }));
    expect(screen.queryByText('on-push')).toBeNull();
    act(() => window.history.pushState(null, '', '/triggers'));
    expect(screen.getByText('on-push')).toBeInTheDocument();
    act(() => window.history.back());
    await waitFor(() => expect(screen.queryByText('on-push')).toBeNull());
    expect(screen.getByRole('button', { name: 'Clear source filter' })).toBeInTheDocument();
  });

  it('are off for a value the page does not know', () => {
    visit('kind=carrier-pigeon');
    const { unmount } = renderWithProviders(page());
    expect(kind(/^All/)).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('on-push')).toBeInTheDocument();
    unmount();

    visit('tab=deliveries&status=lost&person=');
    renderWithProviders(page());
    expect(status()).toHaveValue('all');
    expect(person()).toHaveValue('');
    const query = api.listDeliveryPage.mock.lastCall?.[0];
    expect(query.status).toBeUndefined();
    expect(query.senderUser).toBeUndefined();
  });

  it('are off for a kind that no trigger has a choice for', () => {
    visit('kind=event');
    renderWithProviders(page());
    expect(kind(/^All/)).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('on-push')).toBeInTheDocument();
  });

  it('show that a person is chosen before their name is known', async () => {
    visit('tab=deliveries&person=usr_9');
    renderWithProviders(page());
    expect(person()).toHaveDisplayValue('From this person');
    expect(
      await screen.findByText('No deliveries from this person in the last 24 hours'),
    ).toBeInTheDocument();
  });

  it('call the viewer "me" in a link that someone else shared', async () => {
    visit('tab=deliveries&person=usr_me');
    vi.spyOn(globalThis, 'fetch').mockImplementation(() =>
      Promise.resolve(Response.json({ user: { sub: 'usr_me' }, permissions: { scopes: [] } })),
    );
    renderWithProviders(<PermissionsProvider>{page()}</PermissionsProvider>);
    await waitFor(() => expect(person()).toHaveDisplayValue('From me'));
  });
});

describe('the delivery filters', () => {
  it('offer a way back when they leave no delivery', async () => {
    visit('tab=deliveries');
    renderWithProviders(page());
    const status = screen.getByRole('combobox', { name: 'Filter deliveries by status' });
    fireEvent.change(status, { target: { value: 'failed' } });
    expect(await screen.findByText('No failed deliveries in the last 24 hours')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(screen.getByRole('combobox', { name: 'Filter deliveries by status' })).toHaveValue(
      'all',
    );
  });

  it('link a delivery to its run where the trigger runs one agent', async () => {
    visit('tab=deliveries');
    api.listDeliveryPage.mockResolvedValue({
      deliveries: [
        {
          id: 'dlv-9',
          kind: 'webhook',
          status: 'dispatched',
          source_id: 'gh',
          trigger_id: 'w1',
          trigger_name: 'on-push',
          run_id: 'run_3f61',
          event_type: 'push',
          received_at: '2026-07-29T04:00:00Z',
          runs: [],
        },
      ],
      nextCursor: null,
      error: null,
    });
    renderWithProviders(page());
    const link = await screen.findByRole('link', { name: 'run_3f61' });
    expect(link.getAttribute('href')).toBe('/agents/coder/runs/run_3f61');
  });
});

describe('links from the Events page', () => {
  /** The API's delivery shape, as little of it as the row mapper needs. */
  const raw = (id: string) => ({
    id,
    kind: 'webhook',
    status: 'failed',
    event_type: 'push',
    received_at: '2026-07-29T04:00:00Z',
    runs: [],
  });

  it('opens the trigger named by ?trigger=', () => {
    visit('trigger=c1');
    renderPage();
    expect(screen.getByRole('dialog')).toHaveTextContent('answer-mentions');
  });

  it('opens nothing for a trigger it does not know', () => {
    visit('trigger=gone');
    renderPage();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('opens the delivery named by ?delivery= by id, whatever the page range', async () => {
    visit('tab=deliveries&delivery=dlv-old');
    api.getDelivery.mockResolvedValue({ delivery: raw('dlv-old'), error: null });
    renderPage();
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('Delivery dlv-old'));
    expect(api.getDelivery).toHaveBeenCalledWith('dlv-old');
    expect(api.listDeliveryPage).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('heading', { name: 'Deliveries', hidden: true })).toBeInTheDocument();
  });

  /** What Jump to and back and forward do to the open page. */
  const follow = (query: string) => act(() => visit(query));

  it('follows ?trigger= while the page is open', async () => {
    renderPage();
    follow('trigger=c1');
    expect(screen.getByRole('dialog')).toHaveTextContent('answer-mentions');
    follow('trigger=c2');
    expect(screen.getByRole('dialog')).toHaveTextContent('dm-helper');
    follow('');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('opens a trigger again whose dialog was left to delete it', async () => {
    mockDeletes([wire('g1', 'on-issue')]);
    renderWithProviders(page({ sources: [HOOK], triggers: [onHook] }));
    follow('trigger=g1');
    const dialog = await askToDeleteOpen();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(window.location.search).toBe('');
    follow('trigger=g1');
    expect(await screen.findByRole('dialog')).toHaveTextContent('on-issue');
  });

  it('follows ?delivery= while the page is open', async () => {
    api.getDelivery.mockResolvedValue({ delivery: raw('dlv-old'), error: null });
    renderPage();
    follow('tab=deliveries&delivery=dlv-old');
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('Delivery dlv-old'));
    follow('tab=deliveries');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('says so when the linked delivery cannot be fetched', async () => {
    visit('tab=deliveries&delivery=dlv-gone');
    api.getDelivery.mockResolvedValue({ delivery: null, error: 'Not found.' });
    renderPage();
    expect(
      await screen.findByText('The linked delivery could not be opened: Not found.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('on a narrow screen', () => {
  beforeEach(() => mockViewport(false));

  it('keeps the kind segments, in a row of their own that scrolls', () => {
    renderPage();
    const filter = screen.getByRole('group', { name: 'Filter triggers by kind' });
    expect(filter.closest('[data-slot="scroll-row"]')).not.toBeNull();
  });

  it('filters the cards by the chosen kind', () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: /^Chat/ }));
    expect(screen.getByText('answer-mentions')).toBeTruthy();
    expect(screen.queryByText('on-push')).toBeNull();
  });

  it('opens a trigger from its card', async () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: 'Open on-push' }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
  });
});

const HOOK: SourceRow = {
  ...SOURCE,
  id: 'gen',
  name: 'issue-tracker',
  provider: 'generic',
  category: 'webhook',
};
const onHook = makeTrigger({ id: 'g1', name: 'on-issue', sourceId: 'gen' });
/** The trigger as the list API sends it, which is all the delete checks read. */
const wire = (id: string, name: string) => ({ id, name, source_id: 'gen' });

function mockDeletes(triggersOnSource: { id: string; name: string; source_id: string }[]) {
  api.listTriggers.mockReset().mockResolvedValue({ triggers: triggersOnSource, error: null });
  api.deleteTrigger.mockReset().mockResolvedValue({ error: null });
  api.deleteSource.mockReset().mockResolvedValue({ error: null });
}

/** Opens a trigger and asks to delete it, ending on the confirmation. */
async function askToDelete(name: string) {
  fireEvent.click(screen.getByText(name));
  return askToDeleteOpen();
}

async function askToDeleteOpen() {
  const modal = await screen.findByRole('dialog');
  fireEvent.mouseDown(within(modal).getByRole('tab', { name: 'Configuration' }), { button: 0 });
  fireEvent.click(await within(modal).findByRole('button', { name: /Danger zone/ }));
  fireEvent.click(await within(modal).findByRole('button', { name: 'Delete' }));
  return screen.findByRole('dialog', { name: 'Delete trigger' });
}

const alsoDelete = { name: /Also delete the source issue-tracker/ };

describe('deleting the last trigger of a generic source', () => {
  const view = () => renderWithProviders(page({ sources: [HOOK], triggers: [onHook] }));

  it('keeps the source unless asked', async () => {
    mockDeletes([wire('g1', 'on-issue')]);
    view();
    const dialog = await askToDelete('on-issue');
    expect(await within(dialog).findByRole('checkbox', alsoDelete)).not.toBeChecked();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete trigger' }));
    await waitFor(() => expect(nav.refresh).toHaveBeenCalled());
    expect(api.deleteTrigger).toHaveBeenCalledWith('g1');
    expect(api.deleteSource).not.toHaveBeenCalled();
  });

  it('deletes the trigger, then the source, when asked', async () => {
    mockDeletes([wire('g1', 'on-issue')]);
    view();
    const dialog = await askToDelete('on-issue');
    fireEvent.click(await within(dialog).findByRole('checkbox', alsoDelete));
    // The trigger is gone by the time the source is checked.
    api.listTriggers.mockResolvedValue({ triggers: [], error: null });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete trigger and source' }));
    await waitFor(() => expect(api.deleteSource).toHaveBeenCalledWith('gen'));
    expect(api.deleteTrigger.mock.invocationCallOrder[0]).toBeLessThan(
      api.deleteSource.mock.invocationCallOrder[0]!,
    );
  });

  it('says the source stayed when it could not be deleted', async () => {
    mockDeletes([wire('g1', 'on-issue')]);
    view();
    const dialog = await askToDelete('on-issue');
    fireEvent.click(await within(dialog).findByRole('checkbox', alsoDelete));
    api.listTriggers.mockResolvedValue({ triggers: [wire('g2', 'new-one')], error: null });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete trigger and source' }));
    expect(
      await screen.findByText(/the source issue-tracker was not: .*in use by new-one/),
    ).toBeInTheDocument();
    expect(api.deleteSource).not.toHaveBeenCalled();
  });

  it('offers nothing while another trigger uses the source', async () => {
    mockDeletes([wire('g1', 'on-issue'), wire('g2', 'other')]);
    view();
    const dialog = await askToDelete('on-issue');
    await waitFor(() => expect(api.listTriggers).toHaveBeenCalled());
    expect(within(dialog).queryByRole('checkbox')).toBeNull();
  });

  it.each([
    ['declared', { declared: true }],
    ['owned by an integration', { integration: 'tracker' }],
  ])('offers nothing for a source that is %s', async (_, override) => {
    mockDeletes([wire('g1', 'on-issue')]);
    renderWithProviders(page({ sources: [{ ...HOOK, ...override }], triggers: [onHook] }));
    const dialog = await askToDelete('on-issue');
    expect(within(dialog).queryByRole('checkbox')).toBeNull();
    expect(api.listTriggers).not.toHaveBeenCalled();
  });
});

describe('deleting a source from the new trigger wizard', () => {
  /** The wizard's webhook step, where the first source is already chosen. */
  async function openStep(sources: SourceRow[], triggers = TRIGGERS) {
    renderWithProviders(page({ sources, triggers }));
    fireEvent.click(screen.getByRole('button', { name: 'New trigger' }));
    fireEvent.click(await screen.findByRole('radio', { name: /Webhook/ }));
    await screen.findByRole('radio', { name: new RegExp(sources[0]!.name) });
  }

  it('confirms, then deletes an unused source', async () => {
    mockDeletes([]);
    await openStep([HOOK]);
    fireEvent.click(screen.getByRole('button', { name: 'Delete source' }));
    const dialog = await screen.findByRole('dialog', { name: 'Delete source issue-tracker?' });
    expect(api.deleteSource).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete source' }));
    await waitFor(() => expect(nav.refresh).toHaveBeenCalled());
    expect(api.deleteSource).toHaveBeenCalledWith('gen');
  });

  it('keeps the dialog open with the reason when the API refuses', async () => {
    mockDeletes([]);
    api.deleteSource.mockResolvedValue({ error: 'Not allowed.' });
    await openStep([HOOK]);
    fireEvent.click(screen.getByRole('button', { name: 'Delete source' }));
    const dialog = await screen.findByRole('dialog', { name: 'Delete source issue-tracker?' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete source' }));
    expect(await within(dialog).findByText('Not allowed.')).toBeInTheDocument();
  });

  it('refuses a source that triggers use, and names them', async () => {
    await openStep([HOOK], [onHook]);
    expect(screen.getByRole('button', { name: 'Delete source' })).toBeDisabled();
    expect(screen.getByText(/Used by on-issue\./)).toBeInTheDocument();
  });

  it.each([
    [{ declared: true, repository: 'acme/config' }, /Make changes in that repository/],
    [{ integration: 'tracker' }, /delete the integration/],
  ])('gives the reason instead of a button for %o', async (override, reason) => {
    await openStep([{ ...HOOK, ...override }], []);
    expect(screen.getByText(reason)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Delete source' })).toBeNull();
  });
});

/** A promise the test settles itself, to hold a request in flight. */
function held<T>() {
  let settle!: (value: T) => void;
  const promise = new Promise<T>((resolve) => {
    settle = resolve;
  });
  return { promise, settle };
}

describe('running and redelivering in the dialog', () => {
  const coder = {
    id: 'at-1',
    slug: 'coder',
    name: 'Coder',
    identityMode: 'autonomous' as const,
    canRun: true,
  };
  const manual = makeTrigger({ id: 'm1', name: 'run-by-hand', kind: 'manual', sourceId: '' });
  /** A delivery of the trigger as the API answers it. */
  const wireDelivery = (id: string, status: string) => ({
    id,
    kind: 'manual',
    status,
    received_at: '2026-07-29T04:00:00Z',
    trigger_id: 'm1',
    runs: [{ trigger_id: 'm1', trigger_name: 'run-by-hand', status, error: 'pool exhausted' }],
  });
  const listed = (...rows: ReturnType<typeof wireDelivery>[]) => ({
    deliveries: rows,
    nextCursor: null,
    error: null,
  });
  /** What the dialog's own history answers; the page's feed stays empty. */
  let history: () => unknown;

  beforeEach(() => {
    api.fireTrigger.mockReset().mockResolvedValue({ deliveryId: 'dlv-new', error: null });
    api.redeliverDelivery.mockReset().mockResolvedValue({ deliveryId: 'dlv-new', error: null });
    history = () => listed();
    api.listDeliveryPage.mockImplementation((q: { triggerId?: string }) =>
      Promise.resolve(q.triggerId === 'm1' ? history() : listed()),
    );
  });

  async function open(trigger = manual) {
    renderWithProviders(page({ triggers: [trigger], agents: [coder] }));
    fireEvent.click(screen.getByText('run-by-hand'));
    return screen.findByRole('dialog');
  }

  it('says that the run is queued and shows its delivery, busy until then', async () => {
    const dialog = await open();
    expect(await within(dialog).findByText(/^No deliveries/)).toBeInTheDocument();
    const reload = held<unknown>();
    history = () => reload.promise;

    fireEvent.click(within(dialog).getByRole('button', { name: 'Run now' }));
    expect(
      await within(dialog).findByText('run-by-hand: queued. The run starts shortly.'),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Queueing…' })).toBeDisabled();

    reload.settle(listed(wireDelivery('dlv-new', 'verified')));
    expect(
      await within(dialog).findByRole('row', { name: 'Show payload for delivery dlv-new' }),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Run now' })).toBeEnabled();
    expect(api.fireTrigger).toHaveBeenCalledTimes(1);
  });

  it('says in the dialog that the run was not queued', async () => {
    api.fireTrigger.mockResolvedValue({ deliveryId: null, error: 'the queue is full' });
    const dialog = await open();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Run now' }));
    expect(await within(dialog).findByText('run-by-hand: the queue is full')).toBeInTheDocument();
    await waitFor(() =>
      expect(within(dialog).getByRole('button', { name: 'Run now' })).toBeEnabled(),
    );
  });

  it('runs a trigger with inputs from its form, then says so in the dialog', async () => {
    const dialog = await open({
      ...manual,
      manualInputs: [{ name: 'version', type: 'text', label: 'Version', default: 'v2' }],
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Run now' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Run agent' }));
    expect(await within(dialog).findByText(/^run-by-hand: queued/)).toBeInTheDocument();
    expect(api.fireTrigger).toHaveBeenCalledWith('m1', { version: 'v2' });
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Run agent' })).toBeNull());
  });

  it('shows the delivery a redeliver made, busy until then', async () => {
    history = () => listed(wireDelivery('dlv-old', 'failed'));
    const dialog = await open();
    const old = { name: 'Show payload for delivery dlv-old' };
    fireEvent.click(await within(dialog).findByRole('row', old));
    const reload = held<unknown>();
    history = () => reload.promise;

    fireEvent.click(await within(dialog).findByRole('button', { name: 'Redeliver' }));
    await waitFor(() => expect(api.redeliverDelivery).toHaveBeenCalledWith('dlv-old', 'm1'));
    expect(within(dialog).getByRole('button', { name: 'Replaying…' })).toBeDisabled();

    reload.settle(listed(wireDelivery('dlv-new', 'verified'), wireDelivery('dlv-old', 'failed')));
    expect(
      await within(dialog).findByRole('row', { name: 'Show payload for delivery dlv-new' }),
    ).toBeInTheDocument();
    expect(within(dialog).getByText('Replayed as a new delivery.')).toBeInTheDocument();
  });
});

describe('turning a trigger on or off in its dialog', () => {
  const coder = {
    id: 'at-1',
    slug: 'coder',
    name: 'Coder',
    identityMode: 'autonomous' as const,
    canRun: true,
  };
  const props = { agents: [coder] };

  /** Opens a trigger and types a new name, unsaved. */
  async function openAndEdit() {
    const view = renderWithProviders(page(props));
    fireEvent.click(screen.getByText('on-push'));
    const dialog = await screen.findByRole('dialog');
    fireEvent.mouseDown(within(dialog).getByRole('tab', { name: 'Configuration' }), { button: 0 });
    fireEvent.change(await within(dialog).findByLabelText(/Trigger name/), {
      target: { value: 'on-push-main' },
    });
    return { ...view, dialog };
  }

  it('keeps the dialog open with the unsaved edit, and the switch follows', async () => {
    api.updateTrigger.mockReset().mockResolvedValue({ trigger: null, error: null });
    const { dialog, rerender } = await openAndEdit();
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Disable on-push' }));
    await waitFor(() => expect(nav.refresh).toHaveBeenCalled());

    expect(api.updateTrigger).toHaveBeenCalledWith('w1', { enabled: false });
    expect(screen.getByRole('dialog')).toBe(dialog);
    expect(within(dialog).getByRole('switch', { name: 'Enable on-push' })).not.toBeChecked();

    // The refreshed page brings the stored row.
    const stored = TRIGGERS.map((t) => (t.id === 'w1' ? { ...t, enabled: false } : t));
    rerender(page({ ...props, triggers: stored }));
    expect(within(dialog).getByRole('switch', { name: 'Enable on-push' })).not.toBeChecked();
    expect(within(dialog).getByText('Unsaved changes')).toBeInTheDocument();
    expect(within(dialog).getByLabelText(/Trigger name/)).toHaveValue('on-push-main');
  });

  it('puts the switch back and says why when the change is refused', async () => {
    api.updateTrigger.mockReset().mockResolvedValue({ trigger: null, error: 'not allowed' });
    const { dialog } = await openAndEdit();
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Disable on-push' }));
    expect(await within(dialog).findByText('on-push: not allowed')).toBeInTheDocument();
    expect(within(dialog).getByRole('switch', { name: 'Disable on-push' })).toBeChecked();
    expect(within(dialog).getByLabelText(/Trigger name/)).toHaveValue('on-push-main');
  });
});
