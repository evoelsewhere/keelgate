import type { Meta, StoryObj } from '@storybook/react';
import { fn } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { CreateApiKeyWizard } from '../../_components/create-api-key-wizard';
import { EditScopesModal } from '../../_components/edit-scopes-modal';
import { CREATED_PAT, PATS } from '../../_components/gateway-mock-data';
import { RevokeKeyDialog } from './revoke-key-dialog';

const SCOPES = [...new Set(PATS.flatMap((pat) => pat.scopes))];
const LONG_NAME = 'platform-engineering-code-review-bot-production-eu-west-1';

/** The three dialogs of the API keys page, open, with stand-ins for the server actions. */
const meta: Meta = {
  title: 'Pages/Models/Keys dialogs',
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/keys' } },
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj;

const revoke = (name: string, error: string | null = null, revoking = false) => (
  <RevokeKeyDialog name={name} revoking={revoking} error={error} onConfirm={fn()} onClose={fn()} />
);

export const Revoke: Story = { render: () => revoke('code-reviewer-ci') };

export const RevokeLongName: Story = { render: () => revoke(LONG_NAME) };

export const RevokeFailed: Story = {
  render: () => revoke('code-reviewer-ci', 'The identity service did not answer. Try again.'),
};

const create = (availableScopes: string[]) => (
  <CreateApiKeyWizard
    availableScopes={availableScopes}
    onClose={fn()}
    onCreated={fn()}
    create={async () => ({ ok: true, pat: CREATED_PAT })}
  />
);

export const Create: Story = { render: () => create(SCOPES) };

export const CreateWithoutPermissions: Story = { render: () => create([]) };

export const EditPermissions: Story = {
  render: () => (
    <EditScopesModal
      pat={PATS[1]!}
      availableScopes={SCOPES}
      onClose={fn()}
      onUpdated={fn()}
      update={async () => ({ ok: true })}
    />
  ),
};

/** The owner of the key has lost one of its permissions since. */
export const EditPermissionsLost: Story = {
  render: () => (
    <EditScopesModal
      pat={{ ...PATS[1]!, scopes: [...PATS[1]!.scopes, 'agents:environments:write'] }}
      availableScopes={SCOPES.filter((scope) => scope !== 'agents:environments:write')}
      onClose={fn()}
      onUpdated={fn()}
      update={async () => ({ ok: true })}
    />
  ),
};
