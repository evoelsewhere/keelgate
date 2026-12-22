import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import { AgentsShell } from './agents-shell';
import { AgentBuilderRoot } from './builder/agent-builder-root';
import {
  AGENT_ROWS,
  AGENT_TYPES,
  CONNECTIONS,
  DRAFTS,
  ENVIRONMENTS,
  MCP_CATALOG,
  MCP_SERVERS,
  MODELS_CATALOGUE,
  MANY_AGENT_ROWS,
  MANY_AGENT_TYPES,
  MANY_RAW_RUNS,
  MANY_RUN_ROWS,
  SCALE_AGENT_ROWS,
  SCALE_AGENT_TYPES,
  SCALE_RUN_ROWS,
  SCALE_USAGE,
  RAW_RUNS,
  RUN_ROWS,
  mockRunArgs,
  mockRunStats,
} from './agents-mock-data';
import { SCALE_BUDGETS, mockInsightsResponse } from './agents-insights-mock-data';
import type { Period } from '../_lib/spend';
import { BUNDLE_FIXTURES } from '../../skills/_components/bundle-story-fixtures';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** The routes the list page calls on mount and on refresh, and the insights for each period. */
function listRoutes(overrides: MockRoutes = {}): MockRoutes {
  return {
    'GET /api/agents/types/drafts': { data: DRAFTS },
    'GET /api/agents/types': { data: AGENT_TYPES },
    'GET /api/agents/runs': { data: RAW_RUNS, next_cursor: null },
    'GET /api/agents/runs/stats': { data: mockRunStats(RUN_ROWS) },
    'GET /api/agents/insights': ({ url }: MockRequest) =>
      mockInsightsResponse(url.searchParams.get('period') as Period),
    ...overrides,
  };
}

/**
 * The agents list as an operator sees it, with mock agents and runs. The 7-day insights
 * arrive as the server render's seed and the other periods through the mock API.
 */
const meta: Meta<typeof AgentsShell> = {
  title: 'Pages/Agents',
  component: AgentsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/agents' } },
  },
};

export default meta;
type Story = StoryObj<typeof AgentsShell>;

// Decorators stack across meta and story, so each story installs its own frame once.
const withRoutes = (routes: MockRoutes) => [dashboardPage(routes)];

export const Default: Story = {
  decorators: withRoutes(listRoutes()),
  args: {
    initialAgentTypes: AGENT_ROWS,
    ...mockRunArgs(RUN_ROWS),
    initialError: null,
    initialInsights: mockInsightsResponse('7d'),
  },
};

/** The period's figures cannot be read: the spend column and figure show a dash. */
export const SpendUnavailable: Story = {
  decorators: withRoutes(
    listRoutes({ 'GET /api/agents/insights': new Response(null, { status: 503 }) }),
  ),
  args: { initialAgentTypes: AGENT_ROWS, ...mockRunArgs(RUN_ROWS), initialError: null },
};

/** The period control set to 30 days. */
export const ThirtyDays: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: '30d' }));
  },
};

/** The longest window, charted weekly. */
export const NinetyDays: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: '90d' }));
    await userEvent.click(await canvas.findByRole('button', { name: 'Trend' }));
  },
};

/** The spend card's trend view. */
export const SpendTrend: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Trend' }));
  },
};

/** The spend card's per-agent budgets view. */
export const SpendBudgets: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Budgets' }));
  },
};

/** No runs in flight: the figure says so and offers no link. */
export const NothingRunning: Story = {
  ...Default,
  args: {
    ...Default.args,
    ...mockRunArgs(
      RUN_ROWS.filter((r) => !['active', 'completing', 'starting', 'pending'].includes(r.state)),
    ),
  },
};

/** Two agents and no drafts. */
export const FewAgents: Story = {
  decorators: withRoutes(listRoutes({ 'GET /api/agents/types/drafts': { data: [] } })),
  args: {
    initialAgentTypes: AGENT_ROWS.slice(0, 2),
    ...mockRunArgs(RUN_ROWS.slice(0, 2)),
    initialError: null,
    initialInsights: mockInsightsResponse('7d'),
  },
};

/** The card view behind the view toggle. */
export const CardView: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const toggle = await within(canvasElement).findByRole('button', { name: 'Card view' });
    await userEvent.click(toggle);
  },
};

/** A person who may read agents and no more: create and run are off, and say why. */
export const ReadOnly: Story = {
  decorators: withRoutes(listRoutes(sessionRoutes(['agents:types:read']))),
  args: {
    ...Default.args,
    initialAgentTypes: AGENT_ROWS.map((a) => ({ ...a, canRun: false, canEdit: false })),
  },
};

const emptyRoutes = listRoutes({
  'GET /api/agents/types/drafts': { data: [] },
  'GET /api/agents/types': { data: [] },
  'GET /api/agents/runs': { data: [], next_cursor: null },
  'GET /api/agents/runs/stats': { data: mockRunStats([]) },
});

/** A new workspace: no agents, no runs, no drafts. */
export const Empty: Story = {
  args: { initialAgentTypes: [], ...mockRunArgs([]), initialError: null },
  decorators: withRoutes(emptyRoutes),
};

