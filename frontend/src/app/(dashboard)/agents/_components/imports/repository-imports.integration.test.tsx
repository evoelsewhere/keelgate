import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { RepositoryImport } from '@keelgate/shared/api';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/agents',
  useSearchParams: () => new URLSearchParams(),
}));

import { AgentsShell } from '../agents-shell';
import { AGENT_ROWS, RUN_ROWS, mockRunArgs } from '../agents-mock-data';
import { mockInsightsResponse } from '../agents-insights-mock-data';
import {
  FULL_PREVIEW,
  IMPORT_PREVIEW,
  REFUSED_IMPORT,
  SYNCED_IMPORT,
  TAKEN_IMPORT,
  UNREADABLE_IMPORT,
} from './imports-mock-data';

const WRITER = ['agents:types:read', 'agents:types:autonomous:write'];

function renderPage({ scopes = WRITER, apiAuthoring = true, agents = AGENT_ROWS } = {}) {
  return renderWithProviders(
    <AgentsShell
      initialAgentTypes={agents}
      {...mockRunArgs(RUN_ROWS)}
      initialError={null}
      initialInsights={mockInsightsResponse('7d')}
    />,
    { scopes, apiAuthoring },
  );
}

const imports = (...list: RepositoryImport[]) =>
  http.get('/api/agents/repository-imports', () => HttpResponse.json({ imports: list }));

async function preview() {
  await userEvent.click(await screen.findByRole('button', { name: /^Import/ }));
  const dialog = within(await screen.findByRole('dialog'));
  await dialog.findByRole('option', { name: 'acme/agents' });
  await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'acme/agents');
  await userEvent.click(dialog.getByRole('button', { name: 'Look at the changes' }));
  return dialog;
}

