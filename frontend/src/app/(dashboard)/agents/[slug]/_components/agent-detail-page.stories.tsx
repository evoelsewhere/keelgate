import type { Meta, StoryObj } from '@storybook/react';
import { expect, spyOn, userEvent, within } from 'storybook/test';
import type { AgentOverviewResponse, AgentType } from '@keelgate/shared/api';
import { withoutBudgets } from '../../_components/agents-insights-mock-data';
import { AGENT_TYPES, CODE_REVIEWER, MCP_SERVERS } from '../../_components/agents-mock-data';
import type { Period } from '../../_lib/spend';
import { rowFor, runRowsFor, runsFor, withRoutes } from './agent-detail-page-mock-data';
import type { RunsData } from './agent-detail-page-mock-data';
import { LONG_INSTRUCTIONS, mockOverview, mockRunStatsOnly } from './agent-overview-mock-data';
import { graderFleet } from './agent-grades-mock-data';
import { AgentDetailShell } from './agent-detail-shell';
import AgentDetailLoading from '../loading';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { DESK, PROPOSALS, applied } from '../../../factories/_components/factories-mock-data';
import { ALL_NAV_SCOPES, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';

type OverviewFor = (slug: string, period: Period) => AgentOverviewResponse;

/**
 * The agent detail page: identity header plus Overview, Runs and Triggers, with a Configure modal.
 * The 7-day overview arrives as the server render's seed and the other periods through the mock API.
 */
const meta: Meta<typeof AgentDetailShell> = {
  title: 'Pages/Agents/Detail',
  component: AgentDetailShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/agents/code-reviewer' } },
  },
  args: {
    initialAgent: rowFor(CODE_REVIEWER),
    initialRuns: runRowsFor(CODE_REVIEWER),
    initialNextCursor: null,
    initialError: null,
    initialStatus: 'success',
    initialOverview: mockOverview(CODE_REVIEWER.slug, '7d'),
  },
};

export default meta;
type Story = StoryObj<typeof AgentDetailShell>;

/** The page opened at `query`; the page reads its tab, Grader and grade filter from the URL. */
const atQuery = (query: Record<string, string>): Story['parameters'] => ({
  nextjs: { appDirectory: true, navigation: { pathname: '/agents/code-reviewer', query } },
});

/** Picks a period in the header control. */
const openPeriod =
  (period: Period): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: period }));
  };

/** An Overview story whose seed and period requests both answer from `overview`, for `agent`. */
const overviewStory = (
  overview: OverviewFor,
  agent: AgentType = CODE_REVIEWER,
  extra: Partial<Story> = {},
): Story => ({
  decorators: withRoutes(agent, overview),
  args: { initialAgent: rowFor(agent), initialOverview: overview(agent.slug, '7d') },
  ...extra,
});

// Decorators stack across meta and story, so each story installs its own frame once.
export const Overview: Story = overviewStory(mockOverview);

/** The 90 day window with one 2h 10m runaway run: the histogram stops at p99 and the run is the overflow bar. */
export const Overview90dOutlier: Story = overviewStory(
  (slug, period) => mockOverview(slug, period, { outlierMs: 130 * 60_000 }),
  CODE_REVIEWER,
  { play: openPeriod('90d') },
);

/** An agent with no budget: the Budget view is hidden. */
export const OverviewNoBudget: Story = overviewStory((slug, period) =>
  mockOverview(slug, period, { noBudget: true }),
);

/** The agent's budget could not be read, which is not the same as none: the card says so. */
export const OverviewBudgetNotLoaded: Story = overviewStory((slug, period) => {
  const overview = mockOverview(slug, period);
  return { ...overview, insights: withoutBudgets(overview.insights!) };
});

const NO_RUNS: AgentType = { ...CODE_REVIEWER, slug: 'no-runs', name: 'No Runs' };
const SINGLE_RUN: AgentType = { ...CODE_REVIEWER, slug: 'single-run', name: 'Single Run' };

