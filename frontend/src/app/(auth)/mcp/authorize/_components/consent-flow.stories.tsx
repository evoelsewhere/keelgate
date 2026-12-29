import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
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
        {
          name: 'agents.list',
          description: 'List agents',
          scope: 'mcp:keelgate:agents.list:use',
          granted: true,
        },
        {
          name: 'agents.run',
          description: 'Start an agent run',
          scope: 'mcp:keelgate:agents.run:use',
          granted: false,
        },
      ],
    },
  ],
  techRows: [
    { label: 'Server address', value: 'https://api.local.keelgate.evoelsewhere.asia/mcp/keelgate' },
    { label: 'Client ID', value: 'example-client' },
    { label: 'Redirect address', value: 'http://127.0.0.1:9876/callback' },
    { label: 'Protocol', value: 'OAuth 2.1 with PKCE' },
  ],
  externalRedirect: null,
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

const press = (name: string) =>
  async function play({ canvasElement }: { canvasElement: HTMLElement }) {
    await userEvent.click(within(canvasElement).getByRole('button', { name }));
  };

/** A long email, client, tenant and address, at phone width. */
export const LongValues: Story = {
  args: {
    ...base,
    clientName: 'Acme Developer Platform Coding Assistant for Visual Studio Code',
    userEmail: 'a.very.long.person.name.in.engineering@platform.subsidiary.example-company.com',
    tenantName: 'Example Data Platform, Analytics and Machine Learning Infrastructure',
    externalRedirect:
      'https://assistant.tools.subsidiary.example-company.com/oauth/callback/mcp/authorised',
  },
};

/** The usage sentences that runs.list and runs.get both end with. */
const USAGE =
  'Each run carries `usage`: cost_usd (estimated spend in US dollars), input_tokens, output_tokens and request_count, ' +
  "summed over the run's inference requests. A run that has made none reads zero, and a live run reports its total so far.";

/** Descriptions as a server writes them, for the model that calls the tool. */
const REAL_TOOLS: [name: string, description: string][] = [
  [
    'runs.list',
    "List agent runs in the caller's tenant, newest first, optionally filtered to one agent type, to run states, or to a time window. " +
      'created_after (inclusive) and created_before (exclusive) are RFC 3339 timestamps bounding when runs were created; keep the same window while paging. ' +
      USAGE,
  ],
  ['runs.get', `Get a single run by id — its status, agent type, summary, and metadata. ${USAGE}`],
  [
    'runs.start',
    "Start a new run of an agent type. Provide agent_slug (preferred: the agent's slug, as agents.list shows) or agent_type_id, exactly one of them, and an optional initial_message. The run returns as pending.",
  ],
  // No full stop: the two lines are then what ends it.
  [
    'runs.send_message',
    'Send a message to an active run, which continues the conversation with the agent from where its last turn stopped and leaves the earlier turns as they are',
  ],
  [
    'runs.interrupt',
    'Interrupt an active run — stop the current turn without terminating the run.',
  ],
  ['runs.end', 'End a run at once and free its sandbox. The run stays in the lists.'],
  ['runs.terminate', 'Terminate a run and tear down its sandbox.'],
  ['runs.events', ''],
  [
    'runs.event_get',
    'Get one recorded event of a run by its sequence_no, untruncated (runs.events cuts long tool inputs and results).',
  ],
];

/** More tools than a group shows before it folds, with long descriptions and one tool without any. */
export const ManyTools: Story = {
  args: {
    ...base,
    domains: [
      {
        name: 'runs',
        scope: 'mcp:keelgate:runs:use',
        tools: REAL_TOOLS.map(([name, description]) => ({
          name,
          description,
          scope: `mcp:keelgate:${name}:use`,
          granted: true,
        })),
      },
    ],
  },
};

/** The person holds none of the server's tools. */
export const NoTools: Story = {
  args: {
    ...base,
    domains: base.domains.map((d) => ({
      ...d,
      tools: d.tools.map((t) => ({ ...t, granted: false })),
    })),
  },
};

export const Authorising: Story = {
  args: base,
  decorators: [mockApi({ 'POST /api/mcp/authorize': () => new Promise(() => {}) })],
  play: press('Allow access'),
};

export const Connected: Story = { args: base, play: press('Allow access') };

/** Cancel, while the route has not answered: the client is not told yet. */
export const Cancelling: Story = {
  args: base,
  decorators: [mockApi({ 'POST /api/mcp/authorize': () => new Promise(() => {}) })],
  play: press('Cancel'),
};

/** The client has its answer, so there is a way on and none back. */
export const Cancelled: Story = { args: base, play: press('Cancel') };

/** The refusal did not reach the client: the request stays open, to cancel again. */
export const CancelFailed: Story = {
  args: base,
  decorators: [
    mockApi({
      'POST /api/mcp/authorize': () =>
        new Response(JSON.stringify({ error: 'server_error' }), { status: 500 }),
    }),
  ],
  play: async ({ canvasElement }) => {
    await press('Cancel')({ canvasElement });
    await expect(await within(canvasElement).findByRole('alert')).toBeInTheDocument();
  },
};

const sessionEnded = (body: object) =>
  mockApi({
    'POST /api/mcp/authorize': () =>
      new Response(JSON.stringify({ error: 'session_expired', ...body }), { status: 401 }),
  });

/** The session ended before Allow access: the client gets the refusal, the person a way on. */
export const SessionEnded: Story = {
  args: base,
  decorators: [sessionEnded({ redirect: '#refused' })],
  play: async ({ canvasElement }) => {
    await press('Allow access')({ canvasElement });
    await within(canvasElement).findByRole('heading', { name: 'Your session ended' });
  },
};

/** The same for a client on the web: its address cannot be checked without a session. */
export const SessionEndedOnTheWeb: Story = {
  args: { ...base, externalRedirect: 'https://assistant.example.com/oauth/callback' },
  decorators: [sessionEnded({})],
  play: async ({ canvasElement }) => {
    await press('Allow access')({ canvasElement });
    await within(canvasElement).findByRole('button', { name: 'Sign in again' });
  },
};

export const SubmitFailed: Story = {
  args: base,
  decorators: [
    mockApi({
      'POST /api/mcp/authorize': () =>
        new Response(JSON.stringify({ error: 'server_error' }), { status: 500 }),
    }),
  ],
  play: async ({ canvasElement }) => {
    await press('Allow access')({ canvasElement });
    await expect(await within(canvasElement).findByRole('alert')).toBeInTheDocument();
  },
};
