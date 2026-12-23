import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh }),
}));

import { ImagesPage } from './images-page';
import { IMAGE_LIST } from './images-mock-data';

const WRITE = ['platform:sandbox-images:write'];
const show = (props: Partial<Parameters<typeof ImagesPage>[0]> = {}, scopes = WRITE) =>
  renderWithProviders(<ImagesPage images={IMAGE_LIST} apiAuthoring error={null} {...props} />, {
    scopes,
  });

async function act(image: string, item: string) {
  await userEvent.click(screen.getByRole('button', { name: `Actions for ${image}` }));
  await userEvent.click(await screen.findByRole('menuitem', { name: item }));
}

describe('ImagesPage', () => {
  // A test that ends with a dialog open leaves the lock it put on the page.
  beforeEach(() => document.body.removeAttribute('style'));

  it('offers changes on console images only and says why', () => {
    show();
    expect(screen.queryByRole('button', { name: 'Actions for acme-go' })).not.toBeInTheDocument();
    expect(screen.getByText('Change it in its file')).toBeInTheDocument();
    expect(screen.getByText('Provided by the platform')).toBeInTheDocument();
    expect(screen.getByText('unauthorized: the token has expired')).toBeInTheDocument();
  });

  it('offers no change without the scope', () => {
    show({}, []);
    expect(screen.queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Add image/ })).toBeDisabled();
  });

  it('shows the verdict before it asks for a name, and keeps no password after', async () => {
    let added: unknown;
    server.use(
      http.post('/api/agents/sandbox-images/check', () =>
        HttpResponse.json({
          image: 'registry.acme.example/team/go-tools:1',
          digest: `sha256:${'f'.repeat(64)}`,
          base_version: '1.0.0',
        }),
      ),
      http.post('/api/agents/sandbox-images', async ({ request }) => {
        added = await request.json();
        return HttpResponse.json({ name: 'go-tools' }, { status: 201 });
      }),
    );
    show();
    await userEvent.click(screen.getByRole('button', { name: /Add image/ }));
    const dialog = within(screen.getByRole('dialog'));
    await userEvent.type(
      dialog.getByLabelText('Image reference'),
      'registry.acme.example/team/go-tools:1',
    );
    await userEvent.click(dialog.getByRole('switch', { name: /needs a sign-in/ }));
    await userEvent.type(dialog.getByLabelText('User name'), 'robot');
    await userEvent.type(dialog.getByLabelText('Password or access token'), 'hunter2');
    expect(dialog.queryByLabelText('Name')).not.toBeInTheDocument();

    await userEvent.click(dialog.getByRole('button', { name: 'Check' }));
    expect(await dialog.findByText('This image can be used')).toBeInTheDocument();
    expect(dialog.getByLabelText('Name')).toHaveValue('go-tools');
    await userEvent.click(dialog.getByRole('button', { name: 'Add image' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(added).toMatchObject({ name: 'go-tools', username: 'robot', password: 'hunter2' });
    expect(document.body.innerHTML).not.toContain('hunter2');
  });

  it('keeps the form on a stale change and loads the new state', async () => {
    let sent: Record<string, unknown> = {};
    server.use(
      http.patch('/api/agents/sandbox-images/payments-toolchain', async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ code: 'conflict', message: 'changed' }, { status: 409 });
      }),
      http.get('/api/agents/sandbox-images', () =>
        HttpResponse.json({
          api_authoring: true,
          sandbox_images: [{ ...IMAGE_LIST[2], description: 'Theirs', version: 4 }],
        }),
      ),
    );
    show();
    await act('payments-toolchain', 'Edit');
    const description = screen.getByLabelText('Description');
    await userEvent.clear(description);
    await userEvent.type(description, 'Mine');
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));

    expect(await screen.findByText(/Someone else changed this image/)).toBeInTheDocument();
    expect(description).toHaveValue('Mine');
    // Saved credentials are kept without being sent.
    expect(sent).not.toHaveProperty('password');
    expect(sent.version).toBe(3);
    await userEvent.click(screen.getByRole('button', { name: 'Discard my changes and load it' }));
    await waitFor(() => expect(description).toHaveValue('Theirs'));
  });

  it('names the environments that hold an image it cannot delete', async () => {
    server.use(
      http.delete('/api/agents/sandbox-images/data-notebooks', () =>
        HttpResponse.json(
          { code: 'image_in_use', message: 'in use', details: { environments: ['reports'] } },
          { status: 409 },
        ),
      ),
    );
    show();
    await act('data-notebooks', 'Delete');
    await userEvent.click(screen.getByRole('button', { name: 'Delete image' }));
    expect(await screen.findByText(/Environments use this image: reports/)).toBeInTheDocument();
  });
});