/** An agent with no runs and no usage: a dash for the median and a flat axis. */
export const OverviewNoRuns: Story = {
  ...overviewStory(mockOverview, NO_RUNS),
  args: {
    initialAgent: rowFor(NO_RUNS),
    initialRuns: [],
    initialOverview: mockOverview('no-runs', '7d'),
  },
};

/** An agent with a single finished run. */
export const OverviewSingleRun: Story = overviewStory(mockOverview, SINGLE_RUN);

/** A caller without agents:usage:read: the tokens, spend, budget and token usage cards are absent. */
export const OverviewWithoutUsageScope: Story = overviewStory(mockRunStatsOnly);

/** The usage figures did not load: the strip says so and the runs' figures stay. */
export const OverviewPartialFigures: Story = overviewStory((slug, period) => ({
  ...mockRunStatsOnly(slug, period),
  failed: ['insights'],
}));

const NO_ACCESS: AgentType = {
  ...CODE_REVIEWER,
  grant_scopes: [],
  mcp_tools: [],
  connectors: [],
  connectivity: { mode: 'none' },
  environments: [],
};

/** An agent nobody has given access to yet, with the way to add it. */
export const OverviewNoAccess: Story = overviewStory(mockOverview, NO_ACCESS);

/** GitHub rights on two repositories and nothing else but the model: the card says both. */
export const OverviewRepositoryAccess: Story = overviewStory(mockOverview, {
  ...NO_ACCESS,
  grant_scopes: ['models:anthropic:claude-sonnet-4-6:invoke'],
  connectors: [
    {
      connection: 'github-example-org',
      actions: ['contents:read', 'issues:read', 'issues:write', 'pulls:read', 'ci:read'],
      resources: ['example-org/platform', 'example-org/dashboard'],
    },
  ],
});

/** The Access card with `answer` in place of what the agent may reach. */
const accessStory = (answer: MockRoutes[string]): Story => ({
  ...Overview,
  decorators: withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), graderFleet(), {
    'GET /api/agents/types/:id/effective-access': answer,
  }),
});

/** Connections and hosts are on their way: the card shows the rest and says so. */
export const OverviewAccessLoading: Story = accessStory(() => new Promise(() => undefined));

/** They could not be read: the card says so and offers to try again. */
export const OverviewAccessFailed: Story = accessStory(
  () =>
    new Response(JSON.stringify({ message: 'The agent service did not answer.' }), {
      status: 503,
    }),
);

/** A person who may neither run nor change the agent. */
export const OverviewReadOnly: Story = {
  ...Overview,
  args: {
    ...Overview.args,
    initialAgent: { ...rowFor(CODE_REVIEWER), canRun: false, canEdit: false },
  },
};

/** A name far longer than the header. */
export const OverviewLongName: Story = {
  ...Overview,
  args: {
    ...Overview.args,
    initialAgent: {
      ...rowFor(CODE_REVIEWER),
      name: 'Code reviewer for the platform, billing and identity repositories of every team',
    },
  },
};

/** What stands in while the route loads. */
export const Loading: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  render: () => <AgentDetailLoading />,
};

/** The agent could not be read. */
export const LoadError: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  args: {
    initialAgent: null,
    initialRuns: [],
    initialError: 'The agent service did not answer.',
    initialStatus: 'error',
    initialOverview: null,
  },
};

/** A long markdown prompt: the Instructions card clamps it and offers to show all of it. */
export const OverviewLongInstructions: Story = {
  ...Overview,
  args: {
    ...Overview.args,
    initialAgent: { ...rowFor(CODE_REVIEWER), systemPrompt: LONG_INSTRUCTIONS },
  },
};

/** An agent with no instructions. */
export const OverviewNoInstructions: Story = {
  ...Overview,
  args: { ...Overview.args, initialAgent: { ...rowFor(CODE_REVIEWER), systemPrompt: '' } },
};

/** The header's Configure button opens the builder modal at Identity. */
export const Configure: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Configure' }));
  },
};

