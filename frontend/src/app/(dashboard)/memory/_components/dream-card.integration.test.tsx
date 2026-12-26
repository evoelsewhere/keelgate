import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { DreamCard } from './dream-card';
import { DREAMS, DREAMS_OFF } from './memory-mock-data';

vi.mock('@keelgate/utils', async (original) => ({
  ...(await original<object>()),
  localTimeZone: () => 'Asia/Ho_Chi_Minh',
}));

const MODEL = 'anthropic/claude-haiku-4-5';

const serve = (answer = DREAMS) =>
  server.use(
    http.get('/api/agents/memories/dreams', () => HttpResponse.json(answer)),
    http.get('/api/models', () =>
      HttpResponse.json({
        data: [
          { id: MODEL, display_name: 'Haiku', status: 'available', capabilities: ['chat'] },
          { id: 'openai/embed', status: 'available', capabilities: ['embedding'] },
        ],
      }),
    ),
  );

afterEach(() => vi.clearAllMocks());

describe('DreamCard', () => {
  it('says that it only proposes, its settings and what the nights left', async () => {
    serve();
    renderWithProviders(<DreamCard />);
    expect(screen.getByText(/It only proposes: a person accepts each change/)).toBeInTheDocument();
    expect(await screen.findByText('01:00 each night, your time')).toBeInTheDocument();
    expect(
      screen.getByText(
        /^3 proposals, 1 answer dropped for breaking a rule, looked at 6 agents and repositories/,
      ),
    ).toBeInTheDocument();
    expect(screen.getByText('The model gave no usable answer.')).toBeInTheDocument();
    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    await userEvent.click(screen.getByRole('button', { name: 'Show the latest 4' }));
    expect(screen.getAllByRole('listitem')).toHaveLength(4);
  });

  it('is off until a person sets it up, and stores the hour in UTC', async () => {
    serve(DREAMS_OFF);
    let saved: unknown;
    server.use(
      http.put('/api/agents/memories/dreams', async ({ request }) => {
        saved = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderWithProviders(<DreamCard />);
    expect(await screen.findByText('Off')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Set up' }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('switch', { name: /Tidy memories at night/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
    expect(await dialog.findByText('Choose a model.')).toBeInTheDocument();
    expect(saved).toBeUndefined();

    await dialog.findByRole('option', { name: 'Haiku' });
    expect(dialog.queryByRole('option', { name: 'openai/embed' })).toBeNull();
    await userEvent.selectOptions(dialog.getByLabelText('Model'), MODEL);
    await userEvent.selectOptions(dialog.getByLabelText('From'), '03:00');
    await userEvent.clear(dialog.getByLabelText('Limit per night in USD'));
    await userEvent.type(dialog.getByLabelText('Limit per night in USD'), '2.5');
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(saved).toEqual({ enabled: true, model: MODEL, hour: 20, limit_usd: 2.5 }),
    );
  });

  it('offers no change to a reader', async () => {
    serve({ ...DREAMS, can_write: false });
    renderWithProviders(<DreamCard />);
    expect(await screen.findByText('On')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Change' })).toBeNull();
  });
});
