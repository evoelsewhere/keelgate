import { beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({ query: '' }));
vi.mock('next/navigation', () => ({
  usePathname: () => '/memory',
  useSearchParams: () => new URLSearchParams(nav.query),
}));

import type { WaitingMemoriesResponse } from '@keelgate/shared/api';
import { WaitingProposalsProvider } from '../../_components/waiting-proposals';
import MemoryLayout from '../layout';
import {
  DREAMS_OFF,
  REPOSITORIES,
  WAITING_OWNERS,
  listOf,
  memory,
  waitingOf,
} from './memory-mock-data';
import { MemoryPage } from './memory-page';

const PLATFORM = 'github.com/example-org/platform';
const READ = 'agents:memories:read';

beforeEach(() => {
  nav.query = '';
  server.use(
    http.get('/api/agents/memories/dreams', () => HttpResponse.json(DREAMS_OFF)),
    http.get('/api/agents/memories/repositories', () =>
      HttpResponse.json({ repositories: REPOSITORIES }),
    ),
  );
});

/** The page in its layout, under the shell's read of what waits. */
function renderWaiting(answer: WaitingMemoriesResponse | null, scopes?: string[]) {
  server.use(
    http.get('/api/agents/memories/waiting', () =>
      answer
        ? HttpResponse.json(answer)
        : HttpResponse.json({ message: 'not available right now' }, { status: 500 }),
    ),
  );
  renderWithProviders(
    <WaitingProposalsProvider>
      <MemoryLayout>
        <MemoryPage />
      </MemoryLayout>
    </WaitingProposalsProvider>,
    scopes && { scopes },
  );
}

