import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import userEvent from '@testing-library/user-event';
import { screen, waitFor } from '@testing-library/react';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';
import { AnalyticsPrincipalsTable } from './analytics-principals-table';
import { stubViewport } from './viewport-stub';
import type { AnalyticsPrincipalsPageResponse, PrincipalUsageRow } from '../../_types';

/**
 * Integration tests for AnalyticsPrincipalsTable — the admin Principals list.
 *
 * Covers the "whole row is clickable" behaviour: rows navigate via the
 * DataTable's onRowClick (router.push) rather than a <Link> nested in the
 * user cell. next/navigation is vi.mock'd so router.push is a spy.
 *
 * The app-level DataTable wrapper (src/components/data-table.tsx) reads
 * column-visibility preferences via usePreferences(), so a <PreferencesProvider>
 * ancestor is required — same requirement as PrincipalUsageView's tests.
 */

vi.mock('next/navigation', () => ({
  useRouter: vi.fn(),
}));

import { useRouter } from 'next/navigation';

function renderTable(totalSpend: number | null = null) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <AnalyticsPrincipalsTable days={30} totalSpend={totalSpend} />
    </PreferencesProvider>,
  );
}

function principalRow(overrides: Partial<PrincipalUsageRow> = {}): PrincipalUsageRow {
  return {
    principal_id: 'principal-1',
    principal_type: 'HUMAN',
    request_count: 10,
    total_tokens: 100,
    prompt_tokens: 60,
    completion_tokens: 40,
    cache_read_tokens: 0,
    cache_creation_tokens: 0,
    estimated_cost_usd: 0.5,
    error_rate: 0,
    avg_latency_ms: 120,
    last_active_at: '2026-07-01T00:00:00Z',
    email: null,
    display_name: null,
    ...overrides,
  };
}

function pageResponse(data: PrincipalUsageRow[]): AnalyticsPrincipalsPageResponse {
  return { data, total: data.length, page: 1, limit: 20 };
}

function mockPrincipalsList(data: PrincipalUsageRow[]) {
  server.use(http.get('/api/analytics/principals', () => HttpResponse.json(pageResponse(data))));
}

afterEach(() => vi.restoreAllMocks());

describe('AnalyticsPrincipalsTable — row click navigation', () => {
  beforeEach(() => stubViewport(true));

  it('navigates to the drill-down page for the clicked row, with no query params', async () => {
    const push = vi.fn();
    vi.mocked(useRouter).mockReturnValue({ push } as unknown as ReturnType<typeof useRouter>);

    mockPrincipalsList([
      principalRow({
        principal_id: 'dev-user-1',
        display_name: 'Dev User',
        email: 'dev@local.keelgate.evoelsewhere.asia',
      }),
    ]);

    renderTable();

    const nameCell = await screen.findByText('Dev User');

    const user = userEvent.setup();
    await user.click(nameCell);

    expect(push).toHaveBeenCalledTimes(1);
    // Only principal_id is carried — no display_name/email query params (see
    // page.tsx, which now resolves identity server-side instead).
    expect(push).toHaveBeenCalledWith('/model-gateway/analytics/principals/dev-user-1');
  });

  it('navigates using principal_id when display_name/email are absent', async () => {
    const push = vi.fn();
    vi.mocked(useRouter).mockReturnValue({ push } as unknown as ReturnType<typeof useRouter>);

    mockPrincipalsList([principalRow({ principal_id: 'service-account-7' })]);

    renderTable();

    const cell = await screen.findByText('service-account-7');

    const user = userEvent.setup();
    await user.click(cell);

    expect(push).toHaveBeenCalledWith('/model-gateway/analytics/principals/service-account-7');
  });

  it('clicking a different cell in the same row still navigates (whole row is the click target)', async () => {
    const push = vi.fn();
    vi.mocked(useRouter).mockReturnValue({ push } as unknown as ReturnType<typeof useRouter>);

    mockPrincipalsList([
      principalRow({ principal_id: 'dev-user-2', display_name: 'Another Dev', request_count: 42 }),
    ]);

    renderTable();

    // Click the requests-count cell, not the user cell — the whole <tr> is
    // the click target, not just the name.
    const requestsCell = await screen.findByText('42');

    const user = userEvent.setup();
    await user.click(requestsCell);

    expect(push).toHaveBeenCalledWith('/model-gateway/analytics/principals/dev-user-2');
  });

  it('does not render a nested link in the user cell', async () => {
    vi.mocked(useRouter).mockReturnValue({
      push: vi.fn(),
    } as unknown as ReturnType<typeof useRouter>);

    mockPrincipalsList([
      principalRow({ principal_id: 'dev-user-1', display_name: 'Dev User', email: 'dev@x.com' }),
    ]);

    renderTable();

    await screen.findByText('Dev User');

    // Previously the user cell wrapped its content in its own <Link>; now
    // the whole row is the interactive element and the cell is plain text.
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it('exposes a screen-reader hint that the row is clickable', async () => {
    vi.mocked(useRouter).mockReturnValue({
      push: vi.fn(),
    } as unknown as ReturnType<typeof useRouter>);

    mockPrincipalsList([principalRow({ principal_id: 'dev-user-1', display_name: 'Dev User' })]);

    renderTable();

    await screen.findByText('Dev User');

    // The new DataTable places the accessible label on the row element's
    // aria-label attribute (rowLabel prop) rather than in a hidden span.
    await waitFor(() =>
      expect(screen.getByRole('row', { name: 'View full usage' })).toBeInTheDocument(),
    );
  });
});

describe('AnalyticsPrincipalsTable — narrow screen', () => {
  beforeEach(() => stubViewport(false));

  it('shows one card per user instead of a table, with the cost and the figures', async () => {
    mockPrincipalsList([
      principalRow({
        principal_id: 'dev-user-1',
        display_name: 'Dev User',
        email: 'dev@x.com',
        request_count: 1234,
        estimated_cost_usd: 12.5,
      }),
    ]);
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);

    renderTable();

    expect(await screen.findByText('Dev User')).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('dev@x.com')).toBeInTheDocument();
    expect(screen.getByText('1,234')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'View full usage for Dev User' }),
    ).toBeInTheDocument();
  });

  it('opens the drill-down when a card is tapped', async () => {
    const push = vi.fn();
    vi.mocked(useRouter).mockReturnValue({ push } as unknown as ReturnType<typeof useRouter>);
    mockPrincipalsList([principalRow({ principal_id: 'dev-user-2', display_name: 'Another Dev' })]);

    renderTable();

    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'View full usage for Another Dev' }),
    );

    expect(push).toHaveBeenCalledWith('/model-gateway/analytics/principals/dev-user-2');
  });

  it('names an agent by the name in its principal id', async () => {
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    mockPrincipalsList([
      principalRow({
        principal_id: 'agent:example/ci-bot',
        principal_type: 'AGENT',
      }),
    ]);

    renderTable();

    expect(await screen.findByText('ci-bot')).toBeInTheDocument();
  });

  it('offers a sort control that asks the server for the chosen order', async () => {
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    const urls: string[] = [];
    server.use(
      http.get('/api/analytics/principals', ({ request }) => {
        urls.push(request.url);
        return HttpResponse.json(pageResponse([principalRow()]));
      }),
    );

    renderTable();
    await screen.findByRole('button', { name: /View full usage/ });

    const user = userEvent.setup();
    await user.selectOptions(screen.getByRole('combobox', { name: 'Sort by' }), 'requests');

    await waitFor(() => expect(urls.some((u) => u.includes('sort_by=requests'))).toBe(true));
  });
});

