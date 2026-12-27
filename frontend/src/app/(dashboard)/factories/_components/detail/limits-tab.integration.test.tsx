import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { FactoryLimitState } from '@keelgate/shared/api';

import { LimitsTab } from './limits-tab';
import { LIMIT, OFFERS, SUPPORT } from '../factories-mock-data';

const AT = `/api/agents/factories/${SUPPORT.id}/limit`;
const OPEN: FactoryLimitState = { limit: null, month_usd: 12.4, stopped: [] };
let asked: unknown[];
const saved = vi.fn();
const open = (state: FactoryLimitState, rights = SUPPORT.rights!) => {
  server.use(http.get(AT, () => HttpResponse.json(state)));
  renderWithProviders(<LimitsTab factory={{ ...SUPPORT, rights }} onSaved={saved} />);
};
const save = () => userEvent.click(screen.getByRole('button', { name: /^Save limits/ }));

beforeEach(() => {
  asked = [];
  saved.mockClear();
  server.use(
    ...Object.entries(OFFERS).map(([route, body]) =>
      http.get(route.replace('GET ', ''), () => HttpResponse.json(body as object)),
    ),
    http.put(AT, async ({ request }) => {
      const body = (await request.json()) as { limit: FactoryLimitState['limit'] };
      asked.push(body);
      return HttpResponse.json({ limit: body.limit, month_usd: 12.4, stopped: [] });
    }),
  );
});

describe('the limits of a factory', () => {
  it('starts with everything allowed, and saves what was chosen', async () => {
    open(OPEN);
    expect(await screen.findByText('$12.40 spent this month')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save limits' })).toBeDisabled();
    await userEvent.click(screen.getByRole('switch', { name: /Only some connections/ }));
    // Nothing is chosen yet, which is not the same as everything.
    expect(screen.getByText(/so its agents may use none/)).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('checkbox', { name: /github/ }));
    await userEvent.click(screen.getByRole('switch', { name: /Only some models/ }));
    await userEvent.click(
      await screen.findByRole('checkbox', { name: /Every model of anthropic/ }),
    );
    await userEvent.click(screen.getByRole('switch', { name: /Only some skill bundles/ }));
    await userEvent.click(screen.getByRole('switch', { name: /cost in a month/ }));
    expect(screen.getByRole('button', { name: 'Save limits' })).toBeDisabled();
    await userEvent.type(screen.getByRole('textbox', { name: 'US dollars a month' }), '50');
    await save();
    await waitFor(() => expect(saved).toHaveBeenCalled());
    expect(asked).toEqual([
      {
        limit: {
          connections: ['github'],
          tools: null,
          models: ['anthropic/*'],
          skills: [],
          internet: 'any',
          monthly_usd: 50,
        },
      },
    ]);
    expect(screen.getByText('$12.40 of $50.00 spent this month')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save limits' })).toBeDisabled();
  });

  it('saves a limit that stops agents only once the person has seen which', async () => {
    open({ ...LIMIT, stopped: [] });
    server.use(
      http.put(AT, async ({ request }) => {
        const body = (await request.json()) as { stop_agents?: boolean };
        asked.push(body.stop_agents);
        return body.stop_agents
          ? HttpResponse.json(LIMIT)
          : HttpResponse.json(
              { message: 'agents use more', details: { agents: LIMIT.stopped } },
              { status: 409 },
            );
      }),
    );
    await userEvent.click(await screen.findByRole('radio', { name: /None/ }));
    await save();
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByRole('link', { name: 'Writer' })).toHaveAttribute('href', '/agents/writer');
    expect(dialog.getByText(/the connection team-slack/)).toBeInTheDocument();
    expect(asked).toEqual([undefined]);
    await userEvent.click(dialog.getByRole('button', { name: 'Save and stop 1 agent' }));
    expect(await screen.findByText(/1 agent is over the limit/)).toBeInTheDocument();
    expect(asked).toEqual([undefined, true]);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('says in the dialog why a limit that stops agents was not saved', async () => {
    open({ ...LIMIT, stopped: [] });
    server.use(
      http.put(AT, async ({ request }) => {
        const body = (await request.json()) as { stop_agents?: boolean };
        return body.stop_agents
          ? HttpResponse.json({ message: 'the service did not answer' }, { status: 503 })
          : HttpResponse.json(
              { message: 'agents use more', details: { agents: LIMIT.stopped } },
              { status: 409 },
            );
      }),
    );
    await userEvent.click(await screen.findByRole('radio', { name: /None/ }));
    await save();
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Save and stop 1 agent' }));
    expect(await dialog.findByText('The service did not answer')).toBeInTheDocument();
  });

  it('keeps what was chosen and is not offered any more', async () => {
    open({
      ...LIMIT,
      limit: { ...LIMIT.limit!, connections: ['github', 'old-crm'] },
    });
    const old = await screen.findByRole('checkbox', { name: /old-crm/ });
    expect(old).toBeChecked();
    await userEvent.click(old);
    await save();
    await waitFor(() =>
      expect(asked).toEqual([{ limit: { ...LIMIT.limit, connections: ['github'] } }]),
    );
  });

  it('says why a list or the limit itself could not be read or saved', async () => {
    server.use(
      http.get('/api/agents/connectors', () =>
        HttpResponse.json({ message: 'no connections for you' }, { status: 503 }),
      ),
    );
    open(LIMIT);
    expect(await screen.findByText(/The connections did not load/)).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: /github/ })).toBeChecked();
    server.use(
      http.put(AT, () => HttpResponse.json({ message: 'host "x y" is wrong' }, { status: 400 })),
    );
    await userEvent.type(screen.getByRole('textbox', { name: 'Hosts' }), '{enter}x y');
    await save();
    expect(await screen.findByText('Host "x y" is wrong')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Hosts' })).toHaveValue('*.example.com\nx y');
  });

  it('changes nothing for who does not manage the factory', async () => {
    open(LIMIT, ['read', 'run']);
    expect(await screen.findByRole('switch', { name: /Only some connections/ })).toBeDisabled();
    expect(screen.queryByRole('button', { name: 'Save limits' })).not.toBeInTheDocument();
  });

  it('offers to try again when it did not load', async () => {
    let answers = false;
    server.use(
      http.get(AT, () =>
        answers
          ? HttpResponse.json(OPEN)
          : HttpResponse.json({ message: 'not now' }, { status: 503 }),
      ),
    );
    renderWithProviders(<LimitsTab factory={SUPPORT} onSaved={saved} />);
    expect(await screen.findByText('Limits did not load')).toBeInTheDocument();
    answers = true;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('$12.40 spent this month')).toBeInTheDocument();
  });
});
