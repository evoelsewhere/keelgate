// Example data for the stories and tests of the factories: invented repositories, people and tickets.

import type {
  AgentInsightsResponse,
  AgentRunStats,
  AgentType,
  Factory,
  FactoryActivity,
  FactoryExport,
  FactoryFiles,
  FactoryLimitState,
  FactoryPeople,
  FactoryProposal,
  FactoryRight,
  FactoryStepFigures,
  FactoryTicket,
  Flow,
  RepositoryImport,
  RepositoryImportItem,
  RunAgentRef,
  RunState,
  Ticket,
  Trigger,
  TriggerDelivery,
  TriggerDeliveryRun,
} from '@keelgate/shared/api';
import type { MockRoutes } from '@keelgate/storybook/mock-api';

const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const DAY = 24 * 60;

// ── The flow of an issue desk ─────────────────────────────────────────────────

/** The rights of who manages everything. */
export const EVERY_RIGHT: FactoryRight[] = [
  'read',
  'run',
  'triggers:switch',
  'agents:delegated:write',
  'triggers:write',
  'agents:autonomous:write',
  'manage',
];

export const DESK_FLOW: Flow = {
  lanes: ['On the issue', 'On the pull request', 'People and watch'],
  starts: [
    {
      title: 'Assigned',
      note: 'issue, to the bot',
      triggers: ['desk-assigned'],
      next: [{ step: 'spec' }, { step: 'build', note: 'a bug, or small' }],
    },
    {
      title: 'New issue',
      note: 'of a member',
      triggers: ['desk-new'],
      next: [{ step: 'spec' }, { step: 'build', note: 'a bug, or small' }],
    },
    {
      title: 'Review asked',
      note: 'pull request',
      triggers: ['desk-review-asked'],
      next: [{ step: 'build-check' }],
    },
    {
      title: 'Comment',
      note: '@desk-bot',
      triggers: ['desk-comment'],
      next: [{ step: 'talk' }],
    },
    {
      title: 'Every hour',
      note: '08:00 to 22:00',
      triggers: ['desk-heartbeat'],
      next: [{ step: 'watch' }],
    },
  ],
  steps: [
    {
      id: 'spec',
      title: 'Spec',
      kind: 'work',
      lane: 'On the issue',
      description: 'Writes the spec as a comment on the issue, or splits a large one.',
      agents: ['scoper'],
      triggers: ['desk-spec'],
      next: [{ step: 'spec-check' }],
    },
    {
      id: 'spec-check',
      title: 'Spec check',
      kind: 'check',
      lane: 'On the issue',
      description: 'Tests what the spec claims before anything is built.',
      agents: ['spec-verifier'],
      triggers: ['desk-spec-check'],
      next: [{ step: 'spec-review' }],
      returnsTo: { step: 'spec', note: 'fails, twice at most' },
    },
    {
      id: 'spec-review',
      title: 'Spec review',
      kind: 'decide',
      lane: 'On the issue',
      description: 'Decides whether the spec is worth building.',
      agents: ['product-owner'],
      triggers: ['desk-spec-review'],
      next: [{ step: 'build', note: 'spec approved' }],
      returnsTo: { step: 'spec', note: 'fails, twice at most' },
    },
    {
      id: 'build',
      title: 'Build',
      kind: 'work',
      lane: 'On the pull request',
      description: 'Builds the approved spec, opens the pull request and corrects it.',
      agents: ['builder'],
      triggers: ['desk-build', 'desk-build-again'],
      next: [{ step: 'build-check' }],
    },
    {
      id: 'build-check',
      title: 'Build check',
      kind: 'check',
      lane: 'On the pull request',
      description:
        'Two agents run the change and look for harm. Both must pass it. The third fail asks a person.',
      agents: ['build-verifier', 'risk-reviewer'],
      triggers: ['desk-build-check', 'desk-build-check-risk'],
      next: [{ step: 'qa' }],
      returnsTo: { step: 'build', note: 'fails, twice at most' },
    },
    {
      id: 'qa',
      title: 'QA',
      kind: 'check',
      lane: 'On the pull request',
      description: 'Uses the change the way a person would and shows pictures.',
      agents: ['qa'],
      triggers: ['desk-qa'],
      next: [{ step: 'review' }],
      returnsTo: { step: 'build', note: 'fails, twice at most' },
    },
    {
      id: 'review',
      title: 'Review',
      kind: 'decide',
      lane: 'On the pull request',
      description: 'Decides whether the result is what was asked for.',
      agents: ['product-owner'],
      triggers: ['desk-review'],
      next: [{ step: 'person', note: 'accepted' }],
      returnsTo: { step: 'build', note: 'fails, twice at most' },
    },
    {
      id: 'talk',
      title: 'The agent it asks for',
      kind: 'work',
      lane: 'People and watch',
      description: 'A model reads the comment and chooses the agent whose work it asks for.',
      agents: [
        'scoper',
        'spec-verifier',
        'product-owner',
        'builder',
        'build-verifier',
        'risk-reviewer',
        'qa',
      ],
    },
    {
      id: 'watch',
      title: 'Watcher',
      kind: 'watch',
      lane: 'People and watch',
      description:
        'Looks for tickets that stand still, starts them again once, then asks a person.',
      agents: ['watcher'],
      next: [{ step: 'person', note: 'asks' }],
    },
    {
      id: 'person',
      title: 'A person',
      kind: 'person',
      lane: 'People and watch',
      description: 'Merges the pull request on GitHub, and answers when an agent asks.',
    },
  ],
};

