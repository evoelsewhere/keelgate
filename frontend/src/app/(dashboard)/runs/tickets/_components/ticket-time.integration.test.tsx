/** Where the time of a ticket went, against a mocked BFF. */
import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { TicketTime } from '@keelgate/shared/api';
import { buildTickets } from './tickets-mock-data';
import { buildFlagged, buildTime } from './ticket-time-mock-data';
import { TicketTimePart } from './ticket-time';

const ROUTE = '/api/agents/runs/tickets/:id/time';
const ticket = buildTickets()[0]!;

function serve(time: TicketTime) {
  const asked: string[] = [];
  server.use(
    http.get(ROUTE, ({ params }) => {
      asked.push(String(params['id']));
      return HttpResponse.json({ data: time });
    }),
  );
  return asked;
}

const lines = () => screen.getAllByRole('listitem').map((l) => l.textContent);

describe('TicketTimePart', () => {
  it('gives each part of the bar as text, and each agent with how often it worked', async () => {
    const asked = serve(buildTime());
    const { container } = renderWithProviders(<TicketTimePart ticket={ticket} />);

    expect(screen.getByRole('status', { name: 'Loading where the time went' })).toBeVisible();
    expect(
      await screen.findByText('5h 30m from the first run to the end of the last'),
    ).toBeVisible();
    expect(lines()).toEqual([
      'Working2h 30m45%',
      'Open without work1h 35m29%',
      'Queued or starting10m3%',
      'Between runs1h 15m23%',
      'ScoperWorked once, 20m',
      'BuilderWorked twice in 3 runs, 1h 45m',
      'ReviewerWorked once, 25m',
    ]);
    const bar = container.querySelectorAll<HTMLElement>('[data-part]');
    expect([...bar].map((p) => p.dataset['part'])).toEqual([
      'working',
      'idle',
      'queued',
      'between',
    ]);
    expect(asked).toEqual(['retry']);
    expect(screen.queryByText(/hidden/i)).not.toBeInTheDocument();
  });

  it('says what stands out, and that runs are hidden', async () => {
    serve(buildFlagged({ others_hidden: true }));
    renderWithProviders(<TicketTimePart ticket={ticket} />);

    expect(await screen.findByText('Builder came back to this ticket 3 times.')).toBeVisible();
    expect(
      screen.getByText(
        'For more than half of the time no run that you may see was open: 1d 19h of 2d.',
      ),
    ).toBeVisible();
    expect(screen.getByText(/^Counted from the 7 runs you may see/)).toBeVisible();
  });

  it('says that the time did not load, and keeps what it showed when a later read fails', async () => {
    const fail = () => server.use(http.get(ROUTE, () => HttpResponse.json({}, { status: 500 })));
    fail();
    const { rerender } = renderWithProviders(<TicketTimePart ticket={ticket} />);
    const alert = await screen.findByRole('alert');
    expect(within(alert).getByText('The time could not be loaded.')).toBeVisible();

    serve(buildTime());
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText(/^5h 30m/)).toBeVisible();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    fail();
    rerender(<TicketTimePart ticket={{ ...ticket, runs: 6 }} />);
    expect(await screen.findByText(/^This may be out of date/)).toBeVisible();
    expect(screen.getByText(/^5h 30m/)).toBeVisible();
  });
});
