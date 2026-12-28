/** The dialog that adds skills and plugins and the ways into it, against a mocked BFF. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import type { SkillDraft } from '@keelgate/shared/api';
import { uploadFiles } from '../_services/sources-api';
import { SKILLS_WRITE_SCOPE } from '../_types';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { AddSkillsDialog } from './add-skills-dialog';
import { CatalogsShell } from './catalogs-shell';
import { storyLibrary } from './library-story-fixtures';
import { SourcesPage } from './sources-page';
import { GITHUB_INTEGRATION, SOURCE_LIST } from './source-story-fixtures';

// jsdom's FormData does not pass through the test's fetch, so the form is tested in sources-api.
vi.mock('../_services/sources-api', async (original) => ({
  ...(await original<typeof import('../_services/sources-api')>()),
  uploadFiles: vi.fn(),
}));

const push = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

let drafts: unknown[];

beforeEach(() => {
  push.mockReset();
  drafts = [];
  server.use(
    http.get('/api/integrations', () =>
      HttpResponse.json({ data: { integrations: [GITHUB_INTEGRATION] } }),
    ),
    http.post('/api/skills/drafts', async ({ request }) => {
      drafts.push(await request.json());
      return HttpResponse.json({ data: { id: 'draft-1' } }, { status: 201 });
    }),
  );
});

const dialog = () => renderWithProviders(<AddSkillsDialog onClose={vi.fn()} />);

describe('AddSkillsDialog', () => {
  it('previews a well-known marketplace', async () => {
    dialog();

    await userEvent.click(screen.getByRole('button', { name: 'Codex plugins, openai/plugins' }));

    await waitFor(() =>
      expect(push).toHaveBeenCalledWith('/catalogs/drafts/draft-1?address=openai%2Fplugins'),
    );
    expect(drafts).toEqual([{ address: 'openai/plugins' }]);
  });

  it('previews an address, read with a connected integration', async () => {
    dialog();

    await userEvent.type(screen.getByPlaceholderText('owner/repo'), ' acme/market@v2 ');
    await userEvent.selectOptions(await screen.findByLabelText('Read with'), 'github');
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }));

    await waitFor(() => expect(push).toHaveBeenCalled());
    expect(drafts).toEqual([{ address: 'acme/market@v2', integration: 'github' }]);
  });

  it('says why a repository cannot be read', async () => {
    server.use(
      http.post('/api/skills/drafts', () =>
        HttpResponse.json(
          {
            code: 'not_found',
            message:
              'The repository or ref was not found. A private repository needs a connected integration.',
          },
          { status: 404 },
        ),
      ),
    );
    dialog();

    await userEvent.type(screen.getByPlaceholderText('owner/repo'), 'acme/private');
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }));

    expect(await screen.findByText(/or ref was not found/)).toBeVisible();
    expect(push).not.toHaveBeenCalled();
  });

  it('leads nowhere once it was closed, whatever was read by then', async () => {
    let answer = () => {};
    let answered = false;
    server.use(
      http.post('/api/skills/drafts', async () => {
        await new Promise<void>((resolve) => (answer = resolve));
        answered = true;
        return HttpResponse.json({ data: { id: 'draft-1' } }, { status: 201 });
      }),
    );
    const { unmount } = dialog();
    await userEvent.type(screen.getByPlaceholderText('owner/repo'), 'acme/large');
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
    unmount();

    answer();
    await waitFor(() => expect(answered).toBe(true));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(push).not.toHaveBeenCalled();
  });

  it('uploads the files of a folder with their relative paths', async () => {
    vi.mocked(uploadFiles).mockResolvedValue({
      data: { id: 'draft-2' } as SkillDraft,
      error: null,
    });
    dialog();
    const inFolder = (path: string) => {
      const file = new File(['x'], path.split('/').pop()!);
      Object.defineProperty(file, 'webkitRelativePath', { value: path });
      return file;
    };

    await userEvent.upload(screen.getByLabelText('Folder to upload'), [
      inFolder('pdf/SKILL.md'),
      inFolder('pdf/scripts/fill.py'),
      inFolder('pdf/__pycache__/fill.pyc'),
    ]);

    await waitFor(() => expect(push).toHaveBeenCalledWith('/catalogs/drafts/draft-2?upload=1'));
    expect(vi.mocked(uploadFiles).mock.calls[0]![0].map((f) => f.path)).toEqual([
      'pdf/SKILL.md',
      'pdf/scripts/fill.py',
    ]);
  });

  it('offers only files to upload a skill again', () => {
    renderWithProviders(<AddSkillsDialog uploadOnly onClose={vi.fn()} />);

    expect(screen.queryByPlaceholderText('owner/repo')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Choose folder' })).toBeVisible();
  });
});

describe('the ways into the dialog', () => {
  const page = (scopes: string[], apiAuthoring = true, query = '') => {
    window.history.replaceState(null, '', `/catalogs${query}`);
    renderWithProviders(
      <CatalogsShell
        library={storyLibrary()}
        sources={SOURCE_LIST}
        sourcesError={null}
        marketplaces={[]}
        initialBundles={[]}
        initialBundlesError={null}
      />,
      { scopes, apiAuthoring },
    );
  };
  const addButton = () => screen.queryByRole('button', { name: 'Add' });

  it.each([
    ['skills:write', [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE], true, true],
    ['no skills:write', ALL_TEST_SCOPES, true, false],
    ['a tenant changed in files only', [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE], false, false],
  ])('offers Add with %s: %#', (_, scopes, apiAuthoring, offered) => {
    page(scopes, apiAuthoring);

    if (offered) expect(addButton()).toBeVisible();
    else expect(addButton()).not.toBeInTheDocument();
  });

  it('opens the dialog on the address that `add` names, and keeps the filters when it closes', async () => {
    page([...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE], true, '?type=skills&add=acme%2Fmarket');

    expect(screen.getByPlaceholderText('owner/repo')).toHaveValue('acme/market');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(window.location.search).toBe('?type=skills');
  });

  it('sets the sources in columns where a table fits', () => {
    setViewportWidth(VIEWPORT.desktop);
    renderWithProviders(<SourcesPage sources={SOURCE_LIST} error={null} />);

    expect(screen.getAllByRole('columnheader').map((c) => c.textContent)).toEqual([
      'Source',
      'From',
      'Holds',
      '',
    ]);
  });

  it('opens from the list of sources, which has a way back to the library', async () => {
    window.history.replaceState(null, '', '/catalogs/sources');
    renderWithProviders(<SourcesPage sources={SOURCE_LIST} error={null} />, {
      scopes: [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE],
    });

    expect(screen.getByRole('link', { name: 'Acme tools' })).toHaveAttribute(
      'href',
      '/catalogs/sources/acme-tools',
    );
    expect(screen.getByText('Update available')).toBeVisible();
    expect(screen.getByText('Managed in files')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Library' })).toHaveAttribute('href', '/catalogs');
    await userEvent.click(addButton()!);
    expect(screen.getByRole('dialog', { name: 'Add skills and plugins' })).toBeVisible();
  });
});