// ── Agents and triggers ───────────────────────────────────────────────────────

const AGENT_NAMES: Record<string, string> = {
  scoper: 'Scoper',
  'spec-verifier': 'Spec verifier',
  'product-owner': 'Product owner',
  builder: 'Builder',
  'build-verifier': 'Build verifier',
  'risk-reviewer': 'Risk reviewer',
  qa: 'QA',
  watcher: 'Watcher',
};

export const agentOf = (slug: string, name = AGENT_NAMES[slug] ?? slug): AgentType => ({
  id: `at-${slug}`,
  tenant_id: 'tenant-1',
  name,
  slug,
  description: '',
  system_prompt: '',
  framework: 'claude-code',
  grant_scopes: [],
  connectivity: { mode: 'none' },
  max_concurrent_runs: 1,
  state: 'active',
  model_id: slug === 'watcher' ? 'anthropic/claude-haiku-4-5' : 'anthropic/claude-sonnet-5-6',
  can_run: true,
  source: 'declared',
  repository: 'github.com/example-org/issue-desk',
  created_at: minutesAgo(20 * DAY),
  updated_at: minutesAgo(2 * DAY),
});

/** What an agent of the desk works with. Only the builder may change code. */
const workOf = (slug: string): Partial<AgentType> => ({
  reasoning_effort: 'high',
  environments: [
    { environment_id: slug === 'product-owner' ? 'env-light' : 'env-dev', is_default: true },
  ],
  bundles: ['desk-core', slug === 'builder' ? 'desk-build' : 'desk-checks'],
  connectors: [
    {
      connection: 'github',
      actions: [
        'issues:write',
        'pulls:write',
        slug === 'builder' ? 'contents:write' : 'contents:read',
      ],
      resources: ['shop'],
    },
  ],
});

export const DESK_AGENTS: AgentType[] = Object.keys(AGENT_NAMES).map((slug) => ({
  ...agentOf(slug),
  ...workOf(slug),
}));

/** One agent as its own page reads it, with the budget that the list leaves out. */
export const withBudget = (agent: AgentType): AgentType => ({
  ...agent,
  budget: { per_run_limit_usd: 10, limit_usd: 100, reset_cadence: 'monthly' },
});

export const DESK_ENVIRONMENTS = [
  { id: 'env-dev', name: 'Desk dev' },
  { id: 'env-light', name: 'Desk light' },
];

const firedAt = (last: string | null): NonNullable<Trigger['stats']> => ({
  last_fired_at: last,
  deliveries: 12,
  started: 12,
  failed: 0,
  status_counts: {},
  buckets: [],
});

