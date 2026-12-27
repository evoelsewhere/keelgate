/** A source's page against a mocked BFF. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import type { SkillSourceDetail } from '@keelgate/shared/api';
import { SKILLS_WRITE_SCOPE } from '../../../_types';
import { keepNotice } from '../../../_utils/accept-notice';
import { BUNDLE_FIXTURES } from '../../../_components/bundle-story-fixtures';
import {
  sourceDetail,
  sourceSummary,
  updateDraft,
  uploadsDetail,
} from '../../../_components/source-story-fixtures';
import { SourcePage } from './source-page';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push, refresh: vi.fn() }) }));

const WRITER = [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE];
const page = (source: SkillSourceDetail, scopes = WRITER) =>
  renderWithProviders(<SourcePage initialSource={source} initialError={null} />, { scopes });

beforeEach(() => {
  push.mockReset();
  server.use(http.get('/api/skills/bundles', () => HttpResponse.json({ data: BUNDLE_FIXTURES })));
});

describe('SourcePage', () => {
  it('opens the preview of an update', async () => {
    server.use(
      http.post('/api/skills/sources/acme-tools/check', () =>
        HttpResponse.json({ data: { source: sourceSummary(), draft: updateDraft() } }),
      ),
    );
    page(sourceDetail({ updateAvailable: true }));

    await userEvent.click(screen.getByRole('button', { name: 'Review update' }));

    await waitFor(() =>
      expect(push).toHaveBeenCalledWith('/catalogs/drafts/draft-update?source=acme-tools'),
    );
  });

  it('says when there is no newer version', async () => {
    server.use(
      http.post('/api/skills/sources/acme-tools/check', () =>
        HttpResponse.json({ data: { source: sourceSummary(), draft: null } }),
      ),
      http.get('/api/skills/sources/acme-tools', () => HttpResponse.json({ data: sourceDetail() })),
    );
    page(sourceDetail());

    await userEvent.click(screen.getByRole('button', { name: 'Check for updates' }));

    expect(await screen.findByText('No newer version.')).toBeVisible();
  });

  it('sends only what an edit changes, and offers following to the organization only', async () => {
    let body: unknown;
    server.use(
      http.put('/api/skills/sources/acme-tools', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ data: sourceDetail({ origin: 'internal', follow: true }) });
      }),
    );
    page(sourceDetail());

    await userEvent.click(screen.getByRole('button', { name: 'Edit' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).queryByRole('switch')).not.toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: 'My organization' }));
    await userEvent.click(within(dialog).getByRole('switch'));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(body).toEqual({ version: 2, origin: 'internal', follow: true }));
  });

  it('names the bundles and agents that hold a skill instead of removing it', async () => {
    page(uploadsDetail());

    await userEvent.click(screen.getByRole('button', { name: 'Remove Triage' }));

    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('link', { name: 'Code review kit' })).toHaveAttribute(
      'href',
      '/catalogs/bundles/code-review-kit',
    );
    expect(await within(dialog).findByText(/^Used by /)).toBeVisible();
    expect(within(dialog).queryByRole('button', { name: 'Remove' })).not.toBeInTheDocument();
  });

  it('removes a free uploaded skill and offers each as a download', async () => {
    const removed: string[] = [];
    server.use(
      http.delete('/api/skills/uploads/skills/:name', ({ params }) => {
        removed.push(String(params.name));
        return new HttpResponse(null, { status: 204 });
      }),
      http.get('/api/skills/sources/uploads', () => HttpResponse.json({ data: uploadsDetail() })),
    );
    page(uploadsDetail());

    expect(screen.getByRole('link', { name: 'Download Release notes' })).toHaveAttribute(
      'href',
      '/api/skills/sources/uploads/archive/release-notes',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Remove Release notes' }));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }),
    );

    await waitFor(() => expect(removed).toEqual(['release-notes']));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    // Another uploaded skill is left, so the page stays.
    expect(push).not.toHaveBeenCalled();
  });

  it('leaves the page of the uploads with the last skill', async () => {
    server.use(
      http.delete(
        '/api/skills/uploads/skills/:name',
        () => new HttpResponse(null, { status: 204 }),
      ),
    );
    const uploads = uploadsDetail();
    page({ ...uploads, skills: uploads.skills.slice(0, 1) });

    await userEvent.click(screen.getByRole('button', { name: 'Remove Release notes' }));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }),
    );

    await waitFor(() => expect(push).toHaveBeenCalledWith('/catalogs/sources'));
  });

  it('shows the server’s refusal of a removal', async () => {
    server.use(
      http.delete('/api/skills/sources/acme-tools', () =>
        HttpResponse.json(
          { code: 'in_use', message: 'Bundles hold these skills: review.' },
          { status: 409 },
        ),
      ),
    );
    page(sourceDetail({ bundles: [] }));

    await userEvent.click(screen.getByRole('button', { name: 'More actions for Acme tools' }));
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove' }));
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }),
    );

    expect(await screen.findByText('Bundles hold these skills: review.')).toBeVisible();
    expect(push).not.toHaveBeenCalled();
  });

  it('keeps a declared source and a reader without skills:write read-only', () => {
    const { unmount } = page({
      ...sourceSummary({ declared: true, skillCount: null }),
      plugins: [],
      skills: [],
      bundles: [],
    });
    expect(screen.getByText(/Managed in files\./)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    unmount();

    page(sourceDetail({ updateAvailable: true }), ALL_TEST_SCOPES);
    expect(screen.queryByRole('button', { name: 'Review update' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
  });

  it('names the bundles an import made', () => {
    keepNotice('acme-tools', {
      bundles: [{ slug: 'docs', skills: 2 }],
      warnings: [],
      update: false,
    });
    page(sourceDetail());

    expect(screen.getByText(/New bundles:/)).toBeVisible();
  });
});
