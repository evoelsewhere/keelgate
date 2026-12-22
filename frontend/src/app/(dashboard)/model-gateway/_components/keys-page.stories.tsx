import type { Meta, StoryObj } from '@storybook/react';
import { fn } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { fmtDate } from '@keelgate/utils';
import { KeysView } from './keys-view';
import type { PATViewModel } from './keys-view';
import { KEY_IDS, PATS, TOKEN_USAGE_STATS } from './gateway-mock-data';

const statsById = Object.fromEntries(TOKEN_USAGE_STATS.map((s) => [s.token_id, s]));

const KEYS: PATViewModel[] = PATS.map((pat) => {
  const stat = statsById[pat.id];
  return {
    ...pat,
    requests: stat?.request_count,
    lastUsed: stat ? fmtDate(stat.last_used) : undefined,
  };
});

/** A key with a long name, many permissions and a spend limit close to its ceiling. */
const BUSY_KEY: PATViewModel = {
  ...(PATS[0] as PATViewModel),
  id: 'busy-key',
  name: 'platform-engineering-code-review-bot-production-eu-west-1',
  scopes: [
    'inference:chat',
    'inference:embeddings',
    'inference:anthropic:use',
    'inference:openai:use',
    'inference:models:read',
    'agents:runs:read',
    'agents:runs:write',
    'mcp:github:read',
    'mcp:github:write',
    'platform:analytics:read',
  ],
  requests: 1_240_000,
  spend: 412.5,
  spendLimit: 500,
};

/**
 * The API keys page without its dialogs (the create wizard, revoke and edit scopes call server
 * actions, which a story cannot reach). The cards are what changes with the viewport.
 */
const meta: Meta<typeof KeysView> = {
  title: 'Pages/Models/Keys',
  component: KeysView,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/keys' } },
  },
  args: {
    keys: KEYS,
    error: null,
    revokingId: null,
    onCreate: fn(),
    onRevoke: fn(),
    onEditScopes: fn(),
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj<typeof KeysView>;

export const Default: Story = {};

export const Empty: Story = { args: { keys: [] } };

export const LoadFailed: Story = {
  args: { keys: [], error: 'Session expired. Please sign in again.' },
};

/** Long name, ten permissions and a spend close to its limit. */
export const BusyKey: Story = { args: { keys: [BUSY_KEY, ...KEYS.slice(0, 2)] } };

export const Revoking: Story = { args: { revokingId: KEY_IDS.coder } };