export const triggerOf = (
  name: string,
  agent: string | string[],
  more: Partial<Trigger> = {},
): Trigger => ({
  id: `tr-${name}`,
  tenant_id: 'tenant-1',
  kind: 'webhook',
  source_id: 'src-github',
  source: 'declared',
  imported: true,
  name,
  agent_type_id: typeof agent === 'string' ? `at-${agent}` : '',
  agent_slug: typeof agent === 'string' ? agent : '',
  ...(typeof agent !== 'string' && {
    target_kind: 'routed' as const,
    routing: {
      candidates: agent.map((a) => `at-${a}`),
      model: 'anthropic/claude-haiku-4-5',
      confidence: 'balanced' as const,
      join_runs: false,
      fallback_agent_type_id: null,
    },
  }),
  prompt_template: 'Do the work of your station.',
  enabled: true,
  created_at: minutesAgo(20 * DAY),
  updated_at: minutesAgo(2 * DAY),
  can_fire: true,
  stats: firedAt(minutesAgo(50)),
  ...more,
});

const labelled = (thing: 'issues' | 'pull_request', label: string): Partial<Trigger> => ({
  event_type: thing,
  match_condition: {
    action: ['labeled'],
    'label.name': [`stage:${label}`],
    'repository.full_name': ['example-org/shop'],
  },
});

export const DESK_TRIGGERS: Trigger[] = [
  triggerOf('desk-assigned', ['scoper', 'builder'], {
    event_type: 'issues',
    match_condition: { action: ['assigned'], 'assignee.login': ['desk-bot'] },
  }),
  triggerOf('desk-new', ['scoper', 'builder'], {
    event_type: 'issues',
    match_condition: { action: ['opened'] },
    enabled: false,
    stats: firedAt(null),
  }),
  triggerOf('desk-review-asked', 'risk-reviewer', {
    event_type: 'pull_request',
    match_condition: { action: ['review_requested'], 'requested_reviewer.login': ['desk-bot'] },
  }),
  triggerOf('desk-spec', 'scoper', labelled('issues', 'spec')),
  triggerOf('desk-spec-check', 'spec-verifier', labelled('issues', 'spec-check')),
  triggerOf('desk-spec-review', 'product-owner', labelled('issues', 'spec-review')),
  triggerOf('desk-build', 'builder', labelled('issues', 'build')),
  triggerOf('desk-build-again', 'builder', labelled('pull_request', 'build')),
  triggerOf('desk-build-check', 'build-verifier', labelled('pull_request', 'build-check')),
  triggerOf('desk-build-check-risk', 'risk-reviewer', labelled('pull_request', 'build-check')),
  triggerOf('desk-qa', 'qa', labelled('pull_request', 'qa')),
  triggerOf('desk-review', 'product-owner', labelled('pull_request', 'review')),
  triggerOf(
    'desk-comment',
    [
      'scoper',
      'spec-verifier',
      'product-owner',
      'builder',
      'build-verifier',
      'risk-reviewer',
      'qa',
    ],
    {
      event_type: 'issue_comment',
      match_condition: { action: ['created'] },
      match_contains: { 'comment.body': ['@desk-bot'] },
    },
  ),
  triggerOf('desk-heartbeat', 'watcher', {
    kind: 'scheduled',
    schedule_config: { cron_expression: '0 8-22 * * *', timezone: 'Europe/Berlin' },
  }),
];

// ── The import ────────────────────────────────────────────────────────────────

export const applied = (
  kind: RepositoryImportItem['kind'],
  name: string,
  more: Partial<RepositoryImportItem> = {},
): RepositoryImportItem => ({
  kind,
  name,
  id: kind === 'agents' ? `at-${name}` : kind === 'triggers' ? `tr-${name}` : `env-${name}`,
  outcome: 'Projected',
  ready: true,
  ...more,
});

