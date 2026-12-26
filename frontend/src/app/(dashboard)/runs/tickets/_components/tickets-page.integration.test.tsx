/** The page of tickets against a mocked BFF. */
import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { TicketPage } from '@keelgate/shared/api';
import { buildChain, buildTickets, pageOf, withoutStages } from './tickets-mock-data';
import { buildTime } from './ticket-time-mock-data';
import { TicketsPage } from './tickets-page';

const serve = (page: TicketPage) =>
  server.use(http.get('/api/agents/runs/tickets', () => HttpResponse.json({ data: page })));

beforeEach(() => {
  server.use(
    http.get('/api/agents/runs/queue', () =>
      HttpResponse.json({
        data: [
          {
            run_id: 'run-cache',
            agent: { id: 'at-builder', slug: 'builder', name: 'Builder' },
            reason: 'agent_limit',
            since: new Date().toISOString(),
            running: 2,
            limit: 2,
            place: 1,
          },
        ],
      }),
    ),
    http.get('/api/agents/runs/:id/chain', () =>
      HttpResponse.json({ runs: buildChain(), linked_by: null }),
    ),
    http.get('/api/agents/runs/tickets/:id/time', () => HttpResponse.json({ data: buildTime() })),
  );
});

describe('TicketsPage', () => {
  it('shows who waits first, what a queued run waits for, and a stage that is not known', async () => {
    serve(pageOf(buildTickets()));
    renderWithProviders(<TicketsPage />);

    const waiting = await screen.findByRole('region', { name: 'Waiting for a person' });
    expect(within(waiting).getByText('Builder waits for a reply for 42m')).toBeVisible();
    expect(within(waiting).getByText('review, 55m')).toBeVisible();
    expect(within(waiting).getByText('$12.40')).toBeVisible();
    expect(await screen.findByText(/2 of 2 runs are at work. First in line./)).toBeVisible();
    expect(screen.getByText('3 runs, others are hidden')).toBeVisible();
    expect(screen.getByText('acme/api#88')).toBeVisible();
    expect(screen.getByText('Stage not known')).toBeVisible();
    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual([
      'Waiting for a person',
      'At work or queued',
      'Nothing running',
    ]);
  });

  it('opens a ticket with the keyboard: its links, each stage and its runs in order', async () => {
    serve(pageOf(buildTickets()));
    renderWithProviders(<TicketsPage />);

    (await screen.findByRole('button', { name: /^Open Retry a failed/ })).focus();
    await userEvent.keyboard('{Enter}');

    const open = screen.getByRole('region', { name: /^Retry a failed/ });
    expect(within(open).getByRole('link', { name: /Issue acme\/api#118/ })).toHaveAttribute(
      'href',
      'https://github.com/acme/api/issues/118',
    );
    expect(within(open).getByRole('link', { name: /Pull request acme\/api#131/ })).toBeVisible();
    expect(within(open).getByText(/^Stage build, set 3h ago/)).toBeVisible();
    expect(await within(open).findByText('Worked twice in 3 runs, 1h 45m')).toBeVisible();
    await within(open).findByRole('link', { name: 'Scoper' });
    const runs = within(open)
      .getAllByRole('listitem')
      .filter((item) => within(item).queryByRole('link'));
    expect(runs.map((r) => within(r).getByRole('link').textContent)).toEqual([
      'Scoper',
      'Builder',
      'Reviewer',
      'Builder',
      'Builder',
    ]);
    expect(within(runs[4]!).getByRole('link')).toHaveAttribute(
      'href',
      '/agents/builder/runs/run-retry',
    );
    await userEvent.click(screen.getByRole('button', { name: /^Close Retry a failed/ }));
    expect(screen.queryByRole('region', { name: /^Retry a failed/ })).not.toBeInTheDocument();
  });

  it('shows no stage without a prefix, and saves one', async () => {
    const sent: unknown[] = [];
    serve(pageOf(withoutStages(buildTickets()), { stage_prefix: '' }));
    server.use(
      http.put('/api/agent-defaults', async ({ request }) => {
        sent.push(await request.json());
        serve(pageOf(buildTickets()));
        return HttpResponse.json({ data: { repository_content: true } });
      }),
    );
    renderWithProviders(<TicketsPage />, { scopes: ['agents:runs:read', 'agents:types:write'] });

    await screen.findByText('acme/api#88');
    expect(screen.queryByText(/stage/i, { selector: 'span' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Stages' }));
    const field = screen.getByLabelText('Stage labels start with');
    expect(field).toHaveValue('');
    expect(field).toHaveAttribute('placeholder', 'stage:');
    await userEvent.type(field, 'stage:');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(sent).toEqual([{ stage_label_prefix: 'stage:' }]));
    expect(await screen.findByText('review, 55m')).toBeVisible();
  });

  it('keeps the setting from who may not change it, and shows a declared one as fixed', async () => {
    serve(pageOf(buildTickets(), { stage_prefix_declared: true }));
    const { unmount } = renderWithProviders(<TicketsPage />, { scopes: ['agents:runs:read'] });
    await screen.findByText('review, 55m');
    expect(screen.queryByRole('button', { name: 'Stages' })).not.toBeInTheDocument();
    unmount();

    renderWithProviders(<TicketsPage />, { scopes: ['agents:types:write'] });
    await userEvent.click(await screen.findByRole('button', { name: 'Stages' }));
    expect(screen.getByText('Stage labels start with stage:')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
  });

  it('goes to the next page and back', async () => {
    const all = buildTickets();
    server.use(
      http.get('/api/agents/runs/tickets', ({ request }) =>
        HttpResponse.json({
          data: new URL(request.url).searchParams.get('cursor')
            ? pageOf(all.slice(5))
            : pageOf(all.slice(0, 5), { next_cursor: 'second' }),
        }),
      ),
    );
    renderWithProviders(<TicketsPage />);

    await userEvent.click(await screen.findByRole('button', { name: 'Next' }));
    expect(await screen.findByText('acme/api#88')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }));
    expect(await screen.findByText(/^Retry a failed/)).toBeVisible();
  });

  it('says that the tickets did not load, never that there are none', async () => {
    server.use(
      http.get('/api/agents/runs/tickets', () =>
        HttpResponse.json({ message: 'failed to list the tickets' }, { status: 500 }),
      ),
    );
    renderWithProviders(<TicketsPage />);
    expect(await screen.findByText('Tickets did not load')).toBeVisible();
    expect(screen.queryByText('No tickets yet')).not.toBeInTheDocument();

    serve(pageOf([]));
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No tickets yet')).toBeVisible();
  });
});
