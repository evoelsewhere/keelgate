import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { Factory } from '@keelgate/shared/api';

import { ExportTab } from './export-tab';
import { EXPORT, FILES, SUPPORT } from '../factories-mock-data';

const AT = `/api/agents/factories/${SUPPORT.id}/export`;
const changed = vi.fn();
let sent: unknown[];
const open = (factory: Factory = SUPPORT) =>
  renderWithProviders(<ExportTab factory={factory} onChanged={changed} />);

async function dialog() {
  await userEvent.click(screen.getByRole('button', { name: 'Export to a repository' }));
  return within(await screen.findByRole('dialog'));
}

beforeEach(() => {
  changed.mockClear();
  sent = [];
  document.body.removeAttribute('style');
  server.use(
    http.get(AT, () => HttpResponse.json(FILES)),
    http.post(AT, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json(EXPORT, { status: 201 });
    }),
    http.get('/api/agents/connectors', () =>
      HttpResponse.json({ data: [{ name: 'github-example-org', adapter: 'github_app' }] }),
    ),
    http.get('/api/agents/environment-suggestions', () =>
      HttpResponse.json({ repositories: ['example-org/agents'] }),
    ),
    http.get('/api/agents/repository-import-branches', () =>
      HttpResponse.json({ branches: ['live', 'main'], default: 'main' }),
    ),
  );
});

describe('a factory without a repository', () => {
  it('says what goes along and what stays, then opens the pull request', async () => {
    open();
    const d = await dialog();
    expect(
      await d.findByText(
        '2 agents, 1 trigger and 1 environment go into the repository, one file each.',
      ),
    ).toBeInTheDocument();
    const stays = within(d.getByRole('list', { name: 'What stays here' }));
    expect(stays.getAllByRole('listitem').map((l) => l.textContent)[0]).toBe(
      'The trigger any-commentIt starts agents of other factories too.',
    );
    const send = d.getByRole('button', { name: 'Open pull request' });
    expect(send).toBeDisabled();
    await d.findByRole('option', { name: 'example-org/agents' });
    await userEvent.selectOptions(d.getByLabelText('Repository'), 'example-org/agents');
    // The branch is named, since the factory follows it from then on.
    await waitFor(() => expect(d.getByLabelText('Branch')).toHaveValue('main'));
    await userEvent.clear(d.getByLabelText('Folder'));
    await userEvent.type(d.getByLabelText('Folder'), 'ops/agents');
    await userEvent.click(send);
    await waitFor(() => expect(changed).toHaveBeenCalled());
    expect(sent).toEqual([
      {
        connection: 'github-example-org',
        repository: 'example-org/agents',
        branch: 'main',
        folder: 'ops/agents',
      },
    ]);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('says why the pull request was not opened, and keeps what was chosen', async () => {
    server.use(
      http.post(AT, () =>
        HttpResponse.json(
          { message: 'the GitHub App may not open a pull request there' },
          { status: 422 },
        ),
      ),
    );
    open();
    const d = await dialog();
    await d.findByRole('option', { name: 'example-org/agents' });
    await userEvent.selectOptions(d.getByLabelText('Repository'), 'example-org/agents');
    await waitFor(() => expect(d.getByRole('button', { name: 'Open pull request' })).toBeEnabled());
    await userEvent.click(d.getByRole('button', { name: 'Open pull request' }));
    expect(
      await d.findByText('The GitHub App may not open a pull request there'),
    ).toBeInTheDocument();
    expect(d.getByLabelText('Repository')).toHaveValue('example-org/agents');
    expect(changed).not.toHaveBeenCalled();
  });

  it('cannot be sent when nothing can be written', async () => {
    server.use(
      http.get(AT, () => HttpResponse.json({ message: 'nothing to write' }, { status: 409 })),
    );
    open();
    const d = await dialog();
    expect(await d.findByText('Nothing to write')).toBeInTheDocument();
    expect(d.getByRole('button', { name: 'Open pull request' })).toBeDisabled();
  });

  it('waits for the merge until the person stops that', async () => {
    const stopped = vi.fn();
    server.use(
      http.delete(AT, () => {
        stopped();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    open({ ...SUPPORT, export: { ...EXPORT, error: 'GitHub could not be read.' } });
    expect(screen.getByRole('link', { name: 'example-org/agents#41' })).toHaveAttribute(
      'href',
      EXPORT.url,
    );
    expect(screen.getByText('GitHub could not be read.')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Export to a repository' }),
    ).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Stop waiting' }));
    await waitFor(() => expect(changed).toHaveBeenCalled());
    expect(stopped).toHaveBeenCalledTimes(1);
  });

  it('can be exported again after the pull request was closed', () => {
    open({ ...SUPPORT, export: { ...EXPORT, state: 'closed' } });
    // One sentence, not a link beside a text.
    expect(screen.getByText(/was closed without a merge/).textContent).toBe(
      'example-org/agents#41 was closed without a merge, so the factory stays here.',
    );
    expect(screen.getByRole('button', { name: 'Export to a repository' })).toBeInTheDocument();
  });

  it('downloads its files, or says why not', async () => {
    const saved = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved(this.download);
    });
    URL.createObjectURL = vi.fn(() => 'blob:factory');
    URL.revokeObjectURL = vi.fn();
    server.use(
      http.get(`${AT}/archive`, () => new HttpResponse('zip'), { once: true }),
      http.get(`${AT}/archive`, () =>
        HttpResponse.json({ message: 'Nothing can be written.' }, { status: 409 }),
      ),
    );
    open();
    const download = screen.getByRole('button', { name: 'Download' });
    await userEvent.click(download);
    await waitFor(() => expect(saved).toHaveBeenCalledWith('factory.zip'));
    await waitFor(() => expect(download).toBeEnabled());
    await userEvent.click(download);
    expect(await screen.findByText('Nothing can be written.')).toBeInTheDocument();
    expect(saved).toHaveBeenCalledTimes(1);
  });

  it('has nothing to download while it is empty', () => {
    open({ ...SUPPORT, agents: [], triggers: [] });
    expect(screen.getByRole('button', { name: 'Download' })).toBeDisabled();
    expect(screen.getByText(/There is nothing to download until/)).toBeInTheDocument();
  });
});
