import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { SuggestFromRepository } from './suggest-from-repository';
import { SUGGESTION } from '../services-mock-data';

const connectors = (data: object[]) =>
  http.get('/api/agents/connectors', () => HttpResponse.json({ data }));

async function open(onApply = vi.fn()) {
  renderWithProviders(<SuggestFromRepository onApply={onApply} />);
  await userEvent.click(screen.getByRole('button', { name: /Suggest from a repository/ }));
  return within(await screen.findByRole('dialog'));
}

describe('SuggestFromRepository', () => {
  beforeEach(() => document.body.removeAttribute('style'));

  it('reads a connected repository and applies only what stays ticked', async () => {
    let asked: unknown;
    server.use(
      connectors([{ name: 'github-acme', adapter: 'github_app' }]),
      http.get('/api/agents/environment-suggestions', () =>
        HttpResponse.json({ repositories: ['acme/shop'] }),
      ),
      http.post('/api/agents/environment-suggestions', async ({ request }) => {
        asked = await request.json();
        return HttpResponse.json(SUGGESTION);
      }),
    );
    const onApply = vi.fn();
    const dialog = await open(onApply);
    await dialog.findByRole('option', { name: 'acme/shop' });
    await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'acme/shop');
    await userEvent.click(dialog.getByRole('button', { name: 'Read' }));

    await userEvent.click(await dialog.findByRole('checkbox', { name: /Redis/ }));
    // The size has no file: it is ticked because files were read.
    await userEvent.click(dialog.getByRole('checkbox', { name: /Size Medium/ }));
    expect(dialog.getByText(/ghcr\.io\/acme\/ledger:3/)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Apply' }));

    expect(asked).toEqual({ repository: 'acme/shop', connection: 'github-acme' });
    expect(onApply).toHaveBeenCalledWith({
      sandboxImage: 'keelgate-go',
      software: [
        { name: 'postgresql', version: '18' },
        { name: 'node', version: '22' },
      ],
    });
  });

  it('sends the content of dropped files', async () => {
    let asked: unknown;
    server.use(
      connectors([]),
      http.post('/api/agents/environment-suggestions', async ({ request }) => {
        asked = await request.json();
        return HttpResponse.json(SUGGESTION);
      }),
    );
    const dialog = await open();
    await userEvent.click(dialog.getByRole('button', { name: 'Files' }));
    await userEvent.upload(
      dialog.getByLabelText('Project files'),
      new File(['module x'], 'go.mod'),
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Read' }));
    await dialog.findByText('Suggested');
    expect(asked).toEqual({ files: [{ name: 'go.mod', content: 'module x' }] });
  });

  it('shows a refusal and offers nothing to apply', async () => {
    server.use(
      connectors([]),
      http.post('/api/agents/environment-suggestions', () =>
        HttpResponse.json(
          { code: 'repository_not_found', message: 'the repository was not found' },
          { status: 422 },
        ),
      ),
    );
    const dialog = await open();
    await userEvent.type(dialog.getByLabelText('Repository'), 'acme/secret');
    await userEvent.click(dialog.getByRole('button', { name: 'Read' }));
    expect(await dialog.findByText('The repository was not found')).toBeInTheDocument();
    expect(dialog.queryByRole('button', { name: 'Apply' })).not.toBeInTheDocument();
  });
});
