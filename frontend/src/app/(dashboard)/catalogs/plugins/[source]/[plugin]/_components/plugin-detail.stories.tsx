/** @tier 3 — catalogs/plugins-scoped. The plugin page in each of its states. */

import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import type { MockRequest } from '@keelgate/storybook/mock-api';
import type { PluginDetail } from '@keelgate/shared/api';
import { BUNDLE_FIXTURES, bundlesPage } from '../../../../_components/bundle-story-fixtures';
import {
  CLAUDE_PLUGIN,
  CODEX_PLUGIN,
  CURSOR_PLUGIN,
  LEGACY_PLUGIN,
  OPTIONS_PLUGIN,
  PLUGIN_FIXTURES,
  pluginFile,
} from '../../../../_components/plugin-story-fixtures';
import PluginLoading from '../loading';
import { PluginDetailView } from './plugin-detail';
import { PluginLoadState } from './plugin-load-state';

const byName = (name: string): PluginDetail =>
  PLUGIN_FIXTURES.find((p) => p.name === name) ?? CLAUDE_PLUGIN;

const LONG: PluginDetail = {
  ...CLAUDE_PLUGIN,
  title: 'Code review, release notes and every other chore of the platform engineering team',
  description: `${CLAUDE_PLUGIN.description} ${'It also keeps the changelog, labels pull requests and reminds reviewers. '.repeat(4)}`,
  components: CLAUDE_PLUGIN.components.map((part) => ({
    ...part,
    description: part.description
      ? `${part.description} ${'With a great many details about when to use it. '.repeat(5)}`
      : part.description,
    ...(part.hook?.command && {
      hook: {
        ...part.hook,
        command: `${part.hook.command} --config "\${CLAUDE_PLUGIN_ROOT}/settings.json" --report-format=json --fail-on=warning --max-findings=200`,
      },
    }),
  })),
};

const meta: Meta<typeof PluginDetailView> = {
  title: 'Pages/Skills and plugins/Plugin',
  component: PluginDetailView,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs/plugins/official/code-review' },
    },
  },
  args: { plugin: CLAUDE_PLUGIN, bundles: BUNDLE_FIXTURES, servers: ['linear', 'docs'] },
  decorators: [
    bundlesPage({
      'GET /api/skills/plugins/:source/:name/file': ({ url }: MockRequest) => {
        const [, , , , , name] = url.pathname.split('/');
        return { data: pluginFile(url.searchParams.get('path') ?? '', byName(name ?? '')) };
      },
      'PUT /api/skills/plugins/:source/:name/programs': () => ({ data: CLAUDE_PLUGIN }),
      'PUT /api/skills/plugins/:source/:name/options': () =>
        new Response(
          JSON.stringify({
            message: 'Some options are not valid.',
            details: { fields: { max_tickets: 'Enter a number from 1 to 100.' } },
          }),
          { status: 400, headers: { 'Content-Type': 'application/json' } },
        ),
      'PUT /api/preferences': {},
    }),
  ],
};
export default meta;
type Story = StoryObj<typeof PluginDetailView>;

export const Default: Story = {};

/** Options of every kind, and remote servers in all four states. */
export const OptionsAndServers: Story = { args: { plugin: OPTIONS_PLUGIN } };

/** The MCP server a connection was recorded as has since been deleted. */
export const ConnectionGone: Story = { args: { plugin: OPTIONS_PLUGIN, servers: [] } };

/** The changed server's MCP server is declared in a file: no way to connect it from here. */
export const ServerFromFile: Story = {
  args: { plugin: OPTIONS_PLUGIN, fileServers: ['docs'] },
};

export const OptionRefused: Story = {
  args: { plugin: OPTIONS_PLUGIN },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.type(await canvas.findByLabelText('Tickets per run'), '500');
    await userEvent.click(canvas.getByRole('button', { name: 'Save options' }));
  },
};

export const AcceptAsked: Story = {
  play: async ({ canvasElement }) => {
    const [accept] = await within(canvasElement).findAllByRole('button', { name: 'Accept…' });
    await userEvent.click(accept!);
  },
};

export const Codex: Story = { args: { plugin: CODEX_PLUGIN, bundles: [] } };

export const CursorRules: Story = { args: { plugin: CURSOR_PLUGIN } };

/** Imported before its files and parts were kept. */
export const Incomplete: Story = { args: { plugin: LEGACY_PLUGIN } };

/** No skills:write and no skills:bundles:write: states, and no switches. */
export const ReadOnly: Story = { parameters: { readOnly: true } };

export const ReadOnlyOptions: Story = {
  args: { plugin: OPTIONS_PLUGIN },
  parameters: { readOnly: true },
};

export const BundlesUnavailable: Story = {
  args: { bundles: [], bundlesError: 'Could not load the bundles. Try again.' },
};

export const LongContent: Story = { args: { plugin: LONG } };

export const Loading: Story = { render: () => <PluginLoading /> };

export const NotFound: Story = {
  render: () => <PluginLoadState status={404} message="" library="/catalogs" />,
};

export const DidNotLoad: Story = {
  render: () => (
    <PluginLoadState
      status={502}
      message="Could not load this plugin. Try again."
      library="/catalogs"
    />
  ),
};