/** The factory of a repository, with the members that its sync applied. */
export function factoryOf(repository: RepositoryImport): Factory {
  const members = (kind: RepositoryImportItem['kind']) =>
    repository.items.flatMap((i) => (i.kind === kind && i.id ? [{ id: i.id, name: i.name }] : []));
  const { id, name, description, flow, created_at } = repository;
  return {
    id,
    name,
    ...(description && { description }),
    ...(flow && { flow }),
    agents: members('agents'),
    triggers: members('triggers'),
    import: repository,
    created_at,
    rights: EVERY_RIGHT,
  };
}

const DESK_IMPORT: RepositoryImport = {
  id: 'factory-desk',
  name: 'Issue desk',
  description: 'Takes an issue to a pull request that is ready to merge.',
  flow: DESK_FLOW,
  connection: 'github-example-org',
  repository: 'example-org/issue-desk',
  branch: '',
  follow: true,
  start_disabled: true,
  approved_by: { id: 'u-1', name: 'Sam Lee' },
  approved_at: minutesAgo(20 * DAY),
  commit: '4f1c9a27d0b3e5866a1f0c2d9e7b8a6543210fed',
  settled: true,
  items: [
    applied('environments', 'desk-dev'),
    applied('environments', 'desk-small'),
    ...DESK_AGENTS.map((a) => applied('agents', a.slug)),
    ...DESK_TRIGGERS.map((t) => applied('triggers', t.name)),
  ],
  checked_at: minutesAgo(6),
  applied_at: minutesAgo(3 * 60),
  created_at: minutesAgo(20 * DAY),
};

export const DESK = factoryOf(DESK_IMPORT);

function withoutFlow(factory: RepositoryImport): RepositoryImport {
  const rest = { ...factory };
  delete rest.flow;
  return rest;
}

/** The same repository before its author wrote down the flow. */
export const DESK_WITHOUT_FLOW = factoryOf(withoutFlow({ ...DESK_IMPORT, id: 'factory-plain' }));

// ── What it did ───────────────────────────────────────────────────────────────

const ref = (slug: string): RunAgentRef => ({
  id: `at-${slug}`,
  slug,
  name: AGENT_NAMES[slug] ?? slug,
});

/** A stop on the way of a ticket: the step, its agent, the state of the run and since when. */
type Stop = [step: string, agent: string, state: RunState, minutes: number];

export function ticketOf(
  number: number,
  title: string,
  group: Ticket['group'],
  stops: Stop[],
  more: Partial<FactoryTicket> = {},
): FactoryTicket {
  const pull = number % 2 === 0;
  const path = stops.map(([step, agent, state, minutes], i) => ({
    step,
    run: { id: `run-${number}-${i}`, agent: ref(agent), state, since: minutesAgo(minutes) },
  }));
  const last = path.at(-1)!;
  return {
    id: `ticket-${number}`,
    group,
    title,
    objects: [
      {
        key: `github:github.com/example-org/shop#${number}`,
        kind: pull ? 'pull_request' : 'issue',
        provider: 'github',
        label: `example-org/shop#${number}`,
        title,
        url: `https://github.com/example-org/shop/${pull ? 'pull' : 'issues'}/${number}`,
        stage: null,
        stage_unknown: true,
        heard_at: null,
      },
    ],
    stage: null,
    stage_unknown: true,
    run: last.run,
    runs: path.length,
    cost_usd: 0,
    others_hidden: false,
    step: last.step,
    path,
    ...more,
  };
}

