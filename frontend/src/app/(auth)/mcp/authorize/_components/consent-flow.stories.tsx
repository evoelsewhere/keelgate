import type { Meta, StoryObj } from '@storybook/react';
import { Stack } from '@keelgate/hades';
import { mockApi } from '@keelgate/storybook/mock-api';
import { ConsentFlow, type ConsentFlowProps } from './consent-flow';

/**
 * The MCP consent screen. The stories pass the server data the page renders it from as props. The
 * decision POST and tenant discovery go through the mock API. Discovery answers 404: choosing a
 * tenant shows the switcher's error instead of leaving Storybook.
 */
const meta: Meta<typeof ConsentFlow> = {
  title: 'Pages/MCP consent',
  component: ConsentFlow,
  parameters: { layout: 'fullscreen', nextjs: { appDirectory: true } },
  decorators: [
    mockApi({
      'POST /api/mcp/authorize': { redirect: '#authorised' },
      'GET /api/auth/discover': () =>
        new Response(JSON.stringify({ code: 'not_found' }), { status: 404 }),
    }),
    (Story) => (
      <Stack align="center" justify="center" minHeight="screen" padding="comfortable">
        <Story />
      </Stack>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof ConsentFlow>;

const base: ConsentFlowProps = {
  clientName: 'Claude Code',
  userEmail: 'dev@local.keelgate.evoelsewhere.asia',
  tenantName: 'Example Platform',
  tenants: [],
  consentPath: '/mcp/authorize?response_type=code&client_id=example',
  server: {
    name: 'keelgate',
    displayName: 'keelgate',
    endpoint: 'https://api.local.keelgate.evoelsewhere.asia/mcp/keelgate',
  },
  domains: [
    {
      name: 'agents',
      scope: 'mcp:keelgate:agents:use',
      tools: [
        { name: 'agents.list', scope: 'mcp:keelgate:agents.list:use', granted: true },
        { name: 'agents.run', scope: 'mcp:keelgate:agents.run:use', granted: false },
      ],
    },
  ],
  grantedCount: 1,
  totalCount: 2,
  techRows: [
    { k: 'response_type', v: 'code' },
    { k: 'client_id', v: 'example' },
    { k: 'redirect_uri', v: 'http://127.0.0.1:9876/callback', accent: true },
  ],
  actionUrl: '/api/mcp/authorize?response_type=code&client_id=example',
  csrfToken: 'example',
};

/** One tenant: the row names it and offers no switch. */
export const OneTenant: Story = {
  args: {
    ...base,
    tenants: [{ id: 'keelgate-tenant-example', displayName: 'Example Platform', active: true }],
  },
};

/** Several tenants: the row adds a Switch control. */
export const SeveralTenants: Story = {
  args: {
    ...base,
    tenants: [
      { id: 'keelgate-tenant-example', displayName: 'Example Platform', active: true },
      { id: 'keelgate-tenant-example-data', displayName: 'Example Data', active: false },
      { id: 'keelgate-tenant-example-ml', displayName: 'Example Machine Learning', active: false },
    ],
  },
};
