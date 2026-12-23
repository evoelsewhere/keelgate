/** Integration tests for the MCP server form a plugin fills in. */
import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { PluginDetail } from '@keelgate/shared/api';
import { OPTIONS_PLUGIN } from '../../catalogs/_components/plugin-story-fixtures';
import type { McpServerRow } from '../_types';
import { FILE_MANAGED } from './server-form';
import { ServerFormFromPlugin } from './server-form-from-plugin';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push, refresh: vi.fn() }) }));

vi.setConfig({ testTimeout: 15_000 });

const writes = ['platform:read', 'platform:write'];
const ADD = 'official/support-desk/slack';

function answer(url: string, headers = true) {
  const plugin: PluginDetail = {
    ...OPTIONS_PLUGIN,
    components: OPTIONS_PLUGIN.components.map((c) =>
      c.name === 'slack'
        ? {
            ...c,
            filled: {
              url,
              ...(headers && {
                headers: [
                  {
                    name: 'Authorization',
                    credential: true,
                    prefix: 'Bearer ',
                    label: 'Bot token',
                  },
                  { name: 'X-Region', value: 'us' },
                ],
              }),
            },
          }
        : c,
    ),
  };
  server.use(
    http.get('/api/skills/plugins/official/support-desk', () =>
      HttpResponse.json({ data: plugin }),
    ),
  );
}

describe('ServerFormFromPlugin', () => {
  it('fills everything but the secret, then records the connection and returns', async () => {
    answer('https://slack.example.com/mcp');
    let created: unknown;
    let recorded: unknown;
    server.use(
      http.post('/api/mcp-servers', async ({ request }) => {
        created = await request.json();
        return HttpResponse.json({ name: 'slack' }, { status: 201 });
      }),
      http.put('/api/skills/plugins/official/support-desk/servers/slack', async ({ request }) => {
        recorded = await request.json();
        return HttpResponse.json({ data: OPTIONS_PLUGIN });
      }),
    );
    renderWithProviders(<ServerFormFromPlugin add={ADD} servers={[]} />, { scopes: writes });

    const dialog = within(await screen.findByRole('dialog', { name: 'Add MCP server' }));
    expect(dialog.getByLabelText('Address')).toHaveValue('https://slack.example.com/mcp');
    const secret = dialog.getByLabelText('Bot token');
    expect(secret).toHaveValue('');
    await userEvent.type(secret, 'xoxb-1');
    await userEvent.click(dialog.getByRole('button', { name: 'Add server' }));

    await vi.waitFor(() =>
      expect(push).toHaveBeenCalledWith('/catalogs/plugins/official/support-desk'),
    );
    expect(created).toMatchObject({
      name: 'slack',
      auth_headers: [{ name: 'Authorization', prefix: 'Bearer ', value: 'xoxb-1' }],
      headers: [{ name: 'X-Region', value: 'us' }],
    });
    expect(recorded).toEqual({ server: 'slack', digest: 'slack'.padEnd(64, '0') });
  });

  it('shows an unfilled placeholder of the address on its field', async () => {
    answer('https://${SUBDOMAIN}.example.com/mcp', false);
    renderWithProviders(<ServerFormFromPlugin add={ADD} servers={[]} />, { scopes: writes });

    expect(await screen.findByText('Replace ${SUBDOMAIN} with your own value.')).toBeVisible();
  });

  it('does not open the add form for a changed server that a file manages', async () => {
    server.use(
      http.get('/api/skills/plugins/official/support-desk', () =>
        HttpResponse.json({ data: OPTIONS_PLUGIN }),
      ),
    );
    const servers = [{ name: 'docs', item: { managed_by: 'file' } } as McpServerRow];
    renderWithProviders(
      <ServerFormFromPlugin add="official/support-desk/docs" servers={servers} />,
      { scopes: writes },
    );

    expect(await screen.findByText(FILE_MANAGED)).toBeVisible();
    expect(screen.queryByRole('button', { name: /server|changes/i })).toBeNull();
    expect(screen.queryByLabelText('Address')).toBeNull();
  });

  it('says which permission is missing', async () => {
    answer('https://slack.example.com/mcp');
    renderWithProviders(<ServerFormFromPlugin add={ADD} servers={[]} />, {
      scopes: ['platform:read'],
    });

    expect(await screen.findByText(/platform:mcp-servers:write/)).toBeVisible();
  });
});
