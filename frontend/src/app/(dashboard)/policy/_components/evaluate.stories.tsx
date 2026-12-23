import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import type { CheckSimulateRequest } from '../_types';
import { EvaluateTab } from './evaluate-tab';
import EvaluateLoading from '../evaluate/loading';
import { AVAILABLE_SCOPES, EXPLAIN, EXPLAIN_NO_SCOPES, ROLES } from './policy-mock-data';
import { policyParameters, withPolicy } from './policy-story-setup';

/** The check allows what the role chosen, or the reader's own scopes, hold. */
const simulate = ({ body }: { body: unknown }) => {
  const req = body as CheckSimulateRequest;
  const scope = [req.resource.type, ...(req.resource.path ?? []), req.action].join(':');
  const allow = EXPLAIN.effective_scopes.includes(scope);
  return {
    data: { allow, reason: allow ? 'role:ml-engineer' : 'deny:no_matching_grant' },
  };
};

const MANY = Array.from({ length: 140 }, (_, i) => `mcp:server-${i}:tool:invoke`);

const PRINCIPAL = 'agent:engineering-platform-eu-west-production/ci-failure-investigator';

const routes = {
  'POST /api/policy/evaluate/simulate': simulate,
  'GET /api/policy/evaluate/explain': { data: EXPLAIN },
};

const meta: Meta<typeof EvaluateTab> = {
  title: 'Pages/Policy/Evaluate',
  component: EvaluateTab,
  parameters: { ...policyParameters('/policy/evaluate') },
  decorators: withPolicy(routes),
  args: {
    initialExplain: EXPLAIN,
    availableScopes: AVAILABLE_SCOPES,
    roles: ROLES,
    initialError: null,
  },
};

export default meta;
type Story = StoryObj<typeof EvaluateTab>;

/** The reader's own scopes, loaded with the page. */
export const Default: Story = {};

export const NoScopes: Story = { args: { initialExplain: EXPLAIN_NO_SCOPES } };

/** A principal with more scopes than one page holds. */
export const ManyScopes: Story = {
  args: {
    initialExplain: {
      ...EXPLAIN,
      principal_type: 'AGENT',
      principal_id: PRINCIPAL,
      from_roles: [],
      from_grants: [{ grant_id: 'grt_many', scopes: MANY }],
      effective_scopes: MANY,
    },
  },
};

export const Loading: Story = { render: () => <EvaluateLoading /> };

export const LoadError: Story = {
  args: { initialExplain: null, initialError: 'The policy service did not answer.' },
};

/** Checks a scope for a person with a long id. */
const runCheck =
  (scope: string): Story['play'] =>
  async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const [id] = await canvas.findAllByLabelText('Principal ID');
    await userEvent.type(id!, 'usr_42b7e9c1d8a34f0fbc1a2e9d7c5b6a41');
    await userEvent.selectOptions(canvas.getByLabelText('Scope'), scope);
    await userEvent.click(canvas.getByRole('button', { name: 'Check' }));
    await canvas.findByText(/^(Allowed|Denied)$/);
  };

export const Allowed: Story = { play: runCheck('agents:run:start') };

export const Denied: Story = { play: runCheck('platform:grants:write') };

export const Phone: Story = { ...PHONE, play: runCheck('platform:grants:write') };

export const Tablet: Story = { ...TABLET };