export const DESK_TICKETS = (): FactoryTicket[] => [
  ticketOf(
    170,
    'Say which address a parcel goes to',
    'waiting',
    [
      ['spec', 'scoper', 'completed', 200],
      ['build', 'builder', 'idle', 72],
    ],
    { cost_usd: 1.35 },
  ),
  ticketOf(
    168,
    'A payment tries again after a lost connection',
    'working',
    [
      ['spec', 'scoper', 'completed', 900],
      ['spec-check', 'spec-verifier', 'completed', 860],
      ['spec-review', 'product-owner', 'completed', 840],
      ['build', 'builder', 'completed', 700],
      ['build-check', 'build-verifier', 'completed', 640],
      ['build', 'builder', 'completed', 300],
      ['build-check', 'risk-reviewer', 'active', 22],
    ],
    { cost_usd: 6.74 },
  ),
  ticketOf(
    164,
    'Sort the orders by price',
    'working',
    [
      ['build', 'builder', 'completed', 90],
      ['build-check', 'build-verifier', 'active', 4],
    ],
    { cost_usd: 0.52 },
  ),
  ticketOf(
    171,
    'Pages forget their filters',
    'working',
    [
      ['spec', 'scoper', 'completed', 500],
      ['build', 'builder', 'active', 51],
    ],
    { cost_usd: 0.31, others_hidden: true },
  ),
  ticketOf(
    162,
    'Show the price with tax',
    'resting',
    [
      ['build', 'builder', 'completed', 400],
      ['build-check', 'build-verifier', 'completed', 300],
      ['qa', 'qa', 'completed', 200],
      ['review', 'product-owner', 'completed', 64],
    ],
    { cost_usd: 4.1 },
  ),
  ticketOf(
    159,
    'The search finds nothing with an accent',
    'resting',
    [['spec', 'scoper', 'failed', 3 * DAY]],
    { cost_usd: 0.12 },
  ),
  ticketOf(
    157,
    'Explain the delivery times',
    'resting',
    [['', 'product-owner', 'completed', 4 * DAY]],
    { cost_usd: 0.08 },
  ),
];

const figures = (
  step: string,
  runs: number,
  sentBack: number | null,
  minutes: number | null,
  cost: number,
): FactoryStepFigures => ({
  step,
  runs,
  sent_back: sentBack,
  median_ms: minutes === null ? null : minutes * 60_000,
  cost_usd: cost,
});

export const DESK_ACTIVITY = (): FactoryActivity => ({
  since: minutesAgo(7 * DAY),
  runs: 168,
  cost_usd: 41.2,
  capped: false,
  others_hidden: false,
  steps: [
    figures('spec', 22, null, 14, 5.1),
    figures('spec-check', 21, 4, 9, 2.4),
    figures('spec-review', 17, 1, 4, 0.9),
    figures('build', 29, 0, 48, 14.3),
    figures('build-check', 41, 11, 45, 12.6),
    figures('qa', 14, 2, 21, 4.2),
    figures('review', 12, 0, 5, 0.8),
    figures('talk', 6, null, 3, 0.5),
    figures('watch', 6, null, 1, 0.4),
    figures('person', 0, 0, null, 0),
  ],
  handovers: [],
  tickets: DESK_TICKETS(),
  tickets_since: minutesAgo(30 * DAY),
  tickets_capped: false,
});

/** What the runs of the desk recorded, for the factory that has no flow. Its steps are the agents. */
export const PLAIN_ACTIVITY = (): FactoryActivity => ({
  ...DESK_ACTIVITY(),
  steps: DESK_AGENTS.map((a, i) => figures(a.slug, 20 - i, null, 10 + i, 4 - i / 3)),
  handovers: [
    { from: 'builder', to: 'build-verifier', runs: 21 },
    { from: 'builder', to: 'risk-reviewer', runs: 20 },
    { from: 'scoper', to: 'spec-verifier', runs: 18 },
    { from: 'spec-verifier', to: 'product-owner', runs: 14 },
    { from: 'product-owner', to: 'builder', runs: 12 },
    { from: 'build-verifier', to: 'qa', runs: 11 },
    { from: 'risk-reviewer', to: 'qa', runs: 11 },
    { from: 'qa', to: 'product-owner', runs: 9 },
    { from: 'build-verifier', to: 'builder', runs: 8 },
    { from: 'spec-verifier', to: 'scoper', runs: 4 },
  ],
  tickets: DESK_TICKETS().map((t) => ({
    ...t,
    step: t.run.agent.slug,
    path: t.path.map((p) => ({ ...p, step: p.run.agent.slug })),
  })),
});

