import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { setViewportWidth } from '@keelgate/test-utils/viewport';
import type { Factory, FactoryActivity, Trigger } from '@keelgate/shared/api';

const nav = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/factories',
  useSearchParams: () => new URLSearchParams(),
}));

import { StaticPermissionsProvider } from '../../_components/permissions-provider';
import { FactoriesPage } from './factories-page';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  DESK_ACTIVITY,
  GENERAL,
  SUPPORT,
  DESK_TRIGGERS,
  NO_ACTIVITY,
  RELEASE_NOTES,
  triggerOf,
} from './factories-mock-data';

function serve(list: Factory[], triggers: Trigger[] = DESK_TRIGGERS) {
  const activities: Record<string, FactoryActivity> = Object.fromEntries(
    list.map((f) => [f.id, f.id === DESK.id ? DESK_ACTIVITY() : NO_ACTIVITY(f)]),
  );
  server.use(
    http.get('/api/agents/factories', () => HttpResponse.json({ factories: list })),
    http.get('/api/agents/factories/:id/activity', ({ params }) =>
      HttpResponse.json(activities[String(params['id'])]),
    ),
    http.get('/api/triggers', () => HttpResponse.json({ data: { triggers, stats: null } })),
  );
}

const row = (name: string) => screen.findByRole('row', { name: `Open ${name}` });

