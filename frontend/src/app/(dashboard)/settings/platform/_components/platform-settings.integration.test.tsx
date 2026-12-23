/** Integration tests for the platform settings page, with the BFF served by MSW. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { PlatformSettingsView } from '../_types';
import { CHANGED_SETTINGS, DEFAULT_SETTINGS, fromFile, view } from './platform-settings-mock-data';
import { PlatformSettingsPage } from './platform-settings-page';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

const SCOPES = ['platform:settings:read', 'platform:settings:write'];
let writes: { method: string; key: string; body: unknown }[];

function serve(data: PlatformSettingsView = view(CHANGED_SETTINGS)) {
  server.use(
    http.get('/api/platform-settings', () => HttpResponse.json({ data })),
    http.put('/api/platform-settings/:key', async ({ request, params }) => {
      writes.push({ method: 'PUT', key: String(params.key), body: await request.json() });
      return HttpResponse.json({ data: {} });
    }),
    http.delete('/api/platform-settings/:key', ({ params }) => {
      writes.push({ method: 'DELETE', key: String(params.key), body: null });
      return HttpResponse.json({ data: {} });
    }),
  );
}

const show = (scopes = SCOPES) => renderWithProviders(<PlatformSettingsPage />, { scopes });
const card = async (name: string) => within(await screen.findByRole('region', { name }));

beforeEach(() => {
  writes = [];
  refresh.mockClear();
});

describe('platform settings page', () => {
  it('saves one setting on its own, with the version it showed', async () => {
    serve();
    show();
    const name = await card('Product name');
    const input = name.getByRole('textbox', { name: 'Name' });
    await userEvent.clear(input);
    await userEvent.type(input, 'Acme');
    await userEvent.click(name.getByRole('button', { name: 'Save name' }));
    await waitFor(() => expect(name.getByRole('status')).toHaveTextContent('Saved.'));
    expect(writes).toEqual([
      { method: 'PUT', key: 'product_name', body: { value: 'Acme', version: 2 } },
    ]);
  });

  it('asks before events are deleted and says how many days remain', async () => {
    serve();
    show();
    const retention = await card('Days events are kept');
    const input = retention.getByRole('spinbutton', { name: 'Days' });
    await userEvent.clear(input);
    await userEvent.type(input, '7');
    await userEvent.click(retention.getByRole('button', { name: 'Save days' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent(
      'Only the events of the last 7 days remain, instead of 90 days',
    );
    expect(writes).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep 7 days' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toEqual({ value: 7, version: 3 });
  });

  it('asks as well when the default keeps events for less time', async () => {
    serve();
    show();
    const retention = await card('Days events are kept');
    await userEvent.click(retention.getByRole('button', { name: 'Restore default days' }));
    const dialog = await screen.findByRole('dialog');
    expect(writes).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep 30 days' }));
    await waitFor(() => expect(writes).toMatchObject([{ method: 'DELETE' }]));
  });

  it('saves more days without asking', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const retention = await card('Days events are kept');
    const input = retention.getByRole('spinbutton', { name: 'Days' });
    await userEvent.clear(input);
    await userEvent.type(input, '60');
    await userEvent.click(retention.getByRole('button', { name: 'Save days' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('shows a value of a file as read-only and says so', async () => {
    serve(view(fromFile('product_name')));
    show();
    const name = await card('Product name');
    expect(name.getByRole('textbox', { name: 'Name' })).toHaveAttribute('readonly');
    expect(name.getByText(/set in a configuration file/)).toBeInTheDocument();
    expect(name.queryByRole('button')).not.toBeInTheDocument();
  });

  it('offers no change without the write scope', async () => {
    serve();
    show(['platform:settings:read']);
    const sizes = await card('Environment sizes');
    expect(sizes.queryByRole('button')).not.toBeInTheDocument();
  });

  it('explains once that another organization manages the platform', async () => {
    server.use(
      http.get('/api/platform-settings', () =>
        HttpResponse.json({ code: 'not_platform_tenant', message: 'no' }, { status: 403 }),
      ),
    );
    show();
    expect(await screen.findByText(/spec.managesPlatform: true/)).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('keeps what the server refused on screen with the current value', async () => {
    serve();
    server.use(
      http.put('/api/platform-settings/:key', () =>
        HttpResponse.json({ code: 'conflict', message: 'changed' }, { status: 409 }),
      ),
    );
    show();
    const name = await card('Product name');
    const input = name.getByRole('textbox', { name: 'Name' });
    await userEvent.type(input, ' 2');
    await userEvent.click(name.getByRole('button', { name: 'Save name' }));
    expect(await name.findByRole('alert')).toHaveTextContent('Someone else changed this setting');
    expect(input).toHaveValue('Northwind Agents');
  });

  it('saves a theme only after it passed, and previews it until then', async () => {
    serve(view(DEFAULT_SETTINGS));
    server.use(
      http.post('/api/platform-settings/theme-check', async ({ request }) => {
        const { theme } = (await request.json()) as { theme: string };
        return HttpResponse.json({
          data: theme.includes('bad')
            ? { ok: false, errors: [{ path: 'bad', message: 'unknown top-level key' }] }
            : {
                ok: true,
                css: 'html{--x:1}',
                product_name: 'Acme',
                logo: { dark: '/d.svg', light: '/l.svg' },
                warnings: [],
                ignored: [],
              },
        });
      }),
    );
    show();
    const theme = await card('Theme');
    const editor = theme.getByRole('textbox', { name: 'Theme document (YAML)' });
    const save = theme.getByRole('button', { name: 'Save theme' });

    await userEvent.type(editor, 'bad: 1');
    expect(save).toBeDisabled();
    await userEvent.click(theme.getByRole('button', { name: 'Check and preview' }));
    expect(await theme.findByText('bad: unknown top-level key')).toBeInTheDocument();
    expect(save).toBeDisabled();

    await userEvent.clear(editor);
    await userEvent.type(theme.getByRole('textbox', { name: 'Name in the theme' }), 'Acme');
    expect(editor).toHaveValue('keelgateVersion: "1.0.0"\nproductName: Acme\n');
    await userEvent.click(theme.getByRole('button', { name: 'Check and preview' }));
    await waitFor(() => expect(save).toBeEnabled());
    expect(document.querySelector('style[data-theme-preview]')).toHaveTextContent('--x:1');

    await userEvent.keyboard('{Escape}');
    expect(document.querySelector('style[data-theme-preview]')).toBeNull();
    await userEvent.click(save);
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(writes).toEqual([
      {
        method: 'PUT',
        key: 'theme',
        body: { value: 'keelgateVersion: "1.0.0"\nproductName: Acme\n', version: 0 },
      },
    ]);
    expect(theme.getByText(/theme=default/)).toBeInTheDocument();
  });

  it('leaves the theme to the mounted file', async () => {
    serve(view(CHANGED_SETTINGS, { theme_file: true }));
    show();
    const theme = await card('Theme');
    expect(theme.getByText(/A theme file is mounted/)).toBeInTheDocument();
    expect(theme.queryByRole('button', { name: 'Save theme' })).not.toBeInTheDocument();
  });
});