export const NO_ACTIVITY = (factory: Factory): FactoryActivity => ({
  since: minutesAgo(7 * DAY),
  runs: 0,
  cost_usd: 0,
  capped: false,
  others_hidden: false,
  steps: (factory.flow?.steps.map((s) => s.id) ?? factory.agents.map((a) => a.name)).map((id) =>
    figures(id, 0, null, null, 0),
  ),
  handovers: [],
  tickets: [],
  tickets_since: minutesAgo(30 * DAY),
  tickets_capped: false,
});

// ── Other factories ───────────────────────────────────────────────────────────

export const RELEASE_NOTES = factoryOf({
  ...DESK_IMPORT,
  id: 'factory-notes',
  name: 'Release notes',
  description: 'Writes the notes of a release and asks a person to publish them.',
  repository: 'example-org/release-desk',
  flow: {
    steps: [
      { id: 'write', title: 'Write', kind: 'work', agents: ['writer'], triggers: ['tag-pushed'] },
    ],
  },
  items: [applied('agents', 'writer'), applied('triggers', 'tag-pushed')],
});

/** One part was refused, and its triggers are off. */
export const ALERT_DESK = factoryOf({
  ...withoutFlow(DESK_IMPORT),
  id: 'factory-alerts',
  name: 'Alert desk',
  description: 'Looks into an alert, writes down the cause and proposes a fix.',
  repository: 'example-org/alert-desk',
  branch: 'live',
  items: [
    applied('agents', 'triage'),
    {
      kind: 'agents',
      name: 'fixer',
      outcome: 'Invalid',
      message:
        'needs rights that Sam Lee does not have: connection:github-example-org:contents:write',
      ready: false,
    },
    {
      kind: 'agents',
      name: 'reporter',
      outcome: 'NameConflict',
      message: 'an agent built in the console has this name',
      ready: false,
      replaceable: true,
    },
    applied('triggers', 'alert-fired'),
  ],
});

/** The last commit has a mistake in keelgate.yml. */
export const BROKEN = factoryOf({
  ...DESK_IMPORT,
  id: 'factory-broken',
  name: 'Docs desk',
  description: 'Keeps the guides in step with the code.',
  repository: 'example-org/docs-desk',
  error:
    'the repository cannot be imported: keelgate.yml: flow, step "check" names the agent "tester", which the repository does not hold\nkeelgate.yml: flow, step "merge" stands in the lane "Persons", which lanes does not list',
});

/** Made in the console: no repository, and no flow that anybody wrote down. */
export const SUPPORT: Factory = {
  id: 'factory-support',
  name: 'Support',
  description: 'Answers questions of customers and hands the hard ones to a person.',
  agents: [
    { id: 'at-helper', name: 'helper' },
    { id: 'at-writer', name: 'writer' },
  ],
  triggers: [
    { id: 'tr-question', name: 'question' },
    { id: 'tr-any-comment', name: 'any-comment', shared: true },
  ],
  created_at: minutesAgo(3 * DAY),
  rights: EVERY_RIGHT,
};

/** What is in no other factory. */
export const GENERAL: Factory = {
  id: 'general',
  name: 'General',
  description: 'Agents that are in no other factory.',
  general: true,
  agents: [{ id: 'at-notes', name: 'notes' }],
  triggers: [],
  created_at: '0001-01-01T00:00:00Z',
  rights: EVERY_RIGHT,
};

// ── Routes ────────────────────────────────────────────────────────────────────

/** Answers what the pages of these factories read. */
/** Where the triggers of the factories come from. */
export const SOURCES = [{ id: 'src-github', name: 'github', provider: 'github' }];

/** What each agent spent in a period, for the tab Agents. */
export const DESK_INSIGHTS: AgentInsightsResponse = {
  period: '7d',
  time_zone: 'Europe/Berlin',
  usage: DESK_AGENTS.map((a, i) => ({
    agent_slug: a.slug,
    prompt_tokens: 90_000,
    completion_tokens: 12_000,
    cache_read_tokens: 400_000,
    cache_creation_tokens: 30_000,
    total_tokens: 532_000,
    estimated_cost_usd: [6.1, 3.2, 4.4, 13.9, 7.8, 4.2, 1.1, 0.5][i] ?? 1,
  })),
  total_cost_usd: 63.7,
  previous_total_usd: 58.2,
  models: [],
  trend: [],
};

