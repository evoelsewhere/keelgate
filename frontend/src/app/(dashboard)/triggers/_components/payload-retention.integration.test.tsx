/** Integration tests for the time delivery payloads are kept. */
import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

import { PayloadRetention } from './payload-retention';

function serve(days: number) {
  const sent: unknown[] = [];
  server.use(
    http.get('/api/trigger-retention', () =>
      HttpResponse.json({ data: { payload_days: days, is_default: days === 30 } }),
    ),
    http.put('/api/trigger-retention', async ({ request }) => {
      const body = (await request.json()) as { payload_days: number };
      sent.push(body);
      return HttpResponse.json({ data: { payload_days: body.payload_days, is_default: false } });
    }),
  );
  return sent;
}

async function enter(days: string) {
  const user = userEvent.setup();
  const input = await screen.findByLabelText('Days');
  await user.clear(input);
  await user.type(input, days);
  return user;
}

describe('PayloadRetention', () => {
  it('asks before a shorter time deletes payloads', async () => {
    const sent = serve(30);
    renderWithProviders(<PayloadRetention />);

    const user = await enter('7');
    await user.click(screen.getByRole('button', { name: 'Save days' }));
    expect(screen.getByText('Delete older payloads?')).toBeInTheDocument();
    expect(sent).toHaveLength(0);

    await user.click(screen.getByRole('button', { name: 'Keep 7 days' }));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Saved.'));
    expect(sent).toEqual([{ payload_days: 7 }]);
  });

  it('saves a longer time without asking', async () => {
    const sent = serve(7);
    renderWithProviders(<PayloadRetention />);

    const user = await enter('14');
    await user.click(screen.getByRole('button', { name: 'Save days' }));

    await waitFor(() => expect(sent).toEqual([{ payload_days: 14 }]));
    expect(screen.queryByText('Delete older payloads?')).not.toBeInTheDocument();
  });

  it('refuses a time the API does not take', async () => {
    serve(30);
    renderWithProviders(<PayloadRetention />);

    await enter('31');

    expect(screen.getByText('Enter a whole number from 1 to 30.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save days' })).toBeDisabled();
  });

  it('says why the time could not be read', async () => {
    server.use(
      http.get('/api/trigger-retention', () =>
        HttpResponse.json({ message: 'the service is away' }, { status: 502 }),
      ),
    );
    renderWithProviders(<PayloadRetention />);

    expect(await screen.findByText(/the service is away/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save days' })).not.toBeInTheDocument();
  });
});
