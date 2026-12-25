import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { BudgetPrincipalRow, BudgetPrincipalsView } from '../_types';
import BudgetsLoading from '../budgets/loading';
import { BudgetsShell } from '../budgets/_components/budgets-shell';
import {
  BUDGET_GRANTS,
  BUDGET_IDENTITIES,
  BUDGET_PRINCIPALS,
  BUDGET_PRINCIPAL_ROWS,
  BUDGET_ROLES,
} from './gateway-mock-data';

/** Budgets: the tenant cap, then spend against budget per principal, role and grant. */
const meta: Meta<typeof BudgetsShell> = {
  title: 'Pages/Models/Budgets',
  component: BudgetsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/budgets' } },
  },
  decorators: [
    dashboardPage({
      ...sessionRoutes([...ALL_NAV_SCOPES, 'platform:budgets:read', 'platform:budgets:write']),
      'PUT /api/preferences': {},
    }),
  ],
};

export default meta;
type Story = StoryObj<typeof BudgetsShell>;

const populated = {
  principals: BUDGET_PRINCIPALS,
  roles: BUDGET_ROLES,
  grants: BUDGET_GRANTS,
  identities: BUDGET_IDENTITIES,
  initialError: null,
};

export const Default: Story = { args: populated };

/** The cap is reached: the page says first that the whole tenant is blocked. */
export const TenantCapReached: Story = {
  args: {
    ...populated,
    principals: {
      ...BUDGET_PRINCIPALS,
      tenant_cap: { limit_usd: 6_000, reset_cadence: 'monthly', spend_usd: 6_000, reached: true },
    },
  },
};

/** Triggers start no new run for a ticket whose runs cost this much together. */
export const WithTicketLimit: Story = {
  args: { ...populated, ticketLimit: { tenant_id: 'acme', limit_usd: 20, source: 'api' } },
};

export const NoTenantCap: Story = {
  args: { ...populated, principals: { ...BUDGET_PRINCIPALS, tenant_cap: undefined } },
};

/** The cap is declared in the configuration repository, so the page does not offer to edit it. */
export const CapManagedInGit: Story = { args: { ...populated, capDeclared: true } };

const LONG_ID = 'agent:ten_8f3a21/nightly-dependency-audit-runner-v2';

/** Twelve callers, some with long identifiers and many budget sources, to check truncation. */
const manyRows: BudgetPrincipalRow[] = Array.from({ length: 12 }, (_, i) => {
  const base = BUDGET_PRINCIPAL_ROWS[i % BUDGET_PRINCIPAL_ROWS.length]!;
  return {
    ...base,
    principal_id: i === 0 ? LONG_ID : `${base.principal_id}-${i}`,
    categories: [
      ...base.categories,
      ...Array.from({ length: i % 4 }, (_, j) => ({
        source: 'role' as const,
        id: `engineering-platform-team-${j}`,
        limit_usd: 500,
        reset_cadence: 'monthly',
        spend_usd: 100 + j * 150,
      })),
    ],
  };
});
const manyPrincipals: BudgetPrincipalsView = { ...BUDGET_PRINCIPALS, data: manyRows };

export const ManyPrincipals: Story = { args: { ...populated, principals: manyPrincipals } };

export const NoBudgetActivity: Story = {
  args: { ...populated, principals: { ...BUDGET_PRINCIPALS, data: [] } },
};

export const NoRolesOrGrants: Story = { args: { ...populated, roles: [], grants: [] } };

export const RolesAndGrantsUnavailable: Story = {
  args: {
    ...populated,
    rolesError: 'You do not have access to roles.',
    grantsError: 'You do not have access to grants.',
  },
};

/** The gateway cannot read the budgets: the page says so, and not that there are none. */
export const BudgetsNotLoaded: Story = {
  args: {
    ...populated,
    principals: null,
    initialError: 'Could not load budgets. Try again.',
  },
};

export const LoadFailed: Story = {
  args: {
    ...populated,
    principals: null,
    roles: [],
    grants: [],
    identities: {},
    initialError: 'Failed to reach inference gateway',
  },
};

type Canvas = { canvasElement: HTMLElement };

/** Presses until the dialog is up: the page redraws once the person's permissions load. */
const openDialog =
  (press: (canvas: ReturnType<typeof within>) => Promise<HTMLElement>) =>
  async ({ canvasElement }: Canvas) => {
    const canvas = within(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    await waitFor(async () => {
      if (!body.queryByRole('dialog')) await userEvent.click(await press(canvas));
      await expect(body.getByRole('dialog')).toBeVisible();
    });
  };

export const CallerDialog: Story = {
  args: populated,
  play: openDialog(async (canvas) => (await canvas.findAllByLabelText(/^View /))[0]!),
};

export const TenantCapDialog: Story = {
  args: populated,
  play: openDialog((canvas) => canvas.findByRole('button', { name: 'Edit tenant cap' })),
};

export const TicketLimitDialog: Story = {
  ...WithTicketLimit,
  play: openDialog((canvas) => canvas.findByRole('button', { name: 'Edit ticket limit' })),
};

const onTab =
  (tab: string, edit: RegExp) =>
  async ({ canvasElement }: Canvas) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('tab', { name: tab }));
    await openDialog(async (c) => (await c.findAllByRole('button', { name: edit }))[0]!)({
      canvasElement,
    });
  };

export const RolesTab: Story = {
  args: populated,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: 'Roles' }));
  },
};

export const RoleBudgetDialog: Story = {
  args: populated,
  play: onTab('Roles', /^Edit budget for /),
};

export const GrantsTab: Story = {
  args: populated,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: 'Grants' }));
  },
};

export const GrantBudgetDialog: Story = {
  args: populated,
  play: onTab('Grants', /^Edit budget for /),
};

export const Loading: Story = { render: () => <BudgetsLoading /> };
