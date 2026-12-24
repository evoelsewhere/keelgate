/** Integration tests for the Policy page's Applications tab. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { ApplicationsTab } from './applications-tab';
import { OverviewSections } from './overview-sections';
import { APPLICATIONS } from './policy-mock-data';

const refresh = vi.fn();
const asked = vi.hoisted(() => ({ search: '' }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ refresh }),
  useSearchParams: () => new URLSearchParams(asked.search),
}));

beforeEach(() => {
  refresh.mockClear();
  asked.search = '';
});

const writes = ['platform:read', 'platform:write'];
const renderTab = (scopes = writes) =>
  renderWithProviders(<ApplicationsTab applications={APPLICATIONS} apiAuthoring error={null} />, {
    scopes,
  });

describe('the address of the Policy overview', () => {
  const sections = <OverviewSections overview="figures" applications="apps" />;

  it('shows the overview, and the applications when they are asked for', () => {
    const { unmount } = renderWithProviders(sections, { scopes: ['platform:oauth-clients:read'] });
    expect(screen.getByText('figures')).toBeVisible();
    unmount();
    asked.search = 'tab=applications';
    renderWithProviders(sections, { scopes: ['platform:oauth-clients:read'] });
    expect(screen.getByText('apps')).toBeVisible();
  });

  it('shows the overview to a person who may not read applications', () => {
    asked.search = 'tab=applications';
    renderWithProviders(sections, { scopes: ['platform:grants:read'] });
    expect(screen.getByText('figures')).toBeVisible();
  });
});

describe('applications', () => {
  it('adds one, refusing an address that is not allowed', async () => {
    let body: unknown;
    server.use(
      http.post('/api/oauth-clients', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ name: 'reports' }, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: 'Add application' }));
    const dialog = within(screen.getByRole('dialog'));
    await user.type(dialog.getByLabelText('Client id'), 'Reports.App');
    await user.type(dialog.getByLabelText('Name'), 'Reports');
    const uris = dialog.getByLabelText('Redirect addresses, one per line');
    await user.type(uris, 'http://reports.example.com/cb');
    await user.click(dialog.getByRole('button', { name: 'Add application' }));
    expect(dialog.getByText(/is not allowed/)).toBeVisible();
    await user.clear(uris);
    await user.type(uris, 'https://reports.example.com/cb');
    await user.click(dialog.getByRole('button', { name: 'Add application' }));
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(body).toEqual({
      name: 'reports-app',
      client_id: 'Reports.App',
      client_name: 'Reports',
      redirect_uris: ['https://reports.example.com/cb'],
    });
  });

  it('says a taken client id is taken', async () => {
    server.use(
      http.post('/api/oauth-clients', () =>
        HttpResponse.json({ code: 'client_id_taken', message: 'taken' }, { status: 409 }),
      ),
    );
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: 'Add application' }));
    const dialog = within(screen.getByRole('dialog'));
    await user.type(dialog.getByLabelText('Client id'), 'ops');
    await user.type(dialog.getByLabelText('Name'), 'Ops');
    await user.type(
      dialog.getByLabelText('Redirect addresses, one per line'),
      'https://ops.example.com/cb',
    );
    await user.click(dialog.getByRole('button', { name: 'Add application' }));
    expect(await dialog.findByText('This client id is taken. Choose another.')).toBeVisible();
  });

  it('warns that people stay signed in after a delete', async () => {
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: 'View details for Operations dashboard' }));
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    expect(screen.getByText(/stay signed in until their token expires/)).toBeVisible();
  });

  it('keeps one of a file read only', async () => {
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: 'View details for Desktop app' }));
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
  });
});
