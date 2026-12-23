/** Integration tests for adding, testing and changing a console MCP server. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { McpServerDetailPage } from './mcp-server-detail-page';
import { McpServersPage } from './mcp-servers-page';
import { CONSOLE_SERVER, MOCK_SERVERS } from './mcp-mock-data';

const push = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, refresh: vi.fn(), prefetch: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => '/integrations',
}));

beforeEach(() => push.mockClear());

const writes = ['platform:read', 'platform:write'];
let tested: unknown;
const answerTest = (result: object, status = 200) =>
  server.use(
    http.post('/api/mcp-servers/test', async ({ request }) => {
      tested = await request.json();
      return HttpResponse.json(result, { status });
    }),
  );

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'Add server' }));
  const dialog = within(screen.getByRole('dialog'));
  await user.type(dialog.getByLabelText('Display name'), 'Issue tracker');
  await user.type(dialog.getByLabelText('Address'), 'https://mcp.tracker.example/mcp');
  return dialog;
}

describe('adding an MCP server', () => {
  it('is offered only with the write scope', () => {
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />, {
      scopes: ['platform:read'],
    });
    expect(screen.queryByRole('button', { name: 'Add server' })).toBeNull();
  });

  it('tests the typed values and lists the tools before saving', async () => {
    answerTest({ ok: true, tools: [{ name: 'issues.create', description: 'Open an issue.' }] });
    const user = userEvent.setup();
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />, { scopes: writes });
    const dialog = await fill(user);
    await user.click(dialog.getByRole('button', { name: 'Test connection' }));
    expect(await dialog.findByText('issues.create')).toBeVisible();
    expect(dialog.getByText('Connected. 1 tool.')).toBeVisible();
    expect(tested).toEqual({
      endpoint: 'https://mcp.tracker.example/mcp',
      auth_headers: [],
      headers: [],
    });
  });

  it('says why a test failed, then opens the added server', async () => {
    answerTest({ ok: false, reason: 'unauthorized' });
    server.use(
      http.post('/api/mcp-servers', () =>
        HttpResponse.json({ name: 'issue-tracker' }, { status: 201 }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />, { scopes: writes });
    const dialog = await fill(user);
    await user.click(dialog.getByRole('button', { name: 'Test connection' }));
    expect(await dialog.findByText('The server refused the credential.')).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Add server' }));
    await vi.waitFor(() => expect(push).toHaveBeenCalledWith('/mcp-gateway/issue-tracker'));
  });
});

describe('a console server', () => {
  const renderDetail = (scopes = writes) =>
    renderWithProviders(
      <McpServerDetailPage serverSlug="tracker" server={CONSOLE_SERVER} tools={[]} error={null} />,
      { scopes },
    );

  it('has no actions without the write scope', () => {
    renderDetail(['platform:read']);
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
  });

  it('says it is still connecting when the saved server is not known yet', async () => {
    answerTest({ code: 'resource_not_found', message: 'not found' }, 404);
    const user = userEvent.setup();
    renderDetail();
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    const dialog = within(screen.getByRole('dialog'));
    await user.click(dialog.getByRole('button', { name: 'Test connection' }));
    expect(await dialog.findByText(/^Still connecting/)).toBeVisible();
    expect(tested).toEqual({ server: 'tracker' });
  });

  it('asks for the credential again for a new host and tests only the saved server', async () => {
    const user = userEvent.setup();
    renderDetail();
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    const dialog = within(screen.getByRole('dialog'));
    const address = dialog.getByLabelText('Address');
    await user.clear(address);
    await user.type(address, 'https://other.example/mcp');
    expect(dialog.getByRole('button', { name: 'Test saved server' })).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Save changes' }));
    expect(dialog.getByText('Enter the value of each credential header.')).toBeVisible();
  });
});