/** Two runs of the Builder and one of QA are live. */
export const DESK_RUN_STATS = {
  current: {
    total: 90,
    by_state: { active: 3 },
    live: 3,
    longest_live_ms: 22 * 60_000,
    live_by_agent_type: { 'at-builder': 2, 'at-qa': 1 },
  },
} as unknown as AgentRunStats;

export const PEOPLE: FactoryPeople = {
  people: [
    { principal_id: 'usr_9d51a3', role: 'runner' },
    { principal_id: 'usr_b2c840', role: 'viewer' },
  ],
  wider: [{ principal_id: 'usr_42b7e9', role: 'runner' }],
  groups: [
    { name: 'platform-admin', role: 'manager', reserved: true },
    { name: 'support-leads', role: 'viewer' },
  ],
  names: { usr_9d51a3: 'Maya Chen', usr_b2c840: 'Tomas Lind', usr_42b7e9: 'Dev Operator' },
};

/** A limit with some of each kind, and one agent that is over it. */
export const LIMIT: FactoryLimitState = {
  limit: {
    connections: ['github'],
    tools: null,
    models: ['anthropic/claude-haiku'],
    skills: null,
    internet: 'hosts',
    hosts: ['*.example.com'],
    monthly_usd: 200,
  },
  month_usd: 63.7,
  stopped: [
    {
      id: 'at-writer',
      slug: 'writer',
      name: 'Writer',
      over: ['the connection team-slack', 'the model anthropic/claude-opus'],
    },
  ],
};

/** What the lists of the tab Limits offer. */
export const OFFERS: MockRoutes = {
  'GET /api/agents/connectors': {
    data: ['github', 'gitlab', 'jira', 'team-slack'].map((name) => ({
      name,
      adapter: name,
      actions: [],
      baseline: [],
      ...(name === 'team-slack' && { integration: 'slack' }),
    })),
  },
  'GET /api/agents/mcp-tools': {
    servers: [
      { name: 'docs', display_name: 'Docs' },
      { name: 'tracker', display_name: 'Tracker' },
    ],
    catalog: [],
  },
  'GET /api/models': {
    data: [
      ['anthropic/claude-haiku', 'Claude Haiku'],
      ['anthropic/claude-opus', 'Claude Opus'],
      ['google/gemini-flash', 'Gemini Flash'],
    ].map(([id, display_name]) => ({
      id,
      display_name,
      status: 'available',
      capabilities: ['chat'],
    })),
  },
  'GET /api/skills/bundles': { data: [{ slug: 'house-style', name: 'House style' }] },
};

/** A pull request that waits for its merge. */
export const EXPORT: FactoryExport = {
  connection: 'github-example-org',
  repository: 'example-org/agents',
  branch: 'main',
  number: 41,
  url: 'https://github.com/example-org/agents/pull/41',
  state: 'open',
  opened_by: { id: 'usr_42b7e9', name: 'Dev Operator' },
  opened_at: minutesAgo(25),
};