/** Goes to a section of the open dialog: a select below lg, the list from there. */
const showSection = async (dialog: HTMLElement, section: string) => {
  const select = within(dialog).queryByRole<HTMLSelectElement>('combobox', {
    name: 'Configuration section',
  });
  if (select) {
    const option = within(select).getByRole<HTMLOptionElement>('option', { name: section });
    await userEvent.selectOptions(select, option.value);
    return;
  }
  await userEvent.click(await within(dialog).findByRole('button', { name: new RegExp(section) }));
};

/** Opens Configure, then a rail section. The modal renders in a portal, so it is queried from the body. */
const configureSection =
  (section?: string): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Configure' }));
    if (!section) return;
    const body = within(canvasElement.ownerDocument.body);
    const dialog = await body.findByRole('dialog');
    await showSection(dialog, section);
  };

export const ConfigureBehaviour: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Behaviour'),
};

const WITH_EFFORT: AgentType = { ...CODE_REVIEWER, reasoning_effort: 'high' };

/** An agent with an effort: the header names it, and the dialog has it chosen. */
export const ConfigureEffort: Story = {
  decorators: withRoutes(WITH_EFFORT),
  args: { initialAgent: rowFor(WITH_EFFORT) },
  play: configureSection('Behaviour'),
};

/** A changed effort: the footer says that new runs use it. */
export const ConfigureEffortChanged: Story = {
  ...ConfigureEffort,
  play: async (ctx) => {
    await configureSection('Behaviour')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Low' }));
  },
};

/** Two assigned bundles that share a skill: it reaches a run once. */
const WITH_BUNDLES: AgentType = {
  ...CODE_REVIEWER,
  bundles: ['engineering-basics', 'office-documents'],
};

export const ConfigureSkills: Story = {
  decorators: withRoutes(WITH_BUNDLES),
  args: { initialAgent: rowFor(WITH_BUNDLES) },
  play: configureSection('Skills and plugins'),
};

/** A bundle opened to show its skills, with the one it shares named. */
export const ConfigureSkillsExpanded: Story = {
  ...ConfigureSkills,
  play: async (ctx) => {
    await configureSection('Skills and plugins')(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole('button', { name: 'Expand Office documents skills' }),
    );
  },
};

export const ConfigureSkillsNoneAssigned: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Skills and plugins'),
};

/** Without edit access: only the assigned bundles, no checkboxes. */
export const ConfigureSkillsReadOnly: Story = {
  decorators: withRoutes(WITH_BUNDLES),
  args: { initialAgent: { ...rowFor(WITH_BUNDLES), canEdit: false } },
  play: configureSection('Skills and plugins'),
};

export const ConfigureTools: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Tools & access'),
};

/** Descriptions as MCP servers write them, several sentences long. */
const LONG_TOOLS = [
  {
    tool_name: 'pull_requests.get',
    description:
      'Get a single pull request by number, with its title, body, state, head and base branches, the reviews on it and its diff. Large diffs are cut at the size limit; page through the files to read the rest.',
  },
  {
    tool_name: 'pull_requests.create_review_comment',
    description:
      'Add a review comment to one line of a pull request diff. The comment joins the pending review when there is one, and is otherwise published at once. The line must be part of the diff.',
  },
  {
    tool_name: 'issues.list',
    description: 'List the issues of a repository.',
  },
].map((t) => ({
  ...t,
  tenant_id: 'ten_8f3a21',
  server_slug: 'github',
  scope: `mcp:github:${t.tool_name}:use`,
}));

/** The tools of one server opened, with long descriptions and long scopes. */
export const ConfigureToolsExpanded: Story = {
  decorators: withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), graderFleet(), {
    'GET /api/agents/mcp-tools': { servers: MCP_SERVERS, catalog: LONG_TOOLS },
  }),
  play: async (ctx) => {
    await configureSection('Tools & access')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    await userEvent.click(
      await within(dialog).findByRole('button', { name: 'Expand GitHub tools' }),
    );
  },
};

const WITH_GONE_TOOL: AgentType = {
  ...CODE_REVIEWER,
  mcp_tools: [...(CODE_REVIEWER.mcp_tools ?? []), 'mcp:github:repositories.delete:use'],
};

