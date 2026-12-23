import type { Meta, StoryObj } from '@storybook/react';
import { expect, fn, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { KEY_IDS, PATS, TOKEN_USAGE_STATS } from '../../_components/gateway-mock-data';
import KeysLoading from '../loading';
import { KeysView, type KeyRow } from './keys-view';

const DAY_MS = 86_400_000;
const statsById = Object.fromEntries(TOKEN_USAGE_STATS.map((s) => [s.token_id, s]));

const KEYS: KeyRow[] = PATS.map((pat) => {
  const stat = statsById[pat.id];
  return { ...pat, requests: stat?.request_count ?? 0, lastUsedAt: stat?.last_used };
});

/** Five days from its end. */
const ENDING_KEY: KeyRow = {
  ...KEYS[0]!,
  id: 'ending-key',
  name: 'release-notes-bot',
  expires_at: new Date(Date.now() + 4.5 * DAY_MS).toISOString(),
};

/** A long name, ten permissions and more than a million requests. */
const BUSY_KEY: KeyRow = {
  ...KEYS[0]!,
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
};

/**
 * The API keys page without its dialogs (create, revoke and edit permissions call server actions,
 * which a story cannot reach).
 */
const meta: Meta<typeof KeysView> = {
  title: 'Pages/Models/Keys',
  component: KeysView,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/keys' } },
  },
  args: {
    keys: [...KEYS, ENDING_KEY],
    error: null,
    revokingId: null,
    onCreate: fn(),
    onRevoke: fn(),
    onEditScopes: fn(),
    onRetry: fn(),
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj<typeof KeysView>;

export const Default: Story = {};

/** Under six keys there is nothing to search or filter. */
export const FewKeys: Story = { args: { keys: KEYS.slice(0, 3) } };

export const Empty: Story = { args: { keys: [] } };

export const LoadFailed: Story = {
  args: { keys: [], error: 'Session expired. Please sign in again.' },
};

export const UsageNotLoaded: Story = {
  args: { keys: PATS.map((pat) => ({ ...pat, lastUsedAt: null })) },
};

export const LongNames: Story = { args: { keys: [BUSY_KEY, ...KEYS.slice(0, 2)] } };

export const Revoking: Story = { args: { revokingId: KEY_IDS.coder } };

export const MenuOpen: Story = {
  play: async ({ canvasElement }) => {
    const trigger = () =>
      within(canvasElement).getByRole('button', { name: 'Actions for code-reviewer-ci' });
    const body = within(canvasElement.ownerDocument.body);
    await waitFor(async () => {
      if (!body.queryByRole('menu')) await userEvent.click(trigger());
      await expect(body.getByRole('menu')).toBeVisible();
    });
  },
};

export const Loading: Story = { render: () => <KeysLoading /> };
