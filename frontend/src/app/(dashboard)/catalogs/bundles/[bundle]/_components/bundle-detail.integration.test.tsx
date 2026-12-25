/** Integration tests for the bundle page: removing a skill, deleting the bundle, and who may change it. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import type { UpdateBundleRequest } from '@keelgate/shared/api';
import { BUNDLE_AGENTS, bundleFixture } from '../../../_components/bundle-story-fixtures';
import { BUNDLE_PLUGIN } from '../../../_components/plugin-story-fixtures';
import { MARKETPLACE_FIXTURES } from '../../../_components/skills-story-fixtures';
import { BUNDLES_WRITE_SCOPE, type BundleAgent } from '../../../_types';
import { BundleDetail, LAST_ITEM, stopGetting } from './bundle-detail';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push, refresh: vi.fn() }) }));

const WRITER = [...ALL_TEST_SCOPES, BUNDLES_WRITE_SCOPE];

function renderBundle(
  slug = 'code-review-kit',
  agents: BundleAgent[] | null = BUNDLE_AGENTS,
  scopes = WRITER,
) {
  renderWithProviders(
    <BundleDetail
      initialBundle={bundleFixture(slug)}
      agents={agents}
      marketplaces={MARKETPLACE_FIXTURES}
    />,
    { scopes },
  );
}

/** Delete is in the header's menu. */
async function askToDelete() {
  screen.getByRole('button', { name: /^More actions for/ }).focus();
  await userEvent.keyboard('{Enter}');
  await userEvent.click(screen.getByRole('menuitem', { name: 'Delete' }));
}

/** Answers each PATCH with the bundle as sent, and records the bodies. */
function acceptPatches() {
  const sent: UpdateBundleRequest[] = [];
  server.use(
    http.patch('/api/skills/bundles/:slug', async ({ request, params }) => {
      const body = (await request.json()) as UpdateBundleRequest;
      sent.push(body);
      const bundle = bundleFixture(String(params.slug));
      const keep = (s: { marketplace: string; path: string }) =>
        !body.remove_skills?.some((r) => r.marketplace === s.marketplace && r.path === s.path);
      return HttpResponse.json({ data: { ...bundle, skills: bundle.skills.filter(keep) } });
    }),
  );
  return sent;
}

beforeEach(() => push.mockReset());

describe('BundleDetail', () => {
  it('asks before removing a skill from a bundle agents have, naming them', async () => {
    const sent = acceptPatches();
    renderBundle();

    await userEvent.click(screen.getByRole('button', { name: 'Remove Code review' }));
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).getByText(
        'Code Reviewer, Release Bot and Contract Summariser stop getting it in new runs.',
      ),
    ).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));

    expect(sent[0]).toEqual({
      remove_skills: [expect.objectContaining({ path: expect.stringMatching(/code-review/) })],
    });
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Remove Code review' })).not.toBeInTheDocument(),
    );
  });

  it('removes a skill without asking while no agent has the bundle', async () => {
    const sent = acceptPatches();
    renderBundle('design-studio', []);

    await userEvent.click(screen.getByRole('button', { name: 'Remove Canvas design' }));

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(sent).toHaveLength(1);
  });

  it('blocks removing the last skill and points to Delete', async () => {
    const sent = acceptPatches();
    const bundle = bundleFixture('code-review-kit');
    renderWithProviders(
      <BundleDetail
        initialBundle={{ ...bundle, skills: bundle.skills.slice(0, 1) }}
        agents={BUNDLE_AGENTS}
        marketplaces={MARKETPLACE_FIXTURES}
      />,
      { scopes: WRITER },
    );

    const remove = screen.getByRole('button', { name: 'Remove Code review' });
    expect(remove).toBeDisabled();
    await userEvent.hover(remove.parentElement!);
    expect((await screen.findAllByText(LAST_ITEM)).length).toBeGreaterThan(0);
    expect(sent).toHaveLength(0);
  });

  it('removes a whole plugin, and says what each harness leaves out of it', async () => {
    const sent = acceptPatches();
    renderWithProviders(
      <BundleDetail
        initialBundle={{ ...bundleFixture('code-review-kit'), plugins: [BUNDLE_PLUGIN] }}
        agents={[{ ...BUNDLE_AGENTS[0]!, framework: 'codex' }]}
        marketplaces={MARKETPLACE_FIXTURES}
      />,
      { scopes: WRITER },
    );
    expect(
      screen.getByText(
        'This plugin loses 2 hooks and 1 language server on Claude Code and Evo Harness, and 4 hooks on Codex.',
      ),
    ).toBeVisible();
    // The agent's row says what its own harness loses.
    expect(screen.getByText('This plugin loses 4 hooks on Codex.')).toBeVisible();
    expect(screen.getByText('2 programs to accept')).toBeVisible();

    await userEvent.click(screen.getByRole('button', { name: 'Remove Code Review' }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));

    expect(sent[0]).toEqual({ remove_plugins: [{ source: 'official', name: 'code-review' }] });
  });

  it('deletes the bundle after the confirm and returns to the Bundles tab', async () => {
    server.use(
      http.delete(
        '/api/skills/bundles/code-review-kit',
        () => new HttpResponse(null, { status: 204 }),
      ),
    );
    renderBundle();

    await askToDelete();
    const confirm = within(await screen.findByRole('dialog'));
    expect(
      confirm.getByText(
        '3 agents lose its skills in new runs: Code Reviewer, Release Bot and Contract Summariser.',
      ),
    ).toBeVisible();
    await userEvent.click(confirm.getByRole('button', { name: 'Delete' }));

    expect(push).toHaveBeenCalledWith('/catalogs?tab=bundles');
  });

  it('shows a refused delete in the confirm', async () => {
    server.use(
      http.delete('/api/skills/bundles/code-review-kit', () =>
        HttpResponse.json({ message: 'Not allowed.' }, { status: 403 }),
      ),
    );
    renderBundle();

    await askToDelete();
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(await within(dialog).findByText('Not allowed.')).toBeVisible();
    expect(push).not.toHaveBeenCalled();
  });

  it.each([
    ['a bundle declared in git', 'office-documents', WRITER],
    ['a caller without skills:bundles:write', 'code-review-kit', ALL_TEST_SCOPES],
  ])('offers no changes to %s', (_, slug, scopes) => {
    renderBundle(slug, BUNDLE_AGENTS, scopes);

    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^More actions for/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Remove / })).not.toBeInTheDocument();
  });

  it('names three agents and counts the rest', () => {
    const agents = ['A', 'B', 'C', 'D', 'E'].map((name) => ({ ...BUNDLE_AGENTS[0]!, name }));
    expect(stopGetting(agents)).toBe('A, B, C and 2 more stop getting');
    expect(stopGetting(agents.slice(0, 1))).toBe('A stops getting');
  });
});