/** An empty tenant for a person who may not create: nothing to offer but whom to ask. */
export const NoneShared: Story = {
  args: { initialAgentTypes: [], ...mockRunArgs([]), initialError: null },
  decorators: withRoutes({ ...emptyRoutes, ...sessionRoutes(['agents:types:read']) }),
};

/** The server could not load the agents. */
export const ErrorState: Story = {
  decorators: withRoutes(emptyRoutes),
  args: {
    initialAgentTypes: [],
    ...mockRunArgs([]),
    initialError: 'Failed to load agents (503). The agents service is not reachable.',
  },
};

const manyRoutes = listRoutes({
  'GET /api/agents/types': { data: MANY_AGENT_TYPES },
  'GET /api/agents/runs': { data: MANY_RAW_RUNS, next_cursor: null },
  'GET /api/agents/runs/stats': { data: mockRunStats(MANY_RUN_ROWS) },
});

/** Twenty-plus agents, to check the table and the cards at scale. */
export const ManyAgents: Story = {
  args: {
    initialAgentTypes: MANY_AGENT_ROWS,
    ...mockRunArgs(MANY_RUN_ROWS),
    initialError: null,
    initialInsights: mockInsightsResponse('7d'),
  },
  decorators: withRoutes(manyRoutes),
};

export const ManyAgentsCardView: Story = {
  ...ManyAgents,
  play: CardView.play,
};

/** A long name, slug and repository end in an ellipsis. */
export const LongNames: Story = {
  decorators: withRoutes(listRoutes()),
  args: {
    ...Default.args,
    initialAgentTypes: AGENT_ROWS.map((a, i) =>
      i === 0
        ? {
            ...a,
            name: 'Platform dependency upgrade and database migration coder',
            slug: 'platform-dependency-upgrade-and-database-migration-coder',
            declared: true,
            repository: 'github.com/example-org/example-agents-with-a-long-name',
          }
        : a,
    ),
  },
};

const scaleInsights = (period: Period) =>
  mockInsightsResponse(period, SCALE_USAGE, SCALE_RUN_ROWS, SCALE_BUDGETS);

const scaleRoutes = listRoutes({
  'GET /api/agents/types': { data: SCALE_AGENT_TYPES },
  'GET /api/agents/insights': ({ url }: MockRequest) =>
    scaleInsights(url.searchParams.get('period') as Period),
});

/** 150 agents with spend, a budget on each and forty runs: the size a normal install reaches. */
export const HundredFiftyAgents: Story = {
  args: {
    initialAgentTypes: SCALE_AGENT_ROWS,
    ...mockRunArgs(SCALE_RUN_ROWS),
    initialError: null,
    initialInsights: scaleInsights('7d'),
  },
  decorators: withRoutes(scaleRoutes),
};

/** The builder resumed from a draft at its Skills step, with `bundles` chosen. */
const skillsStep = (bundles: string[], catalogue = BUNDLE_FIXTURES): Story => ({
  ...Default,
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents', query: { agent: 'drf_skills' } },
    },
  },
  // The dashboard layout mounts the builder beside every page.
  render: (args) => (
    <>
      <AgentsShell {...args} />
      <AgentBuilderRoot />
    </>
  ),
  decorators: withRoutes(
    listRoutes({
      'GET /api/agents/types/drafts/:id': {
        data: {
          ...DRAFTS[0],
          id: 'drf_skills',
          payload: {
            name: 'Docs Writer',
            slug: 'docs-writer',
            system_prompt: 'Write and review product documentation.',
            model_id: MODELS_CATALOGUE[0]!.id,
            bundles,
            _builder: { step: 2 },
          },
        },
      },
      'PATCH /api/agents/types/drafts/:id': ({ body }: MockRequest) => ({
        data: { ...DRAFTS[0], id: 'drf_skills', ...(body as object) },
      }),
      'GET /api/models': { data: MODELS_CATALOGUE },
      'GET /api/agents/connectors': { data: CONNECTIONS },
      'GET /api/agents/mcp-tools': { servers: MCP_SERVERS, catalog: MCP_CATALOG },
      'GET /api/agents/environments': { data: ENVIRONMENTS },
      'GET /api/skills/bundles': { data: catalogue },
    }),
  ),
});

/** The builder's Skills step, after Behaviour, with nothing chosen yet. */
export const BuilderSkillsStep: Story = skillsStep([]);

/** Two chosen bundles that share a skill: the summary counts it once. */
export const BuilderSkillsStepChosen: Story = skillsStep([
  'engineering-basics',
  'office-documents',
]);

export const BuilderSkillsStepNoBundles: Story = skillsStep([], []);

/** The Agents page at a phone width. */
export const DefaultPhone: Story = {
  ...Default,
  ...PHONE,
  parameters: { ...Default.parameters, ...PHONE.parameters },
};

/** The Agents page at a tablet width. */
export const DefaultTablet: Story = {
  ...Default,
  ...TABLET,
  parameters: { ...Default.parameters, ...TABLET.parameters },
};