describe('what waits on the Memory page', () => {
  it('reads the rest of the page once, also when nothing waits', async () => {
    const asked: string[] = [];
    const note = ({ request }: { request: Request }) => asked.push(new URL(request.url).pathname);
    server.events.on('request:start', note);
    renderWaiting(waitingOf([]), [READ]);
    await screen.findByRole('row', { name: 'Open example-org/platform' });
    server.events.removeListener('request:start', note);
    expect(asked.sort()).toEqual([
      '/api/agents/memories/dreams',
      '/api/agents/memories/repositories',
      '/api/agents/memories/waiting',
    ]);
  });

  it('stands above the repositories, each owner a link to where it is decided', async () => {
    renderWaiting(waitingOf(WAITING_OWNERS));
    const waiting = within(await screen.findByRole('region', { name: 'Waiting for a decision' }));
    expect(waiting.getAllByRole('link').map((l) => l.getAttribute('href'))).toEqual([
      `/memory?repository=${encodeURIComponent(PLATFORM)}`,
      '/agents/code-reviewer?tab=memory',
      '/agents/watcher?tab=memory',
      `/memory?repository=${encodeURIComponent('gitlab.example.com/tools/release-notes')}`,
    ]);
    expect(waiting.getByText(/^3 proposals, the oldest from/)).toBeInTheDocument();
    expect(waiting.getAllByText(/Others decide/)).toHaveLength(1);
    const table = await screen.findByRole('row', { name: 'Open example-org/platform' });
    expect(
      waiting.getAllByRole('link')[0]!.compareDocumentPosition(table) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it('takes no room when nothing waits, and says when it could not be read', async () => {
    renderWaiting(waitingOf([]));
    await screen.findByRole('row', { name: 'Open example-org/platform' });
    expect(screen.queryByRole('region', { name: 'Waiting for a decision' })).toBeNull();
    cleanup();
    renderWaiting(null);
    expect(await screen.findByText(/The proposals that wait did not load/)).toBeInTheDocument();
    expect(
      await screen.findByRole('row', { name: 'Open example-org/platform' }),
    ).toBeInTheDocument();
  });

  it('folds a long list, and says how many it does not hold', async () => {
    const owners = Array.from({ length: 7 }, (_, i) => ({
      ...WAITING_OWNERS[1]!,
      agent_type_id: `at-${i}`,
      agent_name: `Agent ${i}`,
    }));
    renderWaiting(waitingOf(owners, 9));
    await userEvent.click(await screen.findByRole('button', { name: 'Show all 7' }));
    expect(screen.getByRole('link', { name: 'Agent 6' })).toBeInTheDocument();
    expect(screen.getByText(/2 more are not shown/)).toBeInTheDocument();
  });

  it('is all there is for who may read agents and no memories of repositories', async () => {
    const asked: string[] = [];
    const note = ({ request }: { request: Request }) => asked.push(new URL(request.url).pathname);
    server.events.on('request:start', note);
    renderWaiting(waitingOf(WAITING_OWNERS.slice(1, 2)), ['agents:types:code-reviewer:read']);
    expect(await screen.findByRole('link', { name: 'Code Reviewer' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add memory' })).toBeNull();
    expect(screen.queryByText('Nightly tidying')).toBeNull();
    expect(screen.queryByRole('table')).toBeNull();
    server.events.removeListener('request:start', note);
    expect(asked).toEqual(['/api/agents/memories/waiting']);
  });

  it('says that nothing waits when it is all there is', async () => {
    renderWaiting(waitingOf([]), ['agents:types:read']);
    expect(await screen.findByText('No proposal waits')).toBeInTheDocument();
  });

  it('opens for who made an agent, whose scopes do not say that they may read it', async () => {
    renderWaiting(waitingOf(WAITING_OWNERS.slice(1, 2)), ['agents:types:delegated:write']);
    expect(await screen.findByRole('link', { name: 'Code Reviewer' })).toBeInTheDocument();
    expect(screen.queryByText('Forbidden')).toBeNull();
  });

  it('stays closed for who may read neither, and a repository for who may read agents alone', async () => {
    renderWaiting(waitingOf([]), ['triggers:read']);
    expect(await screen.findByText('Forbidden')).toBeInTheDocument();
    cleanup();
    nav.query = `repository=${encodeURIComponent(PLATFORM)}`;
    renderWaiting(waitingOf([]), ['agents:types:read']);
    expect(await screen.findByText('Forbidden')).toBeInTheDocument();
  });
});

describe('MemoryPage', () => {
  it('lists the repositories with their counts and opens one', async () => {
    const push = vi.spyOn(window.history, 'pushState');
    renderWithProviders(<MemoryPage />);
    const row = await screen.findByRole('row', { name: 'Open example-org/platform' });
    expect(row).toHaveTextContent(/12/);
    await userEvent.click(row);
    expect(push).toHaveBeenCalledWith(
      null,
      '',
      `/memory?repository=${encodeURIComponent(PLATFORM)}`,
    );
    push.mockRestore();
  });

  it('shows the memories of the repository in the address', async () => {
    nav.query = `repository=${encodeURIComponent(PLATFORM)}`;
    let asked = '';
    server.use(
      http.get('/api/agents/memories', ({ request }) => {
        asked = new URL(request.url).searchParams.get('repository') ?? '';
        return HttpResponse.json(listOf([memory({ repository: PLATFORM })]));
      }),
    );
    renderWithProviders(<MemoryPage />);
    expect(await screen.findByText(memory().text)).toBeInTheDocument();
    expect(asked).toBe(PLATFORM);
    expect(screen.getByRole('heading', { name: 'example-org/platform' })).toBeInTheDocument();
  });

  it('asks for the repository of a new memory', async () => {
    let added: unknown;
    server.use(
      http.post('/api/agents/memories', async ({ request }) => {
        added = await request.json();
        return HttpResponse.json(memory({ repository: PLATFORM }), { status: 201 });
      }),
    );
    renderWithProviders(<MemoryPage />);
    await userEvent.click(screen.getByRole('button', { name: 'Add memory' }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.type(dialog.getByLabelText('What runs should know'), 'A note');
    await userEvent.click(dialog.getByRole('button', { name: 'Add memory' }));
    expect(await dialog.findByText('Write it as owner/name.')).toBeInTheDocument();
    expect(added).toBeUndefined();
    await userEvent.type(dialog.getByLabelText('Repository'), 'example-org/platform');
    await userEvent.click(dialog.getByRole('button', { name: 'Add memory' }));
    await waitFor(() =>
      expect(added).toMatchObject({ repository: 'example-org/platform', text: 'A note' }),
    );
  });

  it('turns Add off for a reader', async () => {
    renderWithProviders(<MemoryPage />, { scopes: [READ] });
    expect(await screen.findByRole('button', { name: 'Add memory' })).toBeDisabled();
  });

  it('is closed without a scope to read', () => {
    renderWithProviders(<MemoryLayout>content</MemoryLayout>, { scopes: ['agents:runs:read'] });
    expect(screen.getByText('Forbidden')).toBeInTheDocument();
    renderWithProviders(<MemoryLayout>content</MemoryLayout>, { scopes: [READ] });
    expect(screen.getByText('content')).toBeInTheDocument();
  });
});