/** The server no longer offers one of the granted tools. */
export const ConfigureToolsGone: Story = {
  decorators: withRoutes(WITH_GONE_TOOL),
  args: { initialAgent: rowFor(WITH_GONE_TOOL) },
  play: configureSection('Tools & access'),
};

const WITH_GONE_CONNECTION: AgentType = {
  ...CODE_REVIEWER,
  connectors: [...(CODE_REVIEWER.connectors ?? []), { connection: 'jira', actions: ['read'] }],
};

/** A granted connection was deleted since: named above the cards, with a way to remove it. */
export const ConfigureConnectionGone: Story = {
  decorators: withRoutes(WITH_GONE_CONNECTION),
  args: { initialAgent: rowFor(WITH_GONE_CONNECTION) },
  play: async (ctx) => {
    await configureSection('Tools & access')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    (await within(dialog).findByText(/no longer exists/)).scrollIntoView({ block: 'center' });
  },
};

/** The same after "Remove it": an unsaved change, with nothing stored yet. */
export const ConfigureConnectionGoneRemoved: Story = {
  ...ConfigureConnectionGone,
  play: async (ctx) => {
    await ConfigureConnectionGone.play?.(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove it' }));
  },
};

/** A tool's scope as the platform writes it, with its group as a part of its own. */
const scoped = (server: string, name: string, description: string) => ({
  tenant_id: 'example',
  server_slug: server,
  tool_name: name,
  scope: `mcp:${server}:${name.replaceAll('.', ':')}:use`,
  description,
});

const GROUPED_TOOLS = [
  scoped('github', 'repos.read', 'Read the files of a repository.'),
  scoped('github', 'repos.write', 'Commit to a repository.'),
  scoped('github', 'issues.get', 'Fetch an issue and its comments.'),
  scoped('linear', 'issues.get', 'Fetch a ticket.'),
  scoped('linear', 'issues.create', 'Create a ticket.'),
];

const WITH_GROUP_GRANTS: AgentType = {
  ...CODE_REVIEWER,
  mcp_tools: ['mcp:github:repos:use', 'mcp:github:issues:get:use', 'mcp:linear:use'],
};

/** A grant over a group of tools and one over a whole server, beside a single grant. */
export const ConfigureToolsGroupGrants: Story = {
  decorators: withRoutes(
    WITH_GROUP_GRANTS,
    mockOverview,
    runsFor(WITH_GROUP_GRANTS),
    graderFleet(),
    {
      'GET /api/agents/mcp-tools': { servers: MCP_SERVERS, catalog: GROUPED_TOOLS },
    },
  ),
  args: { initialAgent: rowFor(WITH_GROUP_GRANTS) },
  play: async (ctx) => {
    await configureSection('Tools & access')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    await userEvent.click(
      await within(dialog).findByRole('button', { name: 'Expand GitHub tools' }),
    );
  },
};

export const ConfigureNetwork: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Network access'),
};

export const ConfigureGuardrails: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Guardrails'),
};

/** An amount that is not a number, after Save changes: the field and the footer say what it takes. */
export const ConfigureGuardrailsInvalidBudget: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: async (ctx) => {
    await configureSection('Guardrails')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    const amount = await within(dialog).findByLabelText('Agent budget in USD');
    await userEvent.clear(amount);
    await userEvent.type(amount, '1,000');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save changes' }));
  },
};

export const ConfigureDangerZone: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: configureSection('Delete agent'),
};

/** A caller without edit access: every field is read only. */
export const ConfigureReadOnly: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  args: { initialAgent: { ...rowFor(CODE_REVIEWER), canEdit: false } },
  play: configureSection('Behaviour'),
};

/** An agent declared in git: read only, with the managed-in-git notice. */
export const ConfigureManagedInGit: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  args: { initialAgent: { ...rowFor(CODE_REVIEWER), declared: true } },
  play: configureSection(),
};

