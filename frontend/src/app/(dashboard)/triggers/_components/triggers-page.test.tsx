import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn(), search: '' }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ refresh: nav.refresh, replace: nav.replace }),
  usePathname: () => '/triggers',
  useSearchParams: () => new URLSearchParams(nav.search),
}));
const api = vi.hoisted(() => ({ listDeliveryPage: vi.fn(), getDelivery: vi.fn() }));
vi.mock('../_services/triggers-api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../_services/triggers-api')>()),
  ...api,
}));
api.listDeliveryPage.mockResolvedValue({ deliveries: [], nextCursor: null, error: null });

import { TriggersPage } from './triggers-page';
import type { SourceRow } from '../_types';
import { makeTrigger } from '../_types/fixtures';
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

beforeEach(() => {
  mockViewport(true);
  nav.search = '';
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
    nav.search = 'source=slack-example-org';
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
    window.history.replaceState(null, '', '/triggers?window=7d&attention=1');
    nav.search = 'window=7d&attention=1';
    renderWithProviders(page({ triggers: FAILING, range: '7d' }));
    expect(screen.queryByText('on-push')).toBeNull();
    press();
    expect(window.location.search).toBe('?window=7d');
  });

  it('switches from the Deliveries tab to the triggers it lists', async () => {
    nav.search = 'tab=deliveries';
    renderWithProviders(page({ triggers: FAILING }));
    press();
    expect(await screen.findByText('nightly-sync')).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: 'Triggers' })).toHaveAttribute('aria-selected', 'true');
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
    nav.search = 'tab=deliveries';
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

describe('the delivery filters', () => {
  it('offer a way back when they leave no delivery', async () => {
    nav.search = 'tab=deliveries';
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
    nav.search = 'tab=deliveries';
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
    nav.search = 'trigger=c1';
    renderPage();
    expect(screen.getByRole('dialog')).toHaveTextContent('answer-mentions');
  });

  it('opens nothing for a trigger it does not know', () => {
    nav.search = 'trigger=gone';
    renderPage();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('opens the delivery named by ?delivery= by id, whatever the page range', async () => {
    nav.search = 'tab=deliveries&delivery=dlv-old';
    api.getDelivery.mockResolvedValue({ delivery: raw('dlv-old'), error: null });
    renderPage();
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('Delivery dlv-old'));
    expect(api.getDelivery).toHaveBeenCalledWith('dlv-old');
    expect(api.listDeliveryPage).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('tab', { name: 'Deliveries', hidden: true })).toHaveAttribute(
      'aria-selected',
      'true',
    );
  });

  it('says so when the linked delivery cannot be fetched', async () => {
    nav.search = 'tab=deliveries&delivery=dlv-gone';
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
