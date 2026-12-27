import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { Factory } from '@keelgate/shared/api';

const nav = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/factories',
  useSearchParams: () => new URLSearchParams(),
}));

import { FactoriesPage } from '../factories-page';
import { DESK, NO_ACTIVITY } from '../factories-mock-data';
import { FULL_PREVIEW, IMPORT_PREVIEW } from './imports-mock-data';

const WRITER = ['agents:types:read', 'agents:types:autonomous:write'];

function renderPage({ scopes = WRITER, apiAuthoring = true } = {}) {
  return renderWithProviders(<FactoriesPage />, { scopes, apiAuthoring });
}

const imports = (...list: Factory[]) =>
  http.get('/api/agents/factories', () => HttpResponse.json({ factories: list }));

async function preview() {
  await userEvent.click(await screen.findByRole('button', { name: 'Import' }));
  const dialog = within(await screen.findByRole('dialog'));
  await dialog.findByRole('option', { name: 'example-org/agents' });
  await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'example-org/agents');
  await userEvent.click(dialog.getByRole('button', { name: 'Look at the changes' }));
  return dialog;
}

describe('the import of a factory', () => {
  beforeEach(() => {
    document.body.removeAttribute('style');
    nav.push.mockClear();
    server.use(
      imports(),
      http.get('/api/agents/factories/:id/activity', () => HttpResponse.json(NO_ACTIVITY(DESK))),
      http.get('/api/agents/connectors', () =>
        HttpResponse.json({ data: [{ name: 'github-example-org', adapter: 'github_app' }] }),
      ),
      http.get('/api/agents/environment-suggestions', () =>
        HttpResponse.json({ repositories: ['example-org/agents'] }),
      ),
      http.get('/api/agents/repository-import-branches', () =>
        HttpResponse.json({ branches: ['live', 'main'], default: 'main' }),
      ),
      http.post('/api/agents/repository-import-preview', () => HttpResponse.json(IMPORT_PREVIEW)),
    );
  });

  it('imports what was previewed, once the person agrees to replace what exists', async () => {
    let sent: unknown;
    server.use(
      http.post('/api/agents/repository-imports', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(DESK, { status: 201 });
      }),
    );
    renderPage();
    const dialog = await preview();

    expect(await dialog.findByText('Exists already')).toBeInTheDocument();
    expect(
      dialog.getByText(/1 environment, 2 agents, 1 trigger in example-org\/agents/),
    ).toBeVisible();
    const button = dialog.getByRole('button', { name: 'Import' });
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription(
      'To import, agree to “Replace the item that exists already”.',
    );
    await userEvent.click(dialog.getByRole('checkbox', { name: /Replace the item/ }));
    expect(button).toHaveAccessibleDescription('');
    expect(dialog.getByRole('checkbox', { name: 'Sync automatically' })).toBeChecked();
    expect(dialog.getByRole('checkbox', { name: 'Turn the new triggers on' })).not.toBeChecked();
    await userEvent.click(button);

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(sent).toEqual({
      connection: 'github-example-org',
      repository: 'example-org/agents',
      commit: IMPORT_PREVIEW.commit,
      follow: true,
      take_over: ['agents/factory-po'],
      start_triggers: false,
    });
    expect(nav.push).toHaveBeenCalledWith(`/factories/${DESK.id}`);
  });

  it('cannot be left while the import is written, which cannot be stopped', async () => {
    let answer = () => {};
    server.use(
      http.post('/api/agents/repository-imports', async () => {
        await new Promise<void>((resolve) => (answer = resolve));
        return HttpResponse.json(DESK, { status: 201 });
      }),
    );
    renderPage();
    const dialog = await preview();
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the item/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));

    expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    await userEvent.keyboard('{Escape}');
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    answer();
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith(`/factories/${DESK.id}`));
  });

  it('folds many items by kind and says what happens to each kind', async () => {
    server.use(
      http.post('/api/agents/repository-import-preview', () => HttpResponse.json(FULL_PREVIEW)),
    );
    renderPage();
    const dialog = await preview();
    const triggers = await dialog.findByRole('button', { name: /^7 triggers/ });
    expect(triggers).toHaveTextContent('7 triggersExists already 6New 1');
    expect(dialog.getByRole('button', { name: /^7 agents/ })).toHaveTextContent(
      '7 agentsExists already',
    );
    expect(dialog.queryByText('factory-comment')).not.toBeInTheDocument();
    await userEvent.click(triggers);
    expect(dialog.getByText('factory-comment')).toBeInTheDocument();
  });

  it.each([
    [503, null, /gave no answer \(503\).*look at the changes again first/],
    [409, 'the repository changed meanwhile', /^The repository changed meanwhile$/],
  ])('says beside the button what went wrong with status %i', async (status, message, said) => {
    server.use(
      http.post('/api/agents/repository-imports', () =>
        message
          ? HttpResponse.json({ code: 'conflict', message }, { status })
          : new HttpResponse('<html></html>', { status }),
      ),
    );
    renderPage();
    const dialog = await preview();
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the item/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
    const alert = await dialog.findByRole('alert');
    expect(alert.textContent).toMatch(said);
    // Outside the part that scrolls, which a long list pushes it out of.
    expect(alert.closest('[data-slot=modal-body]')).toBeNull();
  });

  it('reads the factories again when the platform gave no answer', async () => {
    let landed = false;
    server.use(
      http.post('/api/agents/repository-imports', () => {
        landed = true;
        return new HttpResponse('<html></html>', { status: 503 });
      }),
      http.get('/api/agents/factories', () =>
        HttpResponse.json({ factories: landed ? [DESK] : [] }),
      ),
    );
    renderPage();
    const dialog = await preview();
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the item/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
    await dialog.findByRole('alert');
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(await screen.findByRole('button', { name: 'Open Issue desk' })).toBeInTheDocument();
    expect(nav.push).not.toHaveBeenCalled();
  });

  it('offers the branches of the chosen repository', async () => {
    const asked: string[] = [];
    let sent: unknown;
    server.use(
      http.get('/api/agents/repository-import-branches', ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({ branches: ['live', 'main'], default: 'main' });
      }),
      http.post('/api/agents/repository-import-preview', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(IMPORT_PREVIEW);
      }),
    );
    renderPage();
    await userEvent.click(await screen.findByRole('button', { name: 'Import' }));
    const dialog = within(await screen.findByRole('dialog'));
    await dialog.findByRole('option', { name: 'example-org/agents' });
    expect(dialog.getByLabelText('Branch')).toBeDisabled();
    await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'example-org/agents');
    await dialog.findByRole('option', { name: 'Default (main)' });
    await userEvent.selectOptions(dialog.getByLabelText('Branch'), 'live');
    await userEvent.click(dialog.getByRole('button', { name: 'Look at the changes' }));
    expect(await dialog.findByText(/Each change on live is applied/)).toBeInTheDocument();
    expect(asked).toEqual(['?connection=github-example-org&repository=example-org%2Fagents']);
    expect(sent).toEqual({
      connection: 'github-example-org',
      repository: 'example-org/agents',
      branch: 'live',
    });
  });

  it('says why a repository cannot be imported', async () => {
    server.use(
      http.post('/api/agents/repository-import-preview', () =>
        HttpResponse.json(
          {
            code: 'keelgate_file_not_found',
            message: 'the repository has no keelgate.yml at its root',
          },
          { status: 422 },
        ),
      ),
    );
    renderPage();
    const dialog = await preview();
    expect(await dialog.findByRole('alert')).toHaveTextContent('has no keelgate.yml');
    expect(dialog.queryByRole('button', { name: 'Import' })).not.toBeInTheDocument();
  });

  it('says what an item needs that is not there', async () => {
    const [first, ...rest] = IMPORT_PREVIEW.items;
    const problem = 'needs the connection "github-gone", which does not exist here';
    server.use(
      http.post('/api/agents/repository-import-preview', () =>
        HttpResponse.json({ ...IMPORT_PREVIEW, items: [{ ...first, problem }, ...rest] }),
      ),
    );
    renderPage();
    const dialog = await preview();
    expect(await dialog.findByRole('alert')).toHaveTextContent(
      'environment factory-dev needs the connection "github-gone"',
    );
  });

  it('does not import a repository twice', async () => {
    server.use(
      http.post('/api/agents/repository-import-preview', () =>
        HttpResponse.json({ ...IMPORT_PREVIEW, import_id: 'imp-1' }),
      ),
    );
    renderPage();
    const dialog = await preview();
    expect(await dialog.findByRole('link', { name: 'Open it' })).toHaveAttribute(
      'href',
      '/factories/imp-1',
    );
    expect(dialog.getByRole('button', { name: 'Import' })).toBeDisabled();
  });

  it('says to whom the import belongs, and leaves it out of a locked tenant', async () => {
    const view = renderPage({ scopes: ['agents:types:read'] });
    expect(await screen.findByRole('button', { name: 'Import' })).toBeDisabled();
    view.unmount();

    renderPage({ apiAuthoring: false });
    await screen.findByText(/Agents in this tenant are managed in git/);
    expect(await screen.findByText('No factories yet')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Import' })).not.toBeInTheDocument();
  });
});
