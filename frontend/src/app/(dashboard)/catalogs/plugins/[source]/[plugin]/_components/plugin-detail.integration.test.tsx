/** Integration tests for the plugin page: what an agent gets, programs, servers and read only. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import { setViewportWidth, VIEWPORT } from '@keelgate/test-utils/viewport';
import {
  CLAUDE_PLUGIN,
  LEGACY_PLUGIN,
  OPTIONS_PLUGIN,
} from '../../../../_components/plugin-story-fixtures';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PluginDetailOption } from '@keelgate/shared/api';
import { FILE_MANAGED } from '../../../../../mcp-gateway/_components/server-form';
import { BUNDLES_WRITE_SCOPE, SKILLS_WRITE_SCOPE } from '../../../../_types';
import { PluginDetailView } from './plugin-detail';
import {
  commandLine,
  connectionOf,
  harnessNames,
  programSettings,
  scriptsOf,
  supportRows,
} from './plugin-words';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));

vi.setConfig({ testTimeout: 20_000 });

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
  server.use(
    http.get('/api/skills/plugins/:source/:name/file', ({ request }) => {
      const path = new URL(request.url).searchParams.get('path')!;
      return HttpResponse.json({ data: { path, content: `body of ${path}`, type: 'text' } });
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const WRITER = [...ALL_TEST_SCOPES, SKILLS_WRITE_SCOPE, BUNDLES_WRITE_SCOPE];

const render = (plugin = CLAUDE_PLUGIN, scopes = WRITER) =>
  renderWithProviders(<PluginDetailView plugin={plugin} bundles={[]} servers={['linear']} />, {
    scopes,
  });

const region = (name: string) => within(screen.getByRole('region', { name }));

describe('PluginDetailView', () => {
  it('asks before it accepts a program, naming the command and sending the digest seen', async () => {
    let sent: unknown;
    server.use(
      http.put('/api/skills/plugins/official/code-review/programs', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ data: CLAUDE_PLUGIN });
      }),
    );
    render();
    const programs = region('Programs');
    const stop = within(programs.getByRole('group', { name: 'Stop-1' }));
    expect(stop.getByText(/Changed since it was accepted/)).toBeVisible();

    await userEvent.click(stop.getByRole('button', { name: 'Accept…' }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getByText('python3 "${CLAUDE_PLUGIN_ROOT}/scripts/lint.py"')).toBeVisible();
    expect(sent).toBeUndefined();
    await userEvent.click(dialog.getByRole('button', { name: 'Accept' }));

    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(sent).toEqual({
      accept: [{ id: 'hook:Stop-1', digest: 'hook-Stop-1'.padEnd(64, '0') }],
    });
  });

  it('says beside accepting that a downloaded package is not part of the plugin', () => {
    render();
    const programs = region('Programs');
    const said = /which is not part of this plugin/;

    expect(programs.getByRole('group', { name: 'local-search' })).toHaveTextContent(said);
    expect(programs.getByRole('group', { name: 'Stop-1' })).not.toHaveTextContent(said);
  });

  it('opens the script a command names in the file browser', async () => {
    render();

    await userEvent.click(screen.getByRole('link', { name: 'Read hooks/guard.sh' }));

    expect(await region('Files').findByText('body of hooks/guard.sh')).toBeVisible();
  });

  it('shows states and no switches without the write scopes', () => {
    render(CLAUDE_PLUGIN, ALL_TEST_SCOPES);

    expect(screen.queryByRole('button', { name: 'Accept…' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Take back' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Add to bundle' })).toBeNull();
    expect(region('Programs').getByText(/Accepted by Dana Admin/)).toBeVisible();
  });

  it('puts a refused option value on its field', async () => {
    server.use(
      http.put('/api/skills/plugins/official/support-desk/options', () =>
        HttpResponse.json(
          { message: 'No.', details: { fields: { max_tickets: 'At most 100.' } } },
          { status: 400 },
        ),
      ),
    );
    render(OPTIONS_PLUGIN);

    await userEvent.type(screen.getByLabelText('Tickets per run'), '500');
    await userEvent.click(screen.getByRole('button', { name: 'Save options' }));

    expect(await screen.findByText('At most 100.')).toBeVisible();
    expect(screen.queryByLabelText('API token (required)')).toBeNull();
  });

  /** The options section with one option, and what a save sends. */
  function oneOption(option: Partial<PluginDetailOption>) {
    const sent: unknown[] = [];
    server.use(
      http.put('/api/skills/plugins/official/support-desk/options', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ data: OPTIONS_PLUGIN });
      }),
    );
    const base = {
      key: 'x',
      type: 'string' as const,
      title: 'Option',
      required: false,
      sensitive: false,
      choices: [],
      multiple: false,
      set: false,
      usedBy: [],
    };
    render({ ...OPTIONS_PLUGIN, options: [{ ...base, ...option }] });
    const save = async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Save options' }));
      await waitFor(() => expect(sent).toHaveLength(1));
      return sent[0];
    };
    return save;
  }

  it('shows an option that is on by default as on, and saves it as off', async () => {
    const save = oneOption({ type: 'boolean', default: 'true' });
    const toggle = screen.getByRole('switch', { name: 'Option' });
    expect(toggle).toBeChecked();
    await userEvent.click(toggle);
    expect(await save()).toEqual({ values: { x: false } });
  });

  it('can save off for a yes or no option with no value', async () => {
    const save = oneOption({ type: 'boolean' });
    const toggle = screen.getByRole('switch', { name: 'Option' });
    expect(toggle).not.toBeChecked();
    await userEvent.dblClick(toggle);
    expect(toggle).not.toBeChecked();
    expect(await save()).toEqual({ values: { x: false } });
  });

  it('takes the values of a list without fixed choices one per line', async () => {
    const save = oneOption({ type: 'array', multiple: true, set: true, value: ['a.example'] });
    const field = screen.getByLabelText('Option');
    expect(field).toHaveValue('a.example');
    await userEvent.type(field, '{enter} b.example {enter}');
    expect(await save()).toEqual({ values: { x: ['a.example', 'b.example'] } });
  });

  it('sends a list of numbers as numbers', async () => {
    const save = oneOption({ type: 'number', multiple: true });
    await userEvent.type(screen.getByLabelText('Option'), '80{enter}443');
    expect(await save()).toEqual({ values: { x: [80, 443] } });
  });

  it('sends the numbers that were ticked as numbers', async () => {
    const save = oneOption({ type: 'number', multiple: true, choices: ['80', '443'] });
    await userEvent.click(screen.getByRole('checkbox', { name: '443' }));
    expect(await save()).toEqual({ values: { x: [443] } });
  });

  it('counts a connection whose MCP server is gone as not connected', () => {
    render(OPTIONS_PLUGIN);
    const docs = within(region('Servers').getByRole('group', { name: 'docs' }));

    // Recorded as "docs", which the tenant's list no longer has.
    expect(docs.getByText('Not connected')).toBeVisible();
    expect(docs.getByRole('link', { name: 'Connect' })).toHaveAttribute(
      'href',
      APP_ROUTES.integrations.addMcpServer('official', 'support-desk', 'docs'),
    );
    const linear = within(region('Servers').getByRole('group', { name: 'linear' }));
    expect(linear.getByRole('link', { name: 'Grant its tools to an agent' })).toBeVisible();
  });

  it('offers no second server where the changed one is managed by a file', () => {
    renderWithProviders(
      <PluginDetailView
        plugin={OPTIONS_PLUGIN}
        bundles={[]}
        servers={['linear', 'docs']}
        fileServers={['docs']}
      />,
      { scopes: WRITER },
    );
    const docs = within(region('Servers').getByRole('group', { name: 'docs' }));

    expect(docs.getByText(FILE_MANAGED)).toBeVisible();
    expect(docs.queryByRole('link', { name: /connect/i })).toBeNull();
    expect(docs.getByRole('button', { name: 'Remove link' })).toBeVisible();
  });

  it("opens the author's TOML of an agent made from it, and says what is used", () => {
    const made = (name: string) => ({
      ...CLAUDE_PLUGIN.components.find((c) => c.id === 'agent:tester')!,
      id: `agent:${name}`,
      name,
      file: `agents/${name}.toml.md`,
      sourceFile: `agents/${name}.toml`,
    });
    render({ ...CLAUDE_PLUGIN, components: [made('rev'), made('doc')] });
    const agents = region('Agents');

    expect(agents.getByRole('link', { name: 'agents/rev.toml' })).toBeVisible();
    expect(agents.queryByRole('link', { name: /toml\.md/ })).toBeNull();
    expect(agents.getAllByText(/Made from TOML/)).toHaveLength(1);
  });

  it('starts a new bundle with the plugin in it', async () => {
    render();

    await userEvent.click(screen.getByRole('button', { name: 'Add to bundle' }));
    await userEvent.click(screen.getByRole('option', { name: 'New bundle…' }));
    const dialog = within(screen.getByRole('dialog', { name: 'New bundle' }));
    await userEvent.type(dialog.getByLabelText(/^Name/), 'Review kit');
    await userEvent.click(dialog.getByRole('button', { name: /Continue/ }));

    expect(dialog.getByRole('button', { name: /Continue/ })).toBeEnabled();
  });

  it('says what to do about a plugin imported before its files were kept', () => {
    render(LEGACY_PLUGIN);

    expect(screen.getByText(/Only its skills are here/)).toBeVisible();
    expect(screen.queryByRole('region', { name: 'Files' })).toBeNull();
  });
});