describe('AnalyticsPrincipalsTable — columns', () => {
  beforeEach(() => stubViewport(true));

  it('names the caller with its type and id, and its share of the spend', async () => {
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    mockPrincipalsList([
      principalRow({
        principal_id: 'agent:example/ci-bot',
        principal_type: 'AGENT',
        estimated_cost_usd: 25,
      }),
    ]);

    renderTable(100);

    expect(await screen.findByText('ci-bot')).toBeInTheDocument();
    expect(screen.getByText('Agent')).toBeInTheDocument();
    expect(screen.getByText('agent:example/ci-bot')).toBeInTheDocument();
    expect(screen.getByText('25%')).toBeInTheDocument();
    for (const header of ['Caller', 'Requests', 'Tokens', 'Spend', 'Errors', 'Latency']) {
      expect(screen.getByRole('columnheader', { name: new RegExp(header) })).toBeInTheDocument();
    }
    // The split of tokens waits in the columns menu.
    expect(screen.queryByRole('columnheader', { name: /Input|Output|Cache/ })).toBeNull();
  });
});

describe('AnalyticsPrincipalsTable: a person without a request in the period', () => {
  it.each([
    ['the table', true],
    ['a card', false],
  ])('is said to have none on %s', async (_, wide) => {
    stubViewport(wide);
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    // The route adds them with an empty time.
    mockPrincipalsList([principalRow({ display_name: 'Quiet', last_active_at: '' })]);
    renderTable();
    expect(await screen.findByText('Not in this period')).toBeInTheDocument();
    expect(screen.queryByText('Invalid Date')).not.toBeInTheDocument();
  });
});

describe('AnalyticsPrincipalsTable: a search over more than one page', () => {
  it.each([
    ['the table', true],
    ['cards', false],
  ])('says on %s that it reads this page alone', async (_, wide) => {
    stubViewport(wide);
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    server.use(
      http.get('/api/analytics/principals', () =>
        HttpResponse.json({ ...pageResponse([principalRow({ display_name: 'Ada' })]), total: 40 }),
      ),
    );
    renderTable();
    await screen.findByText('Ada');
    await userEvent.type(screen.getByPlaceholderText('Search this page…'), 'Grace');
    expect(
      await screen.findByText('No caller on this page matches your search.'),
    ).toBeInTheDocument();
    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument();
  });

  it('covers every caller when one page holds them', async () => {
    stubViewport(true);
    vi.mocked(useRouter).mockReturnValue({ push: vi.fn() } as unknown as ReturnType<
      typeof useRouter
    >);
    mockPrincipalsList([principalRow({ display_name: 'Ada' })]);
    renderTable();
    await screen.findByText('Ada');
    expect(screen.getByPlaceholderText('Search callers…')).toBeInTheDocument();
  });
});
