import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { FactoryActivity, RepositoryImport, Trigger } from '@keelgate/shared/api';

const nav = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/factories',
  useSearchParams: () => new URLSearchParams(),
}));

import { FactoriesPage } from './factories-page';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  DESK_ACTIVITY,
  DESK_TRIGGERS,
  NO_ACTIVITY,
  RELEASE_NOTES,
  triggerOf,
} from './factories-mock-data';

function serve(list: RepositoryImport[], triggers: Trigger[] = DESK_TRIGGERS) {
  const activities: Record<string, FactoryActivity> = Object.fromEntries(
    list.map((f) => [f.id, f.id === DESK.id ? DESK_ACTIVITY() : NO_ACTIVITY(f)]),
  );
  server.use(
    http.get('/api/agents/repository-imports', () => HttpResponse.json({ imports: list })),
    http.get('/api/agents/repository-imports/:id/activity', ({ params }) =>
      HttpResponse.json(activities[String(params['id'])]),
    ),
    http.get('/api/triggers', () => HttpResponse.json({ data: { triggers, stats: null } })),
  );
}

const card = async (name: string) =>
  within((await screen.findByRole('link', { name })).closest('li')!);

describe('FactoriesPage', () => {
  beforeEach(() => nav.push.mockClear());
  afterEach(() => vi.restoreAllMocks());

  it('gives each factory a row with its state, what it does and its figures', async () => {
    serve(
      [DESK, ALERT_DESK, BROKEN, RELEASE_NOTES],
      [...DESK_TRIGGERS, triggerOf('tag-pushed', 'writer', { enabled: false })],
    );
    renderWithProviders(<FactoriesPage />);

    const desk = await card('Issue desk');
    expect(desk.getByText('In step')).toBeInTheDocument();
    expect(
      desk.getByText('Takes an issue to a pull request that is ready to merge.'),
    ).toBeVisible();
    expect(desk.getByText('example-org/issue-desk')).toBeInTheDocument();
    expect(await desk.findByText('$41.20')).toBeInTheDocument();
    const figures = desk.getByRole('group', { name: 'Figures' });
    expect(figures).toHaveTextContent(
      'Tickets in work4Wait for a reply1Runs, 7 days168Spend, 7 days$41.20',
    );
    expect(desk.getByRole('link', { name: 'Issue desk' })).toHaveAttribute(
      'href',
      `/factories/${DESK.id}`,
    );
    expect((await card('Alert desk')).getByText('2 of 4 parts not applied')).toBeInTheDocument();
    expect((await card('Docs desk')).getByText('Not synced')).toBeInTheDocument();
    expect((await card('Release notes')).getByText('Turned off')).toBeInTheDocument();
  });

  it('opens a factory by a press anywhere on its row', async () => {
    serve([DESK]);
    renderWithProviders(<FactoriesPage />);
    await userEvent.click(await screen.findByText('example-org/issue-desk'));
    expect(nav.push).toHaveBeenCalledWith(`/factories/${DESK.id}`);
  });

  it('says what a factory is where there is none, and offers the import once', async () => {
    serve([]);
    renderWithProviders(<FactoriesPage />);
    expect(await screen.findByText('No factories yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Import factory' })).toHaveLength(1);
  });

  it('says that the list did not load, and reads it again', async () => {
    server.use(
      http.get('/api/triggers', () => HttpResponse.json({}, { status: 403 })),
      http.get('/api/agents/repository-imports', () =>
        HttpResponse.json({ message: 'the service did not answer' }, { status: 503 }),
      ),
    );
    renderWithProviders(<FactoriesPage />);
    expect(screen.getByRole('status', { name: 'Loading factories' })).toBeInTheDocument();
    expect(await screen.findByRole('alert')).toHaveTextContent('The service did not answer');
    serve([DESK]);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('link', { name: 'Issue desk' })).toBeInTheDocument();
  });

  it('keeps a row whose figures cannot be read', async () => {
    serve([DESK]);
    server.use(
      http.get('/api/agents/repository-imports/:id/activity', () =>
        HttpResponse.json({}, { status: 500 }),
      ),
    );
    renderWithProviders(<FactoriesPage />);
    const desk = await card('Issue desk');
    expect(await desk.findAllByText('–')).toHaveLength(4);
  });
});