describe('imports from a repository', () => {
  beforeEach(() => {
    document.body.removeAttribute('style');
    server.use(
      imports(),
      http.get('/api/agents/types', () => HttpResponse.json({ data: [] })),
      http.get('/api/agents/types/drafts', () => HttpResponse.json({ data: [] })),
      http.get('/api/agents/connectors', () =>
        HttpResponse.json({ data: [{ name: 'github-acme', adapter: 'github_app' }] }),
      ),
      http.get('/api/agents/environment-suggestions', () =>
        HttpResponse.json({ repositories: ['acme/agents'] }),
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
        return HttpResponse.json(SYNCED_IMPORT, { status: 201 });
      }),
    );
    renderPage();
    const dialog = await preview();

    expect(await dialog.findByText('Exists already')).toBeInTheDocument();
    expect(dialog.getByText(/1 environment, 2 agents, 1 trigger in acme\/agents/)).toBeVisible();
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
      connection: 'github-acme',
      repository: 'acme/agents',
      commit: IMPORT_PREVIEW.commit,
      follow: true,
      take_over: ['agents/factory-po'],
      start_triggers: false,
    });
    expect(screen.getByRole('link', { name: 'acme/agents' })).toBeInTheDocument();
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

  it('reads the imports again when the platform gave no answer', async () => {
    let landed = false;
    server.use(
      http.post('/api/agents/repository-imports', () => {
        landed = true;
        return new HttpResponse('<html></html>', { status: 503 });
      }),
      http.get('/api/agents/repository-imports', () =>
        HttpResponse.json({ imports: landed ? [SYNCED_IMPORT] : [] }),
      ),
    );
    renderPage();
    const dialog = await preview();
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the item/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
    await dialog.findByRole('alert');
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(await screen.findByRole('button', { name: /^Repositories/ })).toBeInTheDocument();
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
    await userEvent.click(await screen.findByRole('button', { name: /^Import/ }));
    const dialog = within(await screen.findByRole('dialog'));
    await dialog.findByRole('option', { name: 'acme/agents' });
    expect(dialog.getByLabelText('Branch')).toBeDisabled();
    await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'acme/agents');
    await dialog.findByRole('option', { name: 'Default (main)' });
    await userEvent.selectOptions(dialog.getByLabelText('Branch'), 'live');
    await userEvent.click(dialog.getByRole('button', { name: 'Look at the changes' }));
    expect(await dialog.findByText(/Each change on live is applied/)).toBeInTheDocument();
    expect(asked).toEqual(['?connection=github-acme&repository=acme%2Fagents']);
    expect(sent).toEqual({
      connection: 'github-acme',
      repository: 'acme/agents',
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
    expect(await dialog.findByText(/imported already/)).toBeInTheDocument();
    expect(dialog.getByRole('button', { name: 'Import' })).toBeDisabled();
  });

  it('lists each repository with what went wrong', async () => {
    server.use(imports(SYNCED_IMPORT, REFUSED_IMPORT, UNREADABLE_IMPORT));
    renderPage();
    await userEvent.click(await screen.findByRole('button', { name: /^Repositories/ }));
    expect(screen.getByText('1 environment, 2 agents, 1 trigger')).toBeInTheDocument();
    expect(screen.getByText('1 of 2 items not applied')).toBeInTheDocument();
    expect(screen.getByText(/needs rights that An Example does not have/)).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('version 2 is not supported');
  });

  it('turns the sync off, syncs and disconnects', async () => {
    const asked: string[] = [];
    server.use(
      imports(SYNCED_IMPORT),
      http.patch('/api/agents/repository-imports/imp-1', async ({ request }) => {
        asked.push(JSON.stringify(await request.json()));
        return HttpResponse.json({ ...SYNCED_IMPORT, follow: false });
      }),
      http.post('/api/agents/repository-imports/imp-1/apply', () => {
        asked.push('apply');
        return HttpResponse.json(
          { code: 'conflict', message: 'The import changed meanwhile. Look at it again.' },
          { status: 409 },
        );
      }),
      http.delete('/api/agents/repository-imports/imp-1', () => {
        asked.push('delete');
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderPage();
    await userEvent.click(await screen.findByRole('button', { name: /^Repositories/ }));
    await userEvent.click(screen.getByRole('switch', { name: 'Sync acme/agents automatically' }));
    await waitFor(() => expect(asked).toEqual(['{"follow":false}']));
    await userEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
    expect(await screen.findByText(/changed meanwhile/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Disconnect' }));
    const dialog = within(await screen.findByRole('dialog'));
    server.use(imports());
    await userEvent.click(dialog.getByRole('button', { name: 'Disconnect' }));
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: /^Repositories/ })).not.toBeInTheDocument(),
    );
    expect(asked).toEqual(['{"follow":false}', 'apply', 'delete']);
  });

  it('replaces an item whose name came later, once the person agrees', async () => {
    let sent: unknown;
    server.use(
      imports(TAKEN_IMPORT),
      http.post('/api/agents/repository-imports/imp-4/apply', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ ...SYNCED_IMPORT, id: 'imp-4' });
      }),
    );
    renderPage();
    await userEvent.click(await screen.findByRole('button', { name: /^Repositories/ }));
    await userEvent.click(screen.getByRole('button', { name: /^Replace the item/ }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText(/agent factory-qa become those of acme\/agents/)).toBeInTheDocument();
    server.use(imports({ ...SYNCED_IMPORT, id: 'imp-4' }));
    await userEvent.click(dialog.getByRole('button', { name: 'Replace' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(sent).toEqual({ take_over: ['agents/factory-qa'] });
    expect(screen.queryByRole('button', { name: /^Replace the item/ })).not.toBeInTheDocument();
  });

  it('offers no change to a person who may not write agents, nor in a locked tenant', async () => {
    server.use(imports(SYNCED_IMPORT));
    const view = renderPage({ scopes: ['agents:types:read'] });
    await userEvent.click(await screen.findByRole('button', { name: /^Repositories/ }));
    expect(screen.getByRole('link', { name: 'acme/agents' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sync now' })).not.toBeInTheDocument();
    view.unmount();

    server.use(imports());
    renderPage({ apiAuthoring: false });
    await screen.findByText(/Agents in this tenant are managed in git/);
    expect(screen.queryByRole('button', { name: /^Import/ })).not.toBeInTheDocument();
  });

  it('offers the import where there is no agent yet', async () => {
    renderPage({ agents: [] });
    await userEvent.click(await screen.findByRole('button', { name: 'Import from repository' }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });
});
