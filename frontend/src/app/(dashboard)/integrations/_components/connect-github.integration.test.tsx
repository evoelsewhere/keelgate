/** Integration tests for connecting GitHub from the Integrations list, with the BFF served by MSW. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { IntegrationsPage } from './integrations-page';
import { CONNECTING_GITHUB, DEFAULT_INTEGRATIONS, SETUPS, listOf } from './integrations-mock-data';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

const READ_ONLY = ['platform:integrations:read'];
const GITHUB_URL = 'https://github.com/organizations/acme/settings/apps/new?state=st1';

/** The forms the page submitted: jsdom does not send them. */
let posted: { action: string; method: string; manifest: string }[];
let setupReads: number;
let started: unknown[];
let cancelled: string[];

function serve({
  rows = DEFAULT_INTEGRATIONS,
  apiAuthoring = true,
  setups = [] as typeof SETUPS,
} = {}) {
  server.use(
    http.get('/api/integrations', () =>
      HttpResponse.json({ data: listOf(rows, true, apiAuthoring) }),
    ),
    http.get('/api/integrations/setups', () => {
      setupReads += 1;
      return HttpResponse.json({
        data: { setups: setups.filter((s) => !cancelled.includes(s.id)) },
      });
    }),
    http.post('/api/integrations/github/setups', async ({ request }) => {
      started.push(await request.json());
      return HttpResponse.json(
        {
          data: {
            id: 'setup-1',
            github_url: GITHUB_URL,
            manifest: '{"name":"keelgate-acme"}',
            state: 'st1',
            permissions: [],
            expires_at: '2026-12-30T00:00:00Z',
          },
        },
        { status: 201 },
      );
    }),
    http.delete('/api/integrations/setups/:id', ({ params }) => {
      cancelled.push(String(params.id));
      return new HttpResponse(null, { status: 204 });
    }),
  );
}

beforeEach(() => {
  posted = [];
  setupReads = 0;
  started = [];
  cancelled = [];
  push.mockReset();
  vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(function (
    this: HTMLFormElement,
  ) {
    posted.push({
      action: this.action,
      method: this.method,
      manifest: (this.elements.namedItem('manifest') as HTMLInputElement).value,
    });
  });
});
afterEach(() => vi.restoreAllMocks());

const connect = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'Connect' }));
  await userEvent.click(screen.getByRole('button', { name: 'Connect GitHub' }));
};
const organization = () => screen.getByLabelText('Organization on GitHub');
const submit = () => userEvent.click(screen.getByRole('button', { name: 'Continue to GitHub' }));

describe('Connect GitHub', () => {
  it('posts the manifest to GitHub for the organization', async () => {
    serve();
    renderWithProviders(<IntegrationsPage />);
    await connect();

    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Contents (write)');
    expect(dialog).toHaveTextContent('What happens next');
    expect(screen.getByLabelText('Name')).toHaveValue('github');
    await userEvent.type(organization(), 'acme');
    await submit();

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(started).toEqual([{ name: 'github', organization: 'acme' }]);
    expect(posted[0]).toEqual({
      action: GITHUB_URL,
      method: 'post',
      manifest: '{"name":"keelgate-acme"}',
    });
    expect(screen.getByRole('button', { name: 'Opening GitHub…' })).toBeDisabled();
  });

  it('sends no organization for the own account', async () => {
    serve();
    renderWithProviders(<IntegrationsPage />);
    await connect();
    await userEvent.click(screen.getByRole('radio', { name: /My own account/ }));
    expect(screen.queryByLabelText('Organization on GitHub')).not.toBeInTheDocument();
    await submit();

    await waitFor(() => expect(started).toEqual([{ name: 'github', organization: '' }]));
  });

  it('asks for a name and an organization before it starts anything', async () => {
    serve();
    renderWithProviders(<IntegrationsPage />);
    await connect();
    await userEvent.clear(screen.getByLabelText('Name'));
    await submit();

    expect(screen.getByText('Enter a name.')).toBeVisible();
    expect(screen.getByText('Enter the name of the organization.')).toBeVisible();
    expect(started).toEqual([]);
  });

  it('shows what holds the name, and stays', async () => {
    serve();
    server.use(
      http.post('/api/integrations/github/setups', () =>
        HttpResponse.json(
          { code: 'conflict', message: 'the name "github" is already used by a connection' },
          { status: 409 },
        ),
      ),
    );
    renderWithProviders(<IntegrationsPage />);
    await connect();
    await userEvent.type(organization(), 'acme');
    await submit();

    expect(
      await screen.findByText('The name "github" is already used by a connection'),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Continue to GitHub' })).toBeEnabled();
    expect(posted).toEqual([]);
  });

  it('leads the empty list', async () => {
    serve({ rows: [] });
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('No integrations yet')).toBeVisible();
    await connect();
    expect(screen.getByRole('dialog')).toBeVisible();
  });

  it('is not offered without the scope, and no setups are read', async () => {
    serve({ rows: [], setups: SETUPS });
    renderWithProviders(<IntegrationsPage />, { scopes: READ_ONLY });

    expect(await screen.findByText(/An admin can connect integrations here/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Connect' })).not.toBeInTheDocument();
    expect(setupReads).toBe(0);
  });

  it('is not offered where integrations are managed in files', async () => {
    serve({ rows: [], apiAuthoring: false });
    renderWithProviders(<IntegrationsPage />);

    expect(
      await screen.findByText('Integrations in this organization are managed in files.'),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Connect' })).not.toBeInTheDocument();
  });

  it('calls an integration that is not running yet connecting, not faulty', async () => {
    serve({ rows: [CONNECTING_GITHUB] });
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('Connecting')).toBeVisible();
    expect(screen.queryByRole('button', { name: /^Needs attention/ })).not.toBeInTheDocument();
  });
});

describe('unfinished setups', () => {
  it('continue an app that exists on the page that finishes it', async () => {
    serve({ setups: SETUPS });
    renderWithProviders(<IntegrationsPage />);

    await userEvent.click(await screen.findByRole('button', { name: 'Continue github-sandbox' }));

    expect(push).toHaveBeenCalledWith(`/integrations/github/installed/${SETUPS[0]!.id}`);
  });

  it('start again an app that was never created, after removing the old setup', async () => {
    serve({ setups: SETUPS });
    renderWithProviders(<IntegrationsPage />);

    await userEvent.click(await screen.findByRole('button', { name: 'Continue github-personal' }));
    expect(screen.getByLabelText('Name')).toHaveValue('github-personal');
    expect(screen.getByRole('radio', { name: /My own account/ })).toBeChecked();
    expect(screen.getByRole('dialog')).toHaveTextContent('that app stays on GitHub');
    await submit();

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(cancelled).toEqual([SETUPS[1]!.id]);
    expect(started).toEqual([{ name: 'github-personal', organization: '' }]);
  });

  it('are cancelled after a confirmation, and leave the list', async () => {
    serve({ setups: SETUPS });
    renderWithProviders(<IntegrationsPage />);

    await userEvent.click(await screen.findByRole('button', { name: 'Cancel github-sandbox' }));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('stays on GitHub');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel setup' }));

    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Continue github-sandbox' }),
      ).not.toBeInTheDocument(),
    );
    expect(cancelled).toEqual([SETUPS[0]!.id]);
  });
});
