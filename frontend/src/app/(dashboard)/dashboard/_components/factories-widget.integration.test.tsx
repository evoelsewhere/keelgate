/** Integration tests for the factories on the dashboard: what each row says, and its states. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import {
  ALERT_DESK,
  DESK,
  DESK_ACTIVITY,
  DESK_TRIGGERS,
} from '../../factories/_components/factories-mock-data';
import { ResourceProvider } from '../_hooks/use-resource';
import { FactoriesWidget } from './factories-widget';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

const LIST = '/api/agents/factories';
const answer = (path: string, body: unknown, status = 200) =>
  server.use(http.get(path, () => HttpResponse.json(body as object, { status })));
const show = (scopes?: string[]) =>
  renderWithProviders(
    <ResourceProvider>
      <FactoriesWidget period="7d" />
    </ResourceProvider>,
    { ...(scopes && { scopes }) },
  );

describe('FactoriesWidget', () => {
  // The figures stand in columns on a wide screen.
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('says what a factory works on, and leads to it', async () => {
    answer(LIST, { factories: [DESK] });
    answer(`${LIST}/${DESK.id}/activity`, DESK_ACTIVITY());
    show(['agents:types:read']);
    expect(await screen.findByText('4 in work')).toBeVisible();
    expect(screen.getByText('1 waiting')).toBeVisible();
    expect(screen.getByRole('link', { name: DESK.name })).toHaveAttribute(
      'href',
      `/factories/${DESK.id}`,
    );
  });

  it('names a fault, and never shows figures that did not load as nothing', async () => {
    answer(LIST, { factories: [ALERT_DESK] });
    answer(`${LIST}/${ALERT_DESK.id}/activity`, {}, 502);
    show(['agents:types:read']);
    expect(await screen.findByText('its figures did not load')).toBeVisible();
    expect(screen.getByText(/not applied$/)).toBeVisible();
    expect(screen.queryByText(/in work|no runs/)).toBeNull();
  });

  it('says that a factory is turned off when none of its triggers is on', async () => {
    answer(LIST, { factories: [DESK] });
    answer(`${LIST}/${DESK.id}/activity`, DESK_ACTIVITY());
    answer('/api/triggers', {
      data: { triggers: DESK_TRIGGERS.map((t) => ({ ...t, enabled: false })), stats: null },
    });
    show(['agents:types:read', 'triggers:read']);
    expect(await screen.findByText('Turned off')).toBeVisible();
    expect(await screen.findByText('4 in work')).toBeVisible();
  });

  it('keeps the figures on one line in a half width widget', async () => {
    answer(LIST, { factories: [DESK] });
    answer(`${LIST}/${DESK.id}/activity`, DESK_ACTIVITY());
    renderWithProviders(
      <ResourceProvider>
        <FactoriesWidget period="7d" size="half" />
      </ResourceProvider>,
      { scopes: ['agents:types:read'] },
    );
    expect(await screen.findByText(/^4 tickets in work, 1 waits for a reply, /)).toBeVisible();
  });

  it('says that there is none', async () => {
    answer(LIST, { factories: [] });
    show();
    expect(await screen.findByText('No factory yet')).toBeVisible();
  });
});