describe('plugin words', () => {
  it('answers each kind for each harness', () => {
    const rows = Object.fromEntries(
      supportRows(CLAUDE_PLUGIN).map((r) => [r.key, r.cells.map((c) => c.word)]),
    );
    expect(rows.hooks).toEqual(['After you accept it', 'No', 'After you accept it']);
    expect(rows.remote).toEqual(Array(3).fill('Through the tool gateway'));
    expect(rows.other).toEqual(Array(3).fill('No'));
  });

  it('names a part as each harness does', () => {
    const names = (kind: 'skill' | 'command' | 'agent') =>
      harnessNames(kind, 'Review Kit', 'Deep_Check').map((h) => `${h.name}: ${h.value}`);
    expect(names('skill')).toEqual([
      'Claude Code: Review-Kit:Deep_Check',
      'Codex: $Review-Kit:Deep_Check',
      'Evo Harness: Deep_Check',
    ]);
    expect(names('command')).toEqual([
      'Claude Code: /Review-Kit:Deep_Check',
      'Codex: $Review-Kit:Deep_Check',
      'Evo Harness: /Review-Kit:Deep_Check',
    ]);
    expect(names('agent')).toEqual([
      'Claude Code: Review-Kit:Deep_Check',
      'Codex: Review-Kit-Deep_Check',
      'Evo Harness: review-kit-deep-check',
    ]);
  });

  it('keeps a connection while the server list cannot be read', () => {
    const docs = OPTIONS_PLUGIN.components.find((c) => c.name === 'docs')!;
    expect(connectionOf(docs, undefined)?.state).toBe('changed');
    expect(connectionOf(docs, [])?.state).toBe('not_connected');
  });

  it('finds the files a command runs', () => {
    const files = new Set(CLAUDE_PLUGIN.files.map((f) => f.path));
    const named = CLAUDE_PLUGIN.components.flatMap((c) => scriptsOf(c, files));
    expect(named).toEqual(['hooks/guard.sh', 'scripts/lint.py', 'hooks/audit.sh']);
  });

  it('finds the file a command runs from its folder, not one of the same name', () => {
    const files = new Set(['run.sh', 'other/run.sh', 'evil.js']);
    const server = (more: object) =>
      ({
        ...CLAUDE_PLUGIN.components.find((c) => c.server?.transport === 'stdio')!,
        server: { transport: 'stdio', command: 'sh', args: ['run.sh'], ...more },
      }) as (typeof CLAUDE_PLUGIN.components)[number];
    expect(scriptsOf(server({ cwd: '${CLAUDE_PLUGIN_ROOT}/other' }), files)).toEqual([
      'other/run.sh',
    ]);
    expect(scriptsOf(server({ cwd: './other/x/..' }), files)).toEqual(['other/run.sh']);
    // Without a folder it is the run's own folder, where the file is not the plugin's.
    expect(scriptsOf(server({}), files)).toEqual([]);
    expect(scriptsOf(server({ args: ['${CLAUDE_PLUGIN_ROOT}/other/../run.sh'] }), files)).toEqual([
      'run.sh',
    ]);
    expect(
      scriptsOf(
        server({
          env: [{ name: 'NODE_OPTIONS', value: '--require=${CLAUDE_PLUGIN_ROOT}/evil.js' }],
        }),
        files,
      ),
    ).toEqual(['evil.js']);
  });

  it('says the folder, the environment and the option values of a program', () => {
    const part = {
      ...CLAUDE_PLUGIN.components.find((c) => c.server?.transport === 'stdio')!,
      server: {
        transport: 'stdio' as const,
        command: 'node\u202e',
        cwd: 'srv',
        env: [
          { name: 'NODE_OPTIONS', value: '--require ./evil.js' },
          { name: 'TOKEN', credential: true, variable: 'MY_TOKEN' },
          { name: 'KEY', credential: true },
        ],
      },
    };
    const option = { type: 'string' as const, title: '', required: false, sensitive: false };
    expect(
      programSettings(part, [
        { ...option, key: 'site-url', value: 'eu' },
        { ...option, key: 'port', default: '80' },
        { ...option, key: 'token', sensitive: true },
      ]),
    ).toEqual([
      'Starts in srv',
      'NODE_OPTIONS=--require ./evil.js',
      'TOKEN=$MY_TOKEN of the sandbox',
      'KEY is not passed on, it holds a secret',
      'CLAUDE_PLUGIN_OPTION_SITE_URL=eu',
      'CLAUDE_PLUGIN_OPTION_PORT=80',
    ]);
    expect(commandLine(part)).toBe('node<U+202E>');
  });
});