describe('FactoriesPage', () => {
  beforeEach(() => {
    nav.push.mockClear();
    setViewportWidth(1280);
  });
  afterEach(() => vi.restoreAllMocks());

  it('gives each factory a row with its state, its team and its figures', async () => {
    serve(
      [DESK, ALERT_DESK, BROKEN, RELEASE_NOTES],
      [...DESK_TRIGGERS, triggerOf('tag-pushed', 'writer', { enabled: false })],
    );
    renderWithProviders(<FactoriesPage />);

    const desk = within(await row('Issue desk'));
    expect(desk.getByText('In step')).toBeInTheDocument();
    expect(
      desk.getByText('Takes an issue to a pull request that is ready to merge.'),
    ).toBeInTheDocument();
    expect(await desk.findByText('$41.20')).toBeInTheDocument();
    expect(desk.getByText('168')).toBeInTheDocument();
    expect(desk.getByText('1 waits')).toBeInTheDocument();
    expect(desk.getByRole('img', { name: /^\d+ agents: / })).toBeInTheDocument();
    expect(within(await row('Alert desk')).getByText('2 of 4 not applied')).toBeVisible();
    expect(within(await row('Docs desk')).getByText('Not synced')).toBeVisible();
    expect(await within(await row('Release notes')).findByText('Turned off')).toBeVisible();
  });

  it('sums the figures above the list, and says when one is missing from them', async () => {
    serve([DESK, ALERT_DESK]);
    renderWithProviders(<FactoriesPage />);
    const strip = await screen.findByLabelText('Factory figures');
    await waitFor(() => expect(strip).toHaveTextContent('Tickets in work41 waits for a reply'));
    expect(strip).toHaveTextContent('Spend$41.20$0.25 a run');

    cleanup();
    serve([DESK, ALERT_DESK]);
    server.use(
      http.get(`/api/agents/factories/${ALERT_DESK.id}/activity`, () =>
        HttpResponse.json({}, { status: 500 }),
      ),
    );
    renderWithProviders(<FactoriesPage />);
    await waitFor(() =>
      expect(screen.getByLabelText('Factory figures')).toHaveTextContent(
        'Spend$41.20without 1 factory',
      ),
    );
  });

  it('narrows the list by a filter and a search, and clears both', async () => {
    serve([DESK, ALERT_DESK, BROKEN]);
    renderWithProviders(<FactoriesPage />);
    await userEvent.click(await screen.findByRole('button', { name: /^In work/, pressed: false }));
    expect(await row('Issue desk')).toBeInTheDocument();
    expect(screen.queryByText('Docs desk')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /^All/, pressed: false }));
    // An agent's name finds the factory it works in.
    await userEvent.type(screen.getByLabelText('Search factories…'), 'triage');
    expect(await row('Alert desk')).toBeInTheDocument();
    expect(screen.queryByText('Docs desk')).toBeNull();
    await userEvent.clear(screen.getByLabelText('Search factories…'));
    expect(await row('Docs desk')).toBeInTheDocument();
  });

  it('lists a factory of the console and General, which nothing can sync', async () => {
    serve([DESK, SUPPORT, GENERAL]);
    renderWithProviders(<FactoriesPage />);
    const support = within(await row('Support'));
    expect(support.getByText('Ready')).toBeInTheDocument();
    expect(support.queryByRole('button', { name: /^Sync/ })).not.toBeInTheDocument();
    expect(within(await row('General')).getByRole('img', { name: '1 agent: notes' })).toBeVisible();
    await userEvent.click(support.getByRole('button', { name: 'More actions for Support' }));
    expect(await screen.findByRole('menuitem', { name: 'Agents' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Repository' })).not.toBeInTheDocument();
  });

  it('opens a factory by a press on its row, and syncs it without opening it', async () => {
    serve([DESK]);
    const synced = vi.fn();
    server.use(
      http.post(`/api/agents/repository-imports/${DESK.id}/apply`, () => {
        synced();
        return HttpResponse.json(
          { message: 'a sync of this repository is running' },
          { status: 409 },
        );
      }),
    );
    renderWithProviders(<FactoriesPage />);
    await userEvent.click(
      within(await row('Issue desk')).getByRole('button', { name: 'Sync Issue desk now' }),
    );
    expect(synced).toHaveBeenCalledOnce();
    expect(nav.push).not.toHaveBeenCalled();
    expect(await screen.findByText(/^Issue desk did not sync: /)).toBeInTheDocument();
    await userEvent.click(await row('Issue desk'));
    expect(nav.push).toHaveBeenCalledWith(`/factories/${DESK.id}`);
  });

  it('lets who manages one factory sync that one', async () => {
    serve([DESK, { ...BROKEN, rights: ['read'] }]);
    renderWithProviders(<FactoriesPage />, { scopes: [`factories:${DESK.id}:manage`] });
    const sync = async (name: string) =>
      within(await row(name)).getByRole('button', { name: `Sync ${name} now` });
    expect(await sync('Issue desk')).toBeEnabled();
    expect(await sync('Docs desk')).toBeDisabled();
  });

  it('is a list of cards on a narrow screen, each a control of its own', async () => {
    setViewportWidth(375);
    serve([DESK]);
    renderWithProviders(<FactoriesPage />);
    await userEvent.click(await screen.findByRole('button', { name: 'Open Issue desk' }));
    expect(nav.push).toHaveBeenCalledWith(`/factories/${DESK.id}`);
  });

  it('says what a factory is where there is none, and offers the import once', async () => {
    serve([]);
    renderWithProviders(<FactoriesPage />);
    expect(await screen.findByText('No factories yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'New factory' })).toHaveLength(1);
    expect(screen.getAllByRole('button', { name: 'Import' })).toHaveLength(1);
  });

  it('makes a factory, says why one was refused, and opens the new one', async () => {
    serve([DESK]);
    const sent: unknown[] = [];
    server.use(
      http.post('/api/agents/factories', async ({ request }) => {
        sent.push(await request.json());
        return sent.length === 1
          ? HttpResponse.json({ message: 'another factory has this name' }, { status: 409 })
          : HttpResponse.json({ ...SUPPORT, id: 'factory-new' }, { status: 201 });
      }),
    );
    const readSession = vi.fn();
    renderWithProviders(
      <StaticPermissionsProvider scopes={['factories:create']} refresh={readSession}>
        <FactoriesPage />
      </StaticPermissionsProvider>,
    );
    await userEvent.click(await screen.findByRole('button', { name: 'New factory' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByRole('button', { name: 'Create factory' })).toBeDisabled();
    await userEvent.type(dialog.getByLabelText(/^Name/), ' Support ');
    await userEvent.type(dialog.getByLabelText('Description'), 'Answers questions.');
    await userEvent.click(dialog.getByRole('button', { name: 'Create factory' }));
    expect(await dialog.findByText('Another factory has this name')).toBeInTheDocument();
    expect(nav.push).not.toHaveBeenCalled();
    await userEvent.click(dialog.getByRole('button', { name: 'Create factory' }));
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith('/factories/factory-new'));
    // It gave the person rights that the session does not say yet.
    expect(readSession).toHaveBeenCalledOnce();
    expect(sent[1]).toEqual({ name: 'Support', description: 'Answers questions.' });
  });

  it('says that the list did not load, and reads it again', async () => {
    server.use(
      http.get('/api/triggers', () => HttpResponse.json({}, { status: 403 })),
      http.get('/api/agents/factories', () =>
        HttpResponse.json({ message: 'the service did not answer' }, { status: 503 }),
      ),
    );
    renderWithProviders(<FactoriesPage />);
    expect(screen.getByRole('status', { name: 'Loading factories' })).toBeInTheDocument();
    expect(await screen.findByRole('alert')).toHaveTextContent('The service did not answer');
    serve([DESK]);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await row('Issue desk')).toBeInTheDocument();
  });

  it('keeps a row whose figures cannot be read', async () => {
    serve([DESK]);
    server.use(
      http.get('/api/agents/factories/:id/activity', () => HttpResponse.json({}, { status: 500 })),
    );
    renderWithProviders(<FactoriesPage />);
    expect(await within(await row('Issue desk')).findAllByText('–')).toHaveLength(3);
  });
});