/** The desk, as the factory from a repository that holds this agent. */
const heldBy = (answer?: () => Response): MockRoutes => ({
  'GET /api/agents/factories': {
    factories: [
      {
        ...DESK,
        agents: [{ id: CODE_REVIEWER.id, name: CODE_REVIEWER.slug }],
        import: {
          ...DESK.import!,
          items: [applied('agents', CODE_REVIEWER.slug, { id: CODE_REVIEWER.id })],
        },
        proposals: [{ ...PROPOSALS[0]!, name: CODE_REVIEWER.slug }],
      },
    ],
  },
  ...(answer && { [`POST /api/agents/factories/${DESK.id}/proposals`]: answer }),
});

const ofRepository = (answer?: () => Response): Partial<Story> => ({
  decorators: withRoutes(CODE_REVIEWER, undefined, undefined, undefined, heldBy(answer)),
  args: { initialAgent: { ...rowFor(CODE_REVIEWER), declared: true } },
});

/** An agent of a repository, for who may propose changes to it: the usual form, and a pull request in place of a save. */
const proposeName: NonNullable<Story['play']> = async (ctx) => {
  await within(ctx.canvasElement).findByText('Issue desk');
  await rename(ctx);
  await userEvent.click(
    within(ctx.canvasElement.ownerDocument.body).getByRole('button', { name: 'Propose change' }),
  );
};

export const ConfigurePropose: Story = {
  ...ofRepository(),
  play: async (ctx) => {
    await within(ctx.canvasElement).findByText('Issue desk');
    await rename(ctx);
  },
};

export const ConfigureProposeDialog: Story = { ...ofRepository(), play: proposeName };

const json = (status: number, body: object) => () =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

/** Somebody changed the agent in the branch since the last sync. */
export const ConfigureProposeMoved: Story = {
  ...ofRepository(
    json(409, {
      message:
        'agents/code-reviewer.yaml says something else about this in the branch than what is applied here',
      details: { reason: 'file_moved', url: 'https://github.com/example-org/issue-desk/commits' },
    }),
  ),
  play: async (ctx) => {
    await proposeName(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Open pull request' }));
    await body.findByText('See what changed');
  },
};

/** Opens Configure and changes the name, so the footer shows what is unsaved. */
const rename: NonNullable<Story['play']> = async (ctx) => {
  await configureSection()(ctx);
  const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
  await userEvent.type(await within(dialog).findByRole('textbox', { name: /Display name/ }), ' v2');
};

export const ConfigureUnsaved: Story = { decorators: withRoutes(CODE_REVIEWER), play: rename };

/** Without a display name, the save is refused and the field says why. */
export const ConfigureNoName: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: async (ctx) => {
    await configureSection()(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.clear(await body.findByRole('textbox', { name: /Display name/ }));
    await userEvent.click(await body.findByRole('button', { name: 'Save changes' }));
  },
};

/** Closing with a change asks what to do with it. */
export const ConfigureLeave: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: async (ctx) => {
    await rename(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Close' }));
  },
};

/** A new framework and a host taken away: the footer says what open runs keep and lose. */
export const ConfigureOpenRuns: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  play: async (ctx) => {
    await configureSection('Behaviour')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    await userEvent.click(await within(dialog).findByRole('radio', { name: 'Codex' }));
    await showSection(dialog, 'Network access');
    await userEvent.click(await within(dialog).findByRole('radio', { name: 'None' }));
  },
};

/** A save the server refuses with `status`: the dialog stays, with every edit and the reason. */
const refusedStory = (status: number, message: string): Story => ({
  decorators: withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), graderFleet(), {
    'PATCH /api/agents/types/:id': () => new Response(JSON.stringify({ message }), { status }),
  }),
  play: async (ctx) => {
    await rename(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Save changes' }));
  },
});

export const ConfigureRefusedPolicyAway: Story = refusedStory(
  503,
  'The policy service is not answering, so nothing was saved. Try again shortly.',
);

export const ConfigureRefusedDeleting: Story = refusedStory(
  409,
  'This agent is being deleted and cannot be changed.',
);

