/** Integration tests for changing a console integration, with the BFF served by MSW. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { IntegrationDetailPage } from './integration-detail-page';
import {
  CONNECTING_GITHUB,
  CONSOLE_GITHUB,
  fromForm,
  GITHUB,
  membersPage,
  type MockIntegration,
} from './integrations-mock-data';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

const NAME = CONSOLE_GITHUB.integration.name;
/** The webhook source of the mock integration is the last part of its webhook address. */
const SOURCE_ID = CONSOLE_GITHUB.integration.webhook_path.split('/').pop();

let writes: { method: string; path: string; body: unknown }[];

function serve(mock: MockIntegration = CONSOLE_GITHUB) {
  const record = async (request: Request) => {
    const text = await request.text();
    writes.push({
      method: request.method,
      path: new URL(request.url).pathname,
      body: text ? JSON.parse(text) : null,
    });
  };
  server.use(
    http.get('/api/integrations/:name', () => HttpResponse.json({ data: mock.integration })),
    http.get('/api/integrations/:name/members', ({ request }) =>
      HttpResponse.json({ data: membersPage(mock, new URL(request.url).searchParams) }),
    ),
    http.put('/api/integrations/:name', async ({ request }) => {
      await record(request);
      return HttpResponse.json({ data: { ...mock.integration, display_name: 'Acme' } });
    }),
    http.put('/api/integrations/:name/credentials', async ({ request }) => {
      await record(request);
      return HttpResponse.json({ data: mock.integration });
    }),
    http.delete('/api/integrations/:name', async ({ request }) => {
      await record(request);
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('/api/triggers', () =>
      HttpResponse.json({
        data: {
          triggers: [
            { id: 't1', name: 'Review pull requests', source_id: SOURCE_ID },
            { id: 't2', name: 'Another source', source_id: 'other' },
          ],
          stats: null,
        },
      }),
    ),
    http.get('/api/agents/types', () =>
      HttpResponse.json({
        data: [
          { id: 'a1', name: 'Reviewer', connectors: [{ connection: NAME, actions: [] }] },
          { id: 'a2', name: 'Tool user', mcp_tools: [`mcp:${NAME}:get_issue:use`] },
          { id: 'a3', name: 'Unrelated', connectors: [] },
        ],
      }),
    ),
  );
}

const open = (options?: Parameters<typeof renderWithProviders>[1]) =>
  renderWithProviders(<IntegrationDetailPage name={NAME} />, options);
const press = async (name: string) => userEvent.click(await screen.findByRole('button', { name }));

beforeEach(() => {
  writes = [];
  push.mockReset();
});

describe('a console integration', () => {
  it('says where it is managed and links to the app on GitHub', async () => {
    serve();
    open();

    expect(await screen.findByText(/^Added in the console on/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'App settings on GitHub' })).toHaveAttribute(
      'href',
      CONSOLE_GITHUB.integration.console!.settings_url,
    );
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible();
  });

  it.each([
    ['a reader', { scopes: ['platform:integrations:read'] }],
    ['a tenant managed in files', { apiAuthoring: false }],
  ])('offers no action to %s', async (_who, options) => {
    serve();
    open(options);

    expect(await screen.findByRole('heading', { name: 'example-org' })).toBeVisible();
    for (const name of ['Edit', 'Disconnect', 'Replace private key', 'Replace webhook secret']) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
    }
  });

  it('offers no action for one declared in a file, and says where it is from', async () => {
    serve(GITHUB);
    open();

    expect(
      await screen.findByText('Managed in files, in github.com/example-org/platform-config'),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
  });

  it('saves the settings with the version it read', async () => {
    serve();
    open();
    await press('Edit');
    await userEvent.clear(screen.getByLabelText('Display name'));
    await userEvent.type(screen.getByLabelText('Display name'), 'Acme');
    await userEvent.click(screen.getByRole('switch', { name: /Account linking/ }));
    await press('Save changes');

    expect(await screen.findByRole('heading', { name: 'Acme' })).toBeVisible();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(writes).toEqual([
      {
        method: 'PUT',
        path: `/api/integrations/${NAME}`,
        body: {
          version: 3,
          display_name: 'Acme',
          tools: true,
          feedback: true,
          account_linking: false,
        },
      },
    ]);
  });

  it('says that someone else changed it', async () => {
    serve();
    server.use(
      http.put('/api/integrations/:name', () =>
        HttpResponse.json(
          {
            code: 'conflict',
            message: 'the integration changed since it was read; reload it and try again',
          },
          { status: 409 },
        ),
      ),
    );
    open();
    await press('Edit');
    await press('Save changes');

    expect(
      await screen.findByText(
        'The integration changed since it was read; reload it and try again. Close this window and open it again.',
      ),
    ).toBeVisible();
  });

  it.each([
    [
      'Replace private key',
      'New private key',
      'Save key',
      'private_key',
      '-----BEGIN KEY----- marker',
    ],
    [
      'Replace webhook secret',
      'New webhook secret',
      'Save secret',
      'webhook_secret',
      'marker-secret-of-16-or-more',
    ],
    [
      'Set comment account',
      'Token of the account',
      'Save token',
      'comment_token',
      'github_pat_marker',
    ],
  ])('%s sends it once and keeps nothing of it', async (action, label, save, field, value) => {
    serve();
    open();
    await press(action);
    await userEvent.type(screen.getByLabelText(label), value);
    await press(save);

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(writes).toEqual([
      {
        method: 'PUT',
        path: `/api/integrations/${NAME}/credentials`,
        body: { version: 3, [field]: value },
      },
    ]);
    expect(document.body.innerHTML).not.toContain('marker');
    for (const input of document.querySelectorAll('input, textarea')) {
      expect((input as HTMLInputElement).value).not.toContain('marker');
    }
  });

  it('names the account that posts comments and removes its token', async () => {
    const { integration } = CONSOLE_GITHUB;
    serve({
      ...CONSOLE_GITHUB,
      integration: {
        ...integration,
        console: { ...integration.console!, comment_account: 'keelgate-bot' },
      },
    });
    open();
    expect(await screen.findByText('Posted by keelgate-bot')).toBeVisible();
    await press('Comment account');
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove token' }));
    expect(screen.getByRole('dialog')).toHaveTextContent(
      'The saved token of keelgate-bot is deleted',
    );
    await press('Remove token');

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(writes).toMatchObject([{ body: { version: 3, remove_comment_token: true } }]);
  });

  it('says that the app posts comments without a token', async () => {
    serve();
    open();
    expect(await screen.findByText('Posted by the app')).toBeVisible();
  });

  it('refuses a comment token with a space before sending it', async () => {
    serve();
    open();
    await press('Set comment account');
    await userEvent.type(screen.getByLabelText('Token of the account'), 'two parts');

    expect(screen.getByText('Paste the value with no spaces.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Save token' })).toBeDisabled();
  });

  it('saves an empty display name, which means the GitHub account', async () => {
    serve();
    open();
    await press('Edit');
    await userEvent.clear(screen.getByLabelText('Display name'));
    await press('Save changes');

    await waitFor(() => expect(writes).toMatchObject([{ body: { display_name: '' } }]));
  });

  it('refuses a webhook secret that is too short before sending it', async () => {
    serve();
    open();
    await press('Replace webhook secret');
    await userEvent.type(screen.getByLabelText('New webhook secret'), 'short');

    expect(screen.getByText('Use 16 to 256 letters, digits or symbols.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Save secret' })).toBeDisabled();
  });

  it('replaces the client that ServiceNow is signed in with, and offers no events or accounts', async () => {
    const mock = fromForm('servicenow');
    serve(mock);
    renderWithProviders(<IntegrationDetailPage name={mock.integration.name} />);

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }));
    const edit = screen.getByRole('dialog');
    expect(within(edit).getByText('ServiceNow tools for agents')).toBeVisible();
    expect(within(edit).queryByText('Account linking')).not.toBeInTheDocument();
    await userEvent.click(within(edit).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByText('Waiting for the first event')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Replace credential' }));
    expect(screen.getAllByRole('menuitem')).toHaveLength(1);
    await userEvent.click(screen.getByRole('menuitem', { name: 'Replace client id and secret' }));
    const id = screen.getByLabelText('Client ID');
    expect(id).toHaveValue('example-client-id');
    await userEvent.clear(id);
    await userEvent.type(id, 'another-client');
    await userEvent.type(screen.getByLabelText('New Client secret'), 'another-secret');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(writes).toEqual([
        {
          method: 'PUT',
          path: `/api/integrations/${mock.integration.name}/credentials`,
          body: {
            version: mock.integration.console?.version,
            token: 'another-secret',
            client_id: 'another-client',
          },
        },
      ]),
    );
  });

  it('says that triggers on ServiceNow events stay when it disconnects', async () => {
    const mock = fromForm('servicenow');
    serve(mock);
    renderWithProviders(<IntegrationDetailPage name={mock.integration.name} />);
    await press('Disconnect');

    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Triggers on ServiceNow events stay');
    expect(dialog).not.toHaveTextContent('stop starting agents');
  });

  it('names what uses it before it disconnects', async () => {
    serve();
    open();
    await press('Disconnect');

    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('GitHub events stop starting agents');
    expect(await within(dialog).findByText('Review pull requests')).toBeVisible();
    expect(within(dialog).getByText('Reviewer')).toBeVisible();
    expect(within(dialog).getByText('Tool user')).toBeVisible();
    expect(within(dialog).queryByText('Another source')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('Unrelated')).not.toBeInTheDocument();
    // The count is the server's; the names are those the reader can see.
    expect(within(dialog).getByText('5 triggers use it')).toBeVisible();
    expect(dialog).toHaveTextContent('The app stays on GitHub.');

    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }));
    await waitFor(() => expect(push).toHaveBeenCalledWith('/integrations'));
    expect(writes).toMatchObject([{ method: 'DELETE', path: `/api/integrations/${NAME}` }]);
  });

  it('watches a connecting one until it runs', { timeout: 10_000 }, async () => {
    let reads = 0;
    const running = { ...CONNECTING_GITHUB.integration, state: 'connected' };
    serve(CONNECTING_GITHUB);
    server.use(
      http.get('/api/integrations/:name', () => {
        reads += 1;
        return HttpResponse.json({
          data: reads === 1 ? CONNECTING_GITHUB.integration : running,
        });
      }),
    );
    renderWithProviders(<IntegrationDetailPage name="github" />);

    expect(await screen.findByText('Connecting')).toBeVisible();
    expect(screen.getByText(/is setting this up/)).toBeVisible();
    expect(await screen.findByText('Working', {}, { timeout: 5_000 })).toBeVisible();
    expect(screen.queryByText(/is setting this up/)).not.toBeInTheDocument();
    expect(reads).toBe(2);
  });
});
