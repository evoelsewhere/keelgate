/** Integration tests for adding, changing and deleting a console connection. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { ConnectionsPage } from './connections-page';
import { MANAGED_CONNECTIONS } from './connections-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), refresh }),
  useSearchParams: () => new URLSearchParams(),
}));

const sent: { method: string; path: string; body: unknown }[] = [];
const record = async ({ request }: { request: Request }) => {
  sent.push({
    method: request.method,
    path: new URL(request.url).pathname,
    body: request.method === 'DELETE' ? null : await request.json(),
  });
};

beforeEach(() => {
  sent.length = 0;
  refresh.mockClear();
});

const writes = ['platform:read', 'platform:write'];

function renderPage(scopes = writes, apiAuthoring = true) {
  renderWithProviders(
    <ConnectionsPage rows={MANAGED_CONNECTIONS} error={null} apiAuthoring={apiAuthoring} />,
    { scopes },
  );
}

const open = (user: ReturnType<typeof userEvent.setup>, name: string) =>
  user.click(screen.getByRole('button', { name: `View details for ${name}` }));

describe('console connections', () => {
  it.each([
    ['without the write scope', ['platform:read'], true],
    ['in a tenant managed in files', writes, false],
  ])('offers no change %s', async (_case, scopes, apiAuthoring) => {
    const user = userEvent.setup();
    renderPage(scopes, apiAuthoring);
    expect(screen.queryByRole('button', { name: 'Add connection' })).toBeNull();
    await open(user, 'acme-api');
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
  });

  it('shows a file connection as read only', async () => {
    const user = userEvent.setup();
    renderPage();
    await open(user, 'prod-cluster');
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Managed in files')).toBeVisible();
    expect(within(dialog).queryByRole('button', { name: 'Edit' })).toBeNull();
  });

  it('adds a connection with its headers and credential', async () => {
    server.use(
      http.post('/api/connections', async (info) => {
        await record(info);
        return HttpResponse.json({ name: 'linear' }, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderPage();
    await user.click(screen.getByRole('button', { name: 'Add connection' }));
    await user.click(screen.getByRole('button', { name: 'Add connection', hidden: false }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getByText('Enter the credential.')).toBeVisible();
    await user.type(dialog.getByLabelText('Name'), 'linear');
    await user.type(dialog.getByLabelText('Host'), 'API.Linear.app');
    await user.type(dialog.getByLabelText('API key or token'), 'example-token');
    await user.click(dialog.getByRole('button', { name: 'Add header' }));
    await user.type(dialog.getByLabelText('Header 1 name'), 'Authorization');
    await user.click(dialog.getByRole('button', { name: 'Add connection' }));
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(sent[0]!.body).toEqual({
      name: 'linear',
      adapter: 'apikey',
      base_host: 'api.linear.app',
      ca_cert: '',
      config: { headers: [{ name: 'Authorization' }] },
      credential: 'example-token',
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('asks for the credential again only when the host changes', async () => {
    server.use(
      http.patch('/api/connections/:name', async (info) => {
        await record(info);
        return HttpResponse.json({ name: 'acme-api' });
      }),
    );
    const user = userEvent.setup();
    renderPage();
    await open(user, 'acme-api');
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.queryByLabelText('API key or token')).toBeNull();
    await user.type(dialog.getByLabelText('Host'), '.test');
    await user.click(dialog.getByRole('button', { name: 'Save changes' }));
    expect(dialog.getByText('Enter the credential.')).toBeVisible();
    expect(sent).toHaveLength(0);
    await user.type(dialog.getByLabelText('API key or token'), 'example-token');
    await user.click(dialog.getByRole('button', { name: 'Save changes' }));
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]!.body).toMatchObject({
      version: 3,
      base_host: 'api.acme.example.test',
      credential: 'example-token',
    });
  });

  it('never shows a credential back in an error', async () => {
    server.use(
      http.patch('/api/connections/:name', () =>
        HttpResponse.json(
          { code: 'validation_failed', message: 'credential example-token is bad' },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderPage();
    await open(user, 'acme-api');
    await user.click(screen.getByRole('button', { name: 'Replace credential' }));
    await user.type(screen.getByLabelText('New credential'), 'example-token');
    await user.click(screen.getByRole('button', { name: 'Save credential' }));
    expect(await screen.findByText('Credential [redacted] is bad.')).toBeVisible();
  });

  it('names the agents that keep a connection from being deleted', async () => {
    server.use(
      http.delete('/api/connections/:name', () =>
        HttpResponse.json(
          {
            code: 'in_use',
            message: 'agents use it',
            details: {
              agents: [{ id: '1', name: 'Issue Triager', slug: 'issue-triager' }],
              others: 2,
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderPage();
    await open(user, 'acme-api');
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    expect(await screen.findByRole('link', { name: 'Issue Triager' })).toHaveAttribute(
      'href',
      '/agents/issue-triager',
    );
    expect(screen.getByText('And 2 agents that you cannot see.')).toBeVisible();
    expect(refresh).not.toHaveBeenCalled();
  });
});