/** The Edit link on the Instructions card opens the Configure modal at Behaviour. */
export const EditInstructions: Story = {
  ...Overview,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'Edit instructions' }),
    );
  },
};

/** The Overview's Recent Runs: View all runs moves the URL to the Runs tab. */
export const OverviewViewAllRuns: Story = {
  ...Overview,
  play: async ({ canvasElement }) => {
    // Storybook's search params do not follow the history API, so the story checks the write.
    const replace = spyOn(window.history, 'replaceState').mockImplementation(() => undefined);
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: /View all runs/ }),
    );
    await expect(replace).toHaveBeenCalledWith(null, '', '/agents/code-reviewer?tab=runs');
    replace.mockRestore();
  },
};

/** The Runs tab seeded and served with one run data set. */
const runsStory = (set: RunsData): Story => ({
  decorators: withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER, set)),
  args: { initialRuns: runRowsFor(CODE_REVIEWER, set) },
  parameters: atQuery({ tab: 'runs' }),
});

/** Runs from pull requests, Slack, an alert, a schedule and a person, each with its source chips and starter. */
export const Runs: Story = runsStory('default');

/** Every summary far longer than the row: the title truncates, chips and time keep their place. */
export const RunsLongTitles: Story = runsStory('long');

/** Seven links on the newest run: two delivery chips, the other five behind "+5". */
export const RunsManySources: Story = runsStory('many');

/** No run has a source: the rows end with the starter and time. */
export const RunsNoSources: Story = runsStory('none');

export const RunsEmpty: Story = runsStory('empty');

/** The runs could not be read. */
export const RunsLoadError: Story = {
  ...runsStory('empty'),
  args: {
    initialRuns: [],
    initialStatus: 'error',
    initialError: 'The agent service did not answer.',
  },
};

/** A person who may not run the agent: no delete on a phone, a disabled one on a wide screen. */
export const RunsReadOnly: Story = {
  ...runsStory('default'),
  args: {
    initialAgent: { ...rowFor(CODE_REVIEWER), canRun: false },
    initialRuns: runRowsFor(CODE_REVIEWER),
  },
};

/**
 * Runs an integration's events started: a linked sender and one matched by email show as the
 * person, and unmatched senders keep the trigger's mark.
 */
export const RunsSenders: Story = runsStory('senders');

/** The search finds a run by the person its trigger's sender was matched to. */
export const RunsSearchBySender: Story = {
  ...runsStory('senders'),
  play: async ({ canvasElement }) => {
    await userEvent.type(await within(canvasElement).findByPlaceholderText('Search runs…'), 'Sam');
  },
};

export const Triggers: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  parameters: atQuery({ tab: 'triggers' }),
};

/** The Triggers tab with `routes` answering in place of the usual ones. */
const triggersStory = (routes: MockRoutes): Story => ({
  decorators: withRoutes(
    CODE_REVIEWER,
    mockOverview,
    runsFor(CODE_REVIEWER),
    graderFleet(),
    routes,
  ),
  parameters: atQuery({ tab: 'triggers' }),
});

/** An agent nothing starts by itself: no period, and one way to add a trigger. */
export const TriggersEmpty: Story = triggersStory({
  'GET /api/triggers': { data: { triggers: [], stats: null } },
});

/** A person who may read triggers but not change them. */
export const TriggersReadOnly: Story = triggersStory(
  sessionRoutes(ALL_NAV_SCOPES.filter((scope) => scope !== 'triggers:write')),
);

/** The triggers could not be read. */
export const TriggersLoadError: Story = triggersStory({
  'GET /api/triggers': () =>
    new Response(JSON.stringify({ message: 'The trigger service did not answer.' }), {
      status: 500,
    }),
});

const RELEASE_NOTES = AGENT_TYPES[3] ?? CODE_REVIEWER;

