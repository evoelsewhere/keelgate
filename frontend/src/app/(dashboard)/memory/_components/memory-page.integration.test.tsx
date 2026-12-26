import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({ query: '' }));
vi.mock('next/navigation', () => ({
  usePathname: () => '/memory',
  useSearchParams: () => new URLSearchParams(nav.query),
}));

import MemoryLayout from '../layout';
import { DREAMS_OFF, REPOSITORIES, listOf, memory } from './memory-mock-data';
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

  it('is closed without the scope to read', () => {
    renderWithProviders(<MemoryLayout>content</MemoryLayout>, { scopes: ['agents:types:read'] });
    expect(screen.getByText('Forbidden')).toBeInTheDocument();
    renderWithProviders(<MemoryLayout>content</MemoryLayout>, { scopes: [READ] });
    expect(screen.getByText('content')).toBeInTheDocument();
  });
});