/** What reached the triggers of the desk, the newest first. */
export const DESK_DELIVERIES = (): TriggerDelivery[] => {
  const delivery = (
    n: number,
    trigger: string,
    event: string,
    minutes: number,
    outcome: Partial<TriggerDeliveryRun> & { status: string },
    from: [id: string, name: string] = ['usr_9d51a3', 'Maya Chen'],
  ): TriggerDelivery => {
    const failed = outcome.status === 'failed';
    return {
      id: `dlv-${n}`,
      tenant_id: 'tenant-1',
      kind: 'webhook',
      source_id: 'src-github',
      trigger_id: `tr-${trigger}`,
      trigger_name: trigger,
      event_type: event,
      status: failed ? 'failed' : outcome.status === 'filtered' ? 'skipped' : 'dispatched',
      ...(outcome.run_id && { run_id: outcome.run_id }),
      ...(outcome.error && { error: outcome.error }),
      sender: {
        external_id: from[0],
        name: from[1],
        user_id: from[0],
        user_name: from[1],
        match: 'link',
      },
      received_at: minutesAgo(minutes),
      runs: [
        {
          id: `out-${n}`,
          delivery_id: `dlv-${n}`,
          trigger_id: `tr-${trigger}`,
          trigger_name: trigger,
          created_at: minutesAgo(minutes),
          ...outcome,
        },
      ],
    };
  };
  return [
    delivery(1, 'desk-build', 'issues', 4, { status: 'dispatched', run_id: 'run-81' }),
    delivery(2, 'desk-build-check', 'pull_request', 11, { status: 'dispatched', run_id: 'run-80' }),
    delivery(3, 'desk-build-again', 'pull_request', 26, { status: 'joined', run_id: 'run-77' }),
    delivery(
      4,
      'desk-assigned',
      'issues',
      52,
      { status: 'failed', error: 'The agent has reached its budget of $100.00 a month.' },
      ['usr_42b7e9', 'Dev Operator'],
    ),
    delivery(5, 'desk-build', 'issues', 95, { status: 'filtered' }),
  ];
};

/** Two changes of the desk that wait for a merge. */
export const PROPOSALS: FactoryProposal[] = [
  {
    id: 'prop-2',
    kind: 'agents',
    name: 'builder',
    title: 'Let the Builder think longer',
    number: 58,
    url: 'https://github.com/example-org/issue-desk/pull/58',
    opened_by: { id: 'usr_42b7e9', name: 'Dev Operator' },
    opened_at: minutesAgo(12),
  },
  {
    id: 'prop-1',
    kind: 'triggers',
    name: 'desk-heartbeat',
    title: 'Look every two hours',
    number: 55,
    url: 'https://github.com/example-org/issue-desk/pull/55',
    opened_by: { id: 'usr_9d51a3', name: 'Maya Chen' },
    opened_at: minutesAgo(3 * 60),
  },
];

/** What an export of Support holds, and what stays. */
export const FILES: FactoryFiles = {
  files: [
    'keelgate.yml',
    'keelgate/agents/helper.yaml',
    'keelgate/agents/writer.yaml',
    'keelgate/environments/web.yaml',
    'keelgate/triggers/question.yaml',
  ].map((path) => ({ path, content: '' })),
  left_out: [
    { kind: 'triggers', name: 'any-comment', why: 'It starts agents of other factories too.' },
    {
      kind: 'triggers',
      name: 'Tell the team',
      why: 'In a file a name has small letters, digits and hyphens only, and at most 63 of them. Rename it first.',
    },
  ],
  notes: [
    'The environments follow the repository too, also for agents of other factories that run in them.',
  ],
};

export function factoryRoutes(
  factories: [Factory, FactoryActivity][],
  {
    agents = DESK_AGENTS,
    triggers = DESK_TRIGGERS,
  }: { agents?: AgentType[]; triggers?: Trigger[] } = {},
): MockRoutes {
  return {
    'GET /api/agents/factories': { factories: factories.map(([f]) => f) },
    ...Object.fromEntries(
      factories.flatMap(([f, activity]) => [
        [`GET /api/agents/factories/${f.id}`, f],
        [`GET /api/agents/factories/${f.id}/activity`, activity],
        [`GET /api/agents/factories/${f.id}/limit`, { limit: null, month_usd: 12.4, stopped: [] }],
        [`GET /api/policy/factories/${f.id}/people`, PEOPLE],
      ]),
    ),
    'GET /api/agents/types': { data: agents },
    ...Object.fromEntries(
      agents.map((a) => [`GET /api/agents/types/${a.id}`, { data: withBudget(a) }]),
    ),
    'GET /api/agents/environments': { data: DESK_ENVIRONMENTS },
    'GET /api/trigger-sources': { data: SOURCES },
    'GET /api/triggers': { data: { triggers, stats: null } },
    'GET /api/agents/insights': DESK_INSIGHTS,
    'GET /api/agents/runs/stats': { data: DESK_RUN_STATS },
  };
}