/** A delegated agent with no budget configured. */
export const DelegatedAgent: Story = {
  args: {
    initialAgent: rowFor(RELEASE_NOTES),
    initialRuns: runRowsFor(RELEASE_NOTES),
    initialOverview: mockOverview(RELEASE_NOTES.slug, '7d'),
  },
  decorators: withRoutes(RELEASE_NOTES),
  parameters: {
    nextjs: { appDirectory: true, navigation: { pathname: '/agents/release-notes' } },
  },
};

const PROVISIONING = AGENT_TYPES[5] ?? CODE_REVIEWER;

/** A freshly created agent that is still being provisioned. */
export const Provisioning: Story = {
  args: {
    initialAgent: rowFor(PROVISIONING),
    initialRuns: [],
    initialOverview: mockOverview(PROVISIONING.slug, '7d'),
  },
  decorators: withRoutes(PROVISIONING),
  parameters: {
    nextjs: { appDirectory: true, navigation: { pathname: '/agents/incident-scribe' } },
  },
};

export const NotFound: Story = {
  decorators: withRoutes(CODE_REVIEWER),
  args: { initialAgent: null, initialRuns: [], initialStatus: 'not_found', initialOverview: null },
};

// ── Grades ───────────────────────────────────────────────────────────────────

/** A story that opens the page at `query`, with `fleet` as the agent's Graders. */
const gradesStory = (
  query: Record<string, string>,
  fleet = graderFleet(),
  extra: Partial<Story> = {},
): Story => ({
  decorators: withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), fleet),
  parameters: atQuery(query),
  ...extra,
});

/** The Grades tab: twelve Graders, failing first. */
export const Grades: Story = gradesStory({ tab: 'grades' });

/** Forty Graders: paged, searchable and filtered by status. */
export const GradesManyGraders: Story = gradesStory({ tab: 'grades' }, graderFleet('many'));

/** An agent with no Graders. */
export const GradesNoGraders: Story = gradesStory({ tab: 'grades' }, graderFleet('none'));

/** The Failing quick filter. */
export const GradesFailing: Story = gradesStory({ tab: 'grades' }, graderFleet('many'), {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: /^Failing/ }));
  },
});

/** One Grader with five questions, one a choice and one a scale; the most failed question is open on its answers and runs. */
export const GraderPage: Story = gradesStory({ tab: 'grades', grader: 'summary-accurate' });

/** One Grader with a single question: its answers and its failed or uncertain runs follow the question. */
export const GraderPageOneQuestion: Story = gradesStory({ tab: 'grades', grader: 'ci-read' });

/** The Runs tab filtered to one question's failed runs, as the Grader page links to it. */
export const RunsFilteredByGrade: Story = gradesStory({
  tab: 'runs',
  grader: 'reads-callers',
  question: 'read-callers',
  verdict: 'fail',
});

/** The agent's Overview tab at a phone width. */
export const OverviewPhone: Story = {
  ...Overview,
  ...PHONE,
  parameters: { ...Overview.parameters, ...PHONE.parameters },
};

/** The agent's Overview tab at a tablet width. */
export const OverviewTablet: Story = {
  ...Overview,
  ...TABLET,
  parameters: { ...Overview.parameters, ...TABLET.parameters },
};

/** The agent's Runs tab at a phone width. */
export const RunsPhone: Story = {
  ...Runs,
  ...PHONE,
  parameters: { ...Runs.parameters, ...PHONE.parameters },
};

/** The agent's Runs tab at a tablet width. */
export const RunsTablet: Story = {
  ...Runs,
  ...TABLET,
  parameters: { ...Runs.parameters, ...TABLET.parameters },
};

/** The owner keeps every run on this agent's model. */
export const ConfigureRunModelFixed: Story = {
  decorators: withRoutes({ ...CODE_REVIEWER, run_model_choice: 'fixed' }),
  args: { initialAgent: rowFor({ ...CODE_REVIEWER, run_model_choice: 'fixed' }) },
  play: async (ctx) => {
    await configureSection('Behaviour')(ctx);
    const dialog = await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog');
    (await within(dialog).findByRole('button', { name: 'Always this model' })).scrollIntoView({
      block: 'center',
    });
  },
};
