/** Integration tests for the skill page: SKILL.md on open, other files on selection, the header actions and bundles. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import { setViewportWidth, VIEWPORT } from '@keelgate/test-utils/viewport';
import type { UpdateBundleRequest } from '@keelgate/shared/api';
import { BUNDLE_FIXTURES, bundleSkills } from '../../../../_components/bundle-story-fixtures';
import { BUNDLE_PLUGIN } from '../../../../_components/plugin-story-fixtures';
import { MARKETPLACE_FIXTURES, pdfSkill } from '../../../../_components/skills-story-fixtures';
import { BUNDLES_WRITE_SCOPE } from '../../../../_types';
import { SkillDetail } from './skill-detail';

const push = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));

const WRITER = [...ALL_TEST_SCOPES, BUNDLES_WRITE_SCOPE];

// jsdom has no ResizeObserver or scrollIntoView, which cmdk calls on the highlight.
beforeEach(() => {
  setViewportWidth(VIEWPORT.desktop);
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
      unobserve() {}
    },
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// Opening a file renders Markdown and code, which takes longer than 5 s on a busy machine.
vi.setConfig({ testTimeout: 15_000 });

function renderDetail(scopes = WRITER) {
  renderWithProviders(
    <SkillDetail
      skill={pdfSkill()}
      marketplace={MARKETPLACE_FIXTURES[0]}
      marketplaces={MARKETPLACE_FIXTURES}
      bundles={BUNDLE_FIXTURES}
    />,
    { scopes },
  );
}

async function openLicense() {
  renderDetail();
  await userEvent.click(screen.getByRole('treeitem', { name: /LICENSE\.txt/ }));
}

describe('SkillDetail', () => {
  it('draws SKILL.md without its frontmatter, and Source shows the whole file', async () => {
    renderDetail();

    expect(screen.queryByText(/^name: pdf/)).not.toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Overview' })).toBeVisible();

    await userEvent.click(screen.getByRole('button', { name: 'Source' }));
    expect(screen.getByRole('region', { name: 'File source' })).toHaveTextContent('name: pdf');
  });

  it('shows the version and tags, and links View source to the folder at the commit', () => {
    renderDetail();

    expect(screen.getByText('v2.1.0')).toBeVisible();
    expect(screen.getByText('documents, forms, extraction')).toBeVisible();
    expect(screen.getByRole('link', { name: /View source/ })).toHaveAttribute(
      'href',
      `https://github.com/anthropics/skills/tree/${pdfSkill().commit}/skills/pdf`,
    );
  });

  it('loads a picked file once, showing a loading state meanwhile', async () => {
    const requests: Record<string, string>[] = [];
    let release!: () => void;
    const held = new Promise<void>((resolve) => (release = resolve));
    server.use(
      http.get('/api/skills/file', async ({ request }) => {
        requests.push(Object.fromEntries(new URL(request.url).searchParams));
        await held;
        return HttpResponse.json({
          data: { path: 'LICENSE.txt', content: 'All rights reserved.' },
        });
      }),
    );

    await openLicense();
    expect(screen.getByRole('status', { name: 'Loading the file' })).toBeVisible();
    release();
    expect(await screen.findByRole('region', { name: 'File source' })).toHaveTextContent(
      'All rights reserved.',
    );

    await userEvent.click(screen.getByRole('treeitem', { name: /SKILL\.md/ }));
    await userEvent.click(screen.getByRole('treeitem', { name: /LICENSE\.txt/ }));
    expect(requests).toEqual([
      { marketplace: 'anthropic-skills', path: 'skills/pdf', file: 'LICENSE.txt' },
    ]);
  });

  it('shows an unavailable file with the API message and retries it', async () => {
    let fail = true;
    server.use(
      http.get('/api/skills/file', () =>
        fail
          ? HttpResponse.json(
              { message: 'This Marketplace could not be loaded. Try again later.' },
              { status: 502 },
            )
          : HttpResponse.json({ data: { path: 'LICENSE.txt', content: 'All rights reserved.' } }),
      ),
    );

    await openLicense();
    expect(await screen.findByText('This marketplace is unavailable.')).toBeVisible();

    fail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('region', { name: 'File source' })).toHaveTextContent(
      'All rights reserved.',
    );
  });

  it('adds the skill to the favourites', async () => {
    server.use(http.put('/api/preferences', () => HttpResponse.json({})));
    renderDetail();

    await userEvent.click(screen.getByRole('button', { name: 'Add to favourites' }));

    expect(screen.getByRole('button', { name: 'Remove from favourites' })).toBeVisible();
  });

  it('lists the bundles that hold the skill with their agent counts', () => {
    renderDetail();

    expect(screen.getByText('In bundles (2)')).toBeVisible();
    expect(screen.getByText('Engineering basics')).toBeVisible();
    expect(screen.getByText('1 agent')).toBeVisible();
    expect(screen.getByText('Office documents')).toBeVisible();
    expect(screen.queryByText('Code review kit')).not.toBeInTheDocument();
  });

  it('adds only the new ref without replacing the stored list', async () => {
    let sent: UpdateBundleRequest | undefined;
    server.use(
      http.patch('/api/skills/bundles/code-review-kit', async ({ request }) => {
        sent = (await request.json()) as UpdateBundleRequest;
        const bundle = BUNDLE_FIXTURES[0]!;
        const skills = [...bundle.skills, ...bundleSkills(['pdf'])];
        return HttpResponse.json({ data: { ...bundle, skills } });
      }),
    );
    renderDetail();

    await userEvent.click(screen.getByRole('button', { name: 'Add to bundle' }));
    const list = await screen.findByRole('listbox', { name: 'Bundles' });
    await userEvent.click(within(list).getByText('Code review kit'));

    expect(sent).toEqual({ add_skills: [{ marketplace: 'anthropic-skills', path: 'skills/pdf' }] });
    expect(await screen.findByText('In bundles (3)')).toBeVisible();
  });

  it('leads with the whole description, the bundles it is in and the tools it asks for', () => {
    renderDetail();

    expect(screen.getByText(pdfSkill().description)).toBeVisible();
    expect(screen.getByText('In 2 bundles.')).toBeVisible();
    expect(screen.getByText('Tools it asks for')).toBeVisible();
    expect(screen.getByText('Bash')).toBeVisible();
  });

  it('says that no agent gets a skill in no bundle, and offers to add it', () => {
    renderWithProviders(
      <SkillDetail
        skill={{ ...pdfSkill(), tools: [] }}
        marketplaces={MARKETPLACE_FIXTURES}
        bundles={[]}
      />,
      { scopes: WRITER },
    );

    expect(screen.getByText('In no bundle, so no agent gets it yet.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Add to bundle' })).toBeVisible();
    expect(screen.getByText('None')).toBeVisible();
  });

  it('says how many agents use a skill that one bundle holds', () => {
    const one = BUNDLE_FIXTURES.find((b) => b.skills.some((skill) => skill.path === 'skills/pdf'))!;
    renderWithProviders(
      <SkillDetail
        skill={pdfSkill()}
        marketplaces={MARKETPLACE_FIXTURES}
        bundles={[{ ...one, agentCount: 3 }]}
      />,
      { scopes: WRITER },
    );

    expect(screen.getByText('In 1 bundle, used by 3 agents.')).toBeVisible();
  });

  it('counts a bundle that brings the skill with its whole plugin, and says through which', async () => {
    const plugin = { ...BUNDLE_PLUGIN, title: 'Paper kit', skills: bundleSkills(['pdf']) };
    renderWithProviders(
      <SkillDetail
        skill={pdfSkill()}
        marketplaces={MARKETPLACE_FIXTURES}
        bundles={[{ ...BUNDLE_FIXTURES[0]!, agentCount: 3, plugins: [plugin] }]}
      />,
      { scopes: WRITER },
    );

    expect(screen.getByText('In 1 bundle, used by 3 agents.')).toBeVisible();
    expect(screen.getByText('In bundles (1)')).toBeVisible();
    expect(screen.getByText('3 agents, through the plugin Paper kit')).toBeVisible();
    // It has the skill already, so it is not offered.
    await userEvent.click(screen.getByRole('button', { name: 'Add to bundle' }));
    expect(await screen.findByText('The skill is in every bundle.')).toBeVisible();
  });

  it("copies the skill's address from Share", async () => {
    const user = userEvent.setup();
    renderDetail();

    await user.click(screen.getByRole('button', { name: 'Share' }));

    await expect(navigator.clipboard.readText()).resolves.toBe(
      `${window.location.origin}/catalogs/skills/anthropic-skills/skills/pdf`,
    );
  });

  it('offers no bundle changes without skills:bundles:write', () => {
    renderDetail(ALL_TEST_SCOPES);

    expect(screen.queryByRole('button', { name: 'Add to bundle' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add' })).not.toBeInTheDocument();
  });
});
