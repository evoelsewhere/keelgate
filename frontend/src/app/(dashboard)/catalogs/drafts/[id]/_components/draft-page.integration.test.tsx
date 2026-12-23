/** The preview of an import, an upload and an update, against a mocked BFF. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import type { SkillDraft, SkillDraftPlugin } from '@keelgate/shared/api';
import { SKILLS_WRITE_SCOPE } from '../../../_types';
import { noticeFor } from '../../../_utils/accept-notice';
import {
  DOCS_READ,
  draftPlugin,
  draftSkill,
  marketplaceDraft,
  sourceDetail,
  UPDATE_PLUGIN,
  updateDraft,
  uploadDraft,
} from '../../../_components/source-story-fixtures';
import { DraftPage, type DraftOrigin } from './draft-page';

const push = vi.fn();
const replace = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push, replace, refresh: vi.fn() }) }));

const PDF = 'plugins/docs/skills/pdf';
let accepted: unknown[];
let reads: string[];

function serve(draft: SkillDraft, plugins: Record<string, SkillDraftPlugin> = {}) {
  server.use(
    http.get('/api/skills/drafts/:id', () => HttpResponse.json({ data: draft })),
    http.get('/api/skills/drafts/:id/plugins/:name', ({ params }) => {
      const name = String(params.name);
      reads.push(name);
      return HttpResponse.json({
        data: plugins[name] ?? draftPlugin({ name, read: true, skills: [draftSkill()] }),
      });
    }),
    http.post('/api/skills/drafts/:id/accept', async ({ request }) => {
      accepted.push(await request.json());
      return HttpResponse.json({
        data: {
          source: sourceDetail({ slug: 'market' }),
          bundles: [{ slug: 'docs', plugin: 'docs', skills: 1 }],
          warnings: [],
        },
      });
    }),
  );
}

const page = (origin: DraftOrigin = { address: 'acme/market' }, write = true) =>
  renderWithProviders(<DraftPage id="draft-1" origin={origin} />, {
    scopes: write ? [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE] : ALL_TEST_SCOPES,
  });

beforeEach(() => {
  push.mockReset();
  replace.mockReset();
  accepted = [];
  reads = [];
});

describe('a marketplace', () => {
  it('reads a plugin when it is opened and imports the chosen skills', async () => {
    serve(marketplaceDraft(), { docs: DOCS_READ });
    page();

    await userEvent.click(await screen.findByRole('button', { name: 'Show docs' }));
    expect(await screen.findByText(/Scripts the agent may run/)).toBeVisible();
    expect(screen.getByText(/Not imported: Hooks \(hooks\/hooks.json\)/)).toBeVisible();
    expect(screen.getByText(/assets\/logo.png \(not a text file\)/)).toBeVisible();
    expect(screen.getByText(/description is required/)).toBeVisible();
    expect(screen.getByRole('checkbox', { name: 'draft' })).toBeDisabled();
    expect(screen.getByText(/outside your organization/)).toBeVisible();

    await userEvent.click(screen.getByRole('checkbox', { name: 'PDF' }));
    await userEvent.click(screen.getByRole('button', { name: 'Import' }));
    const dialog = screen.getByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'My organization' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Import' }));

    await waitFor(() => expect(push).toHaveBeenCalledWith('/catalogs/sources/market'));
    expect(accepted).toEqual([
      {
        name: 'Acme market',
        slug: 'market',
        origin: 'internal',
        follow: false,
        plugins: [{ name: 'docs', skills: [PDF] }],
      },
    ]);
    expect(noticeFor('market')?.bundles).toEqual([{ slug: 'docs', plugin: 'docs', skills: 1 }]);
    expect(reads).toEqual(['docs']);
  });

  it('reads the chosen plugins by itself, a few at a time', async () => {
    const names = ['a', 'b', 'c', 'd', 'e'];
    let running = 0;
    let most = 0;
    serve(marketplaceDraft({ plugins: names.map((name) => draftPlugin({ name })) }));
    server.use(
      http.get('/api/skills/drafts/:id/plugins/:name', async ({ params }) => {
        most = Math.max(most, ++running);
        await new Promise((r) => setTimeout(r, 20));
        running--;
        const name = String(params.name);
        return HttpResponse.json({
          data: draftPlugin({ name, read: true, skills: [draftSkill({ path: `${name}/s` })] }),
        });
      }),
    );
    page();

    for (const name of names) {
      await userEvent.click(await screen.findByRole('checkbox', { name: `Import ${name}` }));
    }

    await waitFor(() => expect(screen.getByRole('button', { name: 'Import' })).toBeEnabled());
    expect(screen.getByText('5 plugins, 5 skills chosen')).toBeVisible();
    expect(most).toBeLessThanOrEqual(3);
  });

  it('offers the plugin that cannot be read again', async () => {
    let fail = true;
    serve(marketplaceDraft());
    server.use(
      http.get('/api/skills/drafts/:id/plugins/:name', () =>
        fail
          ? HttpResponse.json({ message: 'GitHub did not answer.' }, { status: 502 })
          : HttpResponse.json({ data: DOCS_READ }),
      ),
    );
    page();

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Import docs' }));
    expect(await screen.findByText('1 plugin could not be read.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Import' })).toBeDisabled();
    fail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));

    await waitFor(() => expect(screen.getByRole('button', { name: 'Import' })).toBeEnabled());
  });

  it('shows an entry that cannot be imported with its reason, and searches', async () => {
    serve(marketplaceDraft());
    page();

    expect(await screen.findByRole('checkbox', { name: 'Import by-command' })).toBeDisabled();
    expect(screen.getByText(/kind "command" are not supported/)).toBeVisible();
    await userEvent.type(screen.getByLabelText('Search plugins'), 'design');
    expect(screen.queryByText('code-review')).not.toBeInTheDocument();
    expect(screen.getByText('design-system')).toBeVisible();
  });

  it('cannot be imported without skills:write', async () => {
    serve(marketplaceDraft({ plugins: [DOCS_READ] }));
    page(undefined, false);

    expect(await screen.findByText(/needs the skills:write permission/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Import' })).toBeDisabled();
  });
});

describe('an update', () => {
  it('shows what is added, changed and removed with the changed lines, and accepts it whole', async () => {
    const plain = { ...UPDATE_PLUGIN };
    serve({ ...updateDraft(), plugins: [plain] }, { docs: UPDATE_PLUGIN });
    page({ source: 'acme-tools' });

    expect(
      await screen.findByText('Skills: 1 added, 1 changed, 1 removed, 1 unchanged.'),
    ).toBeVisible();
    expect(await screen.findByText('Overwrite files without asking.')).toBeVisible();
    expect(screen.getByText('Ask before you overwrite a file.')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Accept update' }));

    await waitFor(() => expect(push).toHaveBeenCalled());
    expect(accepted).toEqual([{}]);
  });
});

describe('an upload', () => {
  it('shows which files change and bundles the skills', async () => {
    serve(uploadDraft(), { skills: uploadDraft().plugins[0]! });
    page({ upload: true });

    await userEvent.click(await screen.findByRole('button', { name: 'Changes of Triage' }));
    expect(screen.getByText(/then order them by severity/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Upload' }));
    const dialog = screen.getByRole('dialog');
    await userEvent.click(within(dialog).getByRole('checkbox'));
    await userEvent.type(within(dialog).getByLabelText('Bundle name'), 'Review kit');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Upload' }));

    await waitFor(() => expect(accepted).toHaveLength(1));
    expect(accepted[0]).toEqual({
      plugins: [{ name: 'skills' }],
      bundle: { slug: 'review-kit', name: 'Review kit' },
    });
  });
});

describe('an expired preview', () => {
  it('says so and starts again from the same address', async () => {
    server.use(
      http.get('/api/skills/drafts/:id', () =>
        HttpResponse.json({ message: 'Preview not found.' }, { status: 404 }),
      ),
      http.post('/api/skills/drafts', () =>
        HttpResponse.json({ data: { id: 'draft-9' } }, { status: 201 }),
      ),
    );
    page();

    await userEvent.click(await screen.findByRole('button', { name: 'Start again' }));

    await waitFor(() =>
      expect(replace).toHaveBeenCalledWith('/catalogs/drafts/draft-9?address=acme%2Fmarket'),
    );
  });
});

describe('the files of a preview', () => {
  const TEXT =
    '# PDF\n\n![logo](https://img.example.test/x.png) <img src="https://img.example.test/y.png">';
  let asked: string[];

  function serveFile(status = () => 200) {
    asked = [];
    server.use(
      http.get('/api/skills/drafts/:id/plugins/:name/file', ({ request, params }) => {
        const query = new URL(request.url).searchParams;
        asked.push(`${params.name} ${query.get('skill')} ${query.get('file')}`);
        return status() === 200
          ? HttpResponse.json({ data: { path: query.get('file'), content: TEXT } })
          : HttpResponse.json({ message: 'File not found.' }, { status: status() });
      }),
    );
  }

  it('opens a file of a new skill in place, as plain text', async () => {
    serve(marketplaceDraft(), { docs: DOCS_READ });
    serveFile();
    const { container } = page();

    await userEvent.click(await screen.findByRole('button', { name: 'Show docs' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Files of PDF' }));
    expect(asked).toEqual([]);
    const row = screen.getByRole('button', { name: /SKILL\.md/ });
    await userEvent.click(row);

    await waitFor(() => expect(container.querySelector('pre')?.textContent).toBe(TEXT));
    expect(container.querySelector('img')).toBeNull();
    expect(asked).toEqual([`docs ${PDF} SKILL.md`]);

    await userEvent.click(row);
    expect(container.querySelector('pre')).toBeNull();
    await userEvent.click(row);
    expect(container.querySelector('pre')).not.toBeNull();
    expect(asked).toHaveLength(1);
  });

  it('says why a file cannot be read, and tries again', async () => {
    let status = 404;
    serve(marketplaceDraft(), { docs: DOCS_READ });
    serveFile(() => status);
    const { container } = page();

    await userEvent.click(await screen.findByRole('button', { name: 'Show docs' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Files of PDF' }));
    await userEvent.click(screen.getByRole('button', { name: /scripts\/fill\.py.*can be run/ }));
    expect(await screen.findByText('File not found.')).toBeVisible();
    status = 200;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));

    await waitFor(() => expect(container.querySelector('pre')).not.toBeNull());
  });

  it('reads the files of a new and of a changed skill of an update', async () => {
    serve(updateDraft(), { docs: UPDATE_PLUGIN });
    serveFile();
    page({ source: 'acme-tools' });

    // The new skill of an update is listed with its files open.
    const slides = (await screen.findByText('Slides')).closest<HTMLElement>(
      '[data-slot="skill-preview"]',
    )!;
    await userEvent.click(within(slides).getByRole('button', { name: /^SKILL\.md/ }));
    expect(await within(slides).findByRole('figure')).toBeVisible();
    const changed = screen
      .getByText('All files', { selector: 'p' })
      .closest<HTMLElement>('[data-slot="skill-preview"]')!;
    await userEvent.click(within(changed).getByRole('button', { name: /^SKILL\.md/ }));
    expect(await within(changed).findByRole('figure')).toBeVisible();
    expect(asked).toEqual(['docs plugins/docs/skills/slides SKILL.md', `docs ${PDF} SKILL.md`]);
  });

  it('links to the GitHub the service reads', async () => {
    serve(marketplaceDraft({ githubWebUrl: 'https://ghe.example.test' }));
    page();

    expect(await screen.findByRole('link', { name: /View on GitHub/ })).toHaveAttribute(
      'href',
      `https://ghe.example.test/acme/market/tree/${marketplaceDraft().source.commit}`,
    );
  });
});
