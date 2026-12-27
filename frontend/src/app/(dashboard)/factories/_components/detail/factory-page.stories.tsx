import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import type { Factory, FactoryActivity, FactoryLimitState, Flow } from '@keelgate/shared/api';
import { FactoryPage } from './factory-page';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  DESK_ACTIVITY,
  DESK_AGENTS,
  DESK_DELIVERIES,
  DESK_TRIGGERS,
  DESK_WITHOUT_FLOW,
  EXPORT,
  FILES,
  LIMIT,
  OFFERS,
  NO_ACTIVITY,
  PEOPLE,
  PLAIN_ACTIVITY,
  PROPOSALS,
  RELEASE_NOTES,
  agentOf,
  applied,
  SUPPORT,
  factoryOf,
  factoryRoutes,
  ticketOf,
  triggerOf,
} from '../factories-mock-data';

/** One factory: the diagram of its flow, its tickets, its parts and its repository. */
const meta: Meta<typeof FactoryPage> = {
  title: 'Pages/Factories/Detail',
  component: FactoryPage,
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj<typeof FactoryPage>;

function story(
  factory: Factory,
  activity: FactoryActivity,
  {
    query = {},
    routes = {},
    ...parts
  }: Parameters<typeof factoryRoutes>[1] & {
    query?: Record<string, string>;
    routes?: MockRoutes;
  } = {},
): Story {
  return {
    args: { id: factory.id },
    decorators: [dashboardPage({ ...factoryRoutes([[factory, activity]], parts), ...routes })],
    parameters: {
      nextjs: {
        appDirectory: true,
        navigation: { pathname: `/factories/${factory.id}`, query },
      },
    },
  };
}

/** The story in a frame of another size, which leaves its address as it is. */
const inFrame = (base: Story, frame: typeof PHONE | typeof TABLET): Story => ({
  ...base,
  globals: frame.globals,
  parameters: { ...base.parameters, ...frame.parameters },
});

/** A step is chosen, tickets are in work, and one of them waits for a reply. */
export const WithFlow: Story = story(DESK, DESK_ACTIVITY(), { query: { step: 'build-check' } });

/** A step that many things start, one of them turned off, and that has two tickets in work. */
export const BuildStep: Story = story(DESK, DESK_ACTIVITY(), { query: { step: 'build' } });

export const NothingChosen: Story = story(DESK, DESK_ACTIVITY());

/** The way of one ticket, which came back once. */
export const FollowTicket: Story = story(DESK, DESK_ACTIVITY(), {
  query: { ticket: 'ticket-168' },
});

export const Phone: Story = inFrame(NothingChosen, PHONE);

export const PhoneStep: Story = {
  ...inFrame(NothingChosen, PHONE),
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: /^Build check/ }),
    );
    await within(document.body).findByText('Last 7 days');
  },
};

export const Tablet: Story = inFrame(NothingChosen, TABLET);

/** keelgate.yml has no flow: the agents are the steps, joined by what their runs recorded. */
export const WithoutFlow: Story = story(DESK_WITHOUT_FLOW, PLAIN_ACTIVITY());

/** The same before anything ran: only the triggers say who starts. */
export const WithoutFlowNothingRan: Story = story(
  DESK_WITHOUT_FLOW,
  NO_ACTIVITY(DESK_WITHOUT_FLOW),
);

export const OneStep: Story = story(RELEASE_NOTES, NO_ACTIVITY(RELEASE_NOTES), {
  agents: [agentOf('writer', 'Writer')],
  triggers: [
    triggerOf('tag-pushed', 'writer', {
      event_type: 'release',
      match_condition: { action: ['published'] },
    }),
  ],
});

const LONG = Array.from({ length: 20 }, (_, i) => i);
const TWENTY: Flow = {
  lanes: ['Collect', 'Write', 'Publish'],
  starts: [
    { title: 'Tag pushed', triggers: ['desk-assigned'], next: [{ step: 'step-1' }] },
    { title: 'By hand', triggers: ['desk-new'], next: [{ step: 'step-9', note: 'skip ahead' }] },
  ],
  steps: LONG.map((i) => ({
    id: `step-${i + 1}`,
    title: `Station ${i + 1}`,
    kind: (['work', 'check', 'work', 'decide', 'watch'] as const)[i % 5]!,
    lane: ['Collect', 'Write', 'Publish'][Math.floor(i / 8)]!,
    agents: [DESK_AGENTS[i % DESK_AGENTS.length]!.slug],
    next: i < 19 ? [{ step: `step-${i + 2}` }] : [],
    ...(i % 6 === 5 && { returnsTo: { step: `step-${i - 2}`, note: 'not good enough' } }),
  })),
};

export const TwentySteps: Story = story(
  { ...DESK, flow: TWENTY },
  {
    ...DESK_ACTIVITY(),
    tickets: [ticketOf(12, 'The third release', 'working', [['step-7', 'qa', 'active', 12]])],
  },
);

export const NothingRan: Story = story(DESK, NO_ACTIVITY(DESK), { query: { step: 'spec' } });

/** The repository cannot be read. What it brought stays, and the page says why. */
export const SyncError: Story = story(BROKEN, DESK_ACTIVITY());

/** An agent asks for more than the person who imported may give, and a name is taken. */
export const PartRefused: Story = story(ALERT_DESK, NO_ACTIVITY(ALERT_DESK), {
  query: { tab: 'repository' },
  agents: [agentOf('triage', 'Triage')],
  triggers: [triggerOf('alert-fired', 'triage', { event_type: 'alert.firing' })],
});

export const Tickets: Story = story(DESK, DESK_ACTIVITY(), { query: { tab: 'tickets' } });

export const Agents: Story = story(DESK, DESK_ACTIVITY(), { query: { tab: 'agents' } });

export const AgentsPhone: Story = inFrame(Agents, PHONE);

export const Triggers: Story = story(DESK, DESK_ACTIVITY(), { query: { tab: 'triggers' } });

export const TriggersPhone: Story = inFrame(Triggers, PHONE);

export const TicketsPhone: Story = inFrame(Tickets, PHONE);

/** Some of its agents are not shared with the viewer. */
export const SomeAgentsHidden: Story = story(DESK, DESK_ACTIVITY(), {
  query: { tab: 'agents' },
  agents: DESK_AGENTS.slice(0, 3),
});

/** Made in the console: there is no repository to sync, and the diagram comes from what runs left. */
export const WithoutRepository: Story = story(
  SUPPORT,
  {
    ...NO_ACTIVITY(SUPPORT),
    runs: 12,
    cost_usd: 1.84,
    handovers: [{ from: 'helper', to: 'writer', runs: 4 }],
  },
  {
    agents: [agentOf('helper', 'Helper'), agentOf('writer', 'Writer')],
    triggers: [
      triggerOf('question', 'helper', { event_type: 'issues', source: 'api', imported: false }),
      triggerOf('any-comment', ['helper', 'builder'], {
        event_type: 'issue_comment',
        source: 'api',
        imported: false,
      }),
    ],
  },
);

export const Repository: Story = story(DESK, DESK_ACTIVITY(), { query: { tab: 'repository' } });

const WORDY = 'Checks the migration of every database';
const LONG_NAMES = factoryOf({
  ...DESK.import!,
  name: 'The factory that keeps the long names of a careful author',
  description:
    'Reads every request that comes in, compares it with what was promised before, and passes it to the people who know the answer.',
  repository: 'example-org-with-a-long-name/repository-of-the-factory-with-long-names',
  flow: {
    lanes: ['Before the change is written down', 'After the change was written down'],
    starts: [
      {
        title: 'A colleague asks for a change',
        note: 'in any of our channels',
        triggers: ['desk-assigned'],
        next: [{ step: 'compare', note: 'when it is new to everyone' }],
      },
    ],
    steps: [
      {
        id: 'compare',
        title: 'Compares it with earlier promises',
        kind: 'work',
        lane: 'Before the change is written down',
        agents: ['with-long-name'],
        next: [{ step: 'check', note: 'nothing speaks against it' }],
      },
      {
        id: 'check',
        title: WORDY,
        kind: 'check',
        lane: 'After the change was written down',
        agents: ['with-long-name', 'qa'],
        triggers: ['a-trigger-with-a-name-that-goes-on-for-a-while-and-then-some'],
        next: [{ step: 'person' }],
        returnsTo: { step: 'compare', note: 'something was overlooked' },
      },
      {
        id: 'person',
        title: 'Somebody of the team agrees',
        kind: 'person',
        lane: 'After the change was written down',
      },
    ],
  },
  items: [
    applied('agents', 'with-long-name'),
    applied('agents', 'qa'),
    applied('triggers', 'desk-assigned'),
    applied('triggers', 'a-trigger-with-a-name-that-goes-on-for-a-while-and-then-some'),
  ],
});

export const LongNames: Story = story(
  LONG_NAMES,
  {
    ...NO_ACTIVITY(LONG_NAMES),
    tickets: [
      ticketOf(
        1234,
        'A customer in the north of the country cannot open the page that lists the parcels of the last quarter',
        'working',
        [['check', 'qa', 'active', 12]],
        { others_hidden: true },
      ),
    ],
  },
  {
    query: { step: 'check' },
    agents: [
      agentOf('with-long-name', 'The agent that compares what was asked with what was promised'),
      agentOf('qa'),
    ],
    triggers: [
      ...DESK_TRIGGERS,
      triggerOf('a-trigger-with-a-name-that-goes-on-for-a-while-and-then-some', 'qa', {
        event_type: 'pull_request',
        match_condition: {
          action: ['labeled'],
          'label.name': ['stage:a-label-with-a-long-name-of-its-own'],
        },
      }),
    ],
  },
);

/** The triggers are off, so the page offers to turn them on. */
export const TurnedOff: Story = story(DESK, DESK_ACTIVITY(), {
  triggers: DESK_TRIGGERS.map((t) => ({ ...t, enabled: false })),
});

export const Pause: Story = {
  ...NothingChosen,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Pause' }));
    await within(document.body).findByRole('dialog');
  },
};

export const TurnOn: Story = {
  ...TurnedOff,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Turn on' }));
    await within(document.body).findByRole('dialog');
  },
};

/** The viewer may see the agents and nothing more: no triggers, no runs of others, nothing to change. */
export const ReadOnly: Story = story(
  DESK,
  { ...NO_ACTIVITY(DESK), others_hidden: true },
  { query: { step: 'build' }, routes: sessionRoutes(['agents:types:read']) },
);

export const Loading: Story = story(DESK, DESK_ACTIVITY(), {
  routes: { [`GET /api/agents/factories/${DESK.id}`]: () => new Promise(() => {}) },
});

const refuse = (status: number, message: string) => () =>
  new Response(JSON.stringify({ message }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

export const NotLoaded: Story = story(DESK, DESK_ACTIVITY(), {
  routes: {
    [`GET /api/agents/factories/${DESK.id}`]: refuse(503, 'the service did not answer'),
  },
});

export const NotFound: Story = story(DESK, DESK_ACTIVITY(), {
  routes: { [`GET /api/agents/factories/${DESK.id}`]: refuse(404, 'factory not found') },
});

/** The factory is there, and what it did cannot be read. */
export const ActivityFailed: Story = story(DESK, DESK_ACTIVITY(), {
  routes: {
    [`GET /api/agents/factories/${DESK.id}/activity`]: refuse(
      500,
      'failed to read what the agents of the import did',
    ),
  },
});

const OURS = [agentOf('helper', 'Helper'), agentOf('writer', 'Writer')].map((a) => ({
  ...a,
  source: 'api' as const,
  can_edit: true,
}));
const OUR_TRIGGERS = [
  triggerOf('question', 'helper', { source: 'api' }),
  triggerOf('any-comment', ['helper', 'writer'], { source: 'api' }),
];
const DOCS: Factory = { ...SUPPORT, id: 'factory-docs', name: 'Docs', agents: [], triggers: [] };

const ofTheConsole = (tab: string): Story =>
  story(SUPPORT, NO_ACTIVITY(SUPPORT), {
    query: { tab },
    agents: OURS,
    triggers: OUR_TRIGGERS,
    routes: { 'GET /api/agents/factories': { factories: [DESK, DOCS, SUPPORT] } },
  });

/** A factory of the console takes new agents and triggers here. */
export const ConsoleAgents: Story = ofTheConsole('agents');
export const ConsoleTriggers: Story = ofTheConsole('triggers');

/** Just made: what to do next. */
export const ConsoleEmpty: Story = story(DOCS, NO_ACTIVITY(DOCS), {
  query: { tab: 'agents' },
  agents: OURS,
  triggers: [],
});

export const DeleteFactory: Story = {
  ...ConsoleAgents,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'More actions for Support' }),
    );
    await userEvent.click(await within(document.body).findByRole('menuitem', { name: 'Delete' }));
    await within(document.body).findByRole('dialog');
  },
};

/** Who has access, and from where. */
export const People: Story = ofTheConsole('people');

export const PeopleEmpty: Story = story(SUPPORT, NO_ACTIVITY(SUPPORT), {
  query: { tab: 'people' },
  routes: {
    [`GET /api/policy/factories/${SUPPORT.id}/people`]: {
      people: [],
      wider: [],
      groups: [{ name: 'platform-admin', role: 'manager', reserved: true }],
      names: {},
    },
  },
});

export const AddPerson: Story = {
  ...People,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Add person' }));
    // Who has a role already is not offered.
    await within(document.body).findByRole('dialog');
    await within(document.body).findByRole('searchbox', { name: 'Search people' });
  },
};

/** Everybody has a role already, so nobody is left to add. */
export const AddPersonNobodyLeft: Story = {
  ...story(SUPPORT, NO_ACTIVITY(SUPPORT), {
    query: { tab: 'people' },
    routes: {
      [`GET /api/policy/factories/${SUPPORT.id}/people`]: {
        ...PEOPLE,
        people: [...PEOPLE.people, ...PEOPLE.wider],
        wider: [],
      },
    },
  }),
  play: async (context) => {
    await AddPerson.play!(context);
    await within(document.body).findByText('Everybody is in this factory already.');
  },
};

const limits = (state: FactoryLimitState, factory = SUPPORT, more: MockRoutes = {}): Story =>
  story(factory, NO_ACTIVITY(factory), {
    query: { tab: 'limits' },
    routes: { ...OFFERS, [`GET /api/agents/factories/${SUPPORT.id}/limit`]: state, ...more },
  });

/** What its agents may use and cost. One is over it, and starts no run. */
export const Limits: Story = limits(LIMIT);

/** Nothing is limited yet. */
export const LimitsOpen: Story = limits({ limit: null, month_usd: 12.4, stopped: [] });

export const LimitsReadOnly: Story = limits(LIMIT, { ...SUPPORT, rights: ['read'] });

/** A limit that some agents are over is saved once the person has seen which. */
export const LimitStopsAgents: Story = {
  ...limits({ ...LIMIT, stopped: [] }, SUPPORT, {
    [`PUT /api/agents/factories/${SUPPORT.id}/limit`]: () =>
      new Response(
        JSON.stringify({
          message: 'agents use more',
          details: { reason: 'stops_agents', agents: LIMIT.stopped },
        }),
        { status: 409, headers: { 'Content-Type': 'application/json' } },
      ),
  }),
  play: async ({ canvasElement }) => {
    const page = within(canvasElement);
    await userEvent.click(await page.findByRole('radio', { name: /None/ }));
    await userEvent.click(await page.findByRole('button', { name: 'Save limits' }));
    await within(document.body).findByRole('dialog');
  },
};

/** The same when it cannot be saved: the dialog says why. */
export const LimitNotSaved: Story = {
  ...limits({ ...LIMIT, stopped: [] }, SUPPORT, {
    [`PUT /api/agents/factories/${SUPPORT.id}/limit`]: async (req: MockRequest) => {
      const agreed = JSON.stringify(req.body ?? '').includes('stop_agents');
      return agreed
        ? refuse(503, 'the agents service did not answer')()
        : new Response(
            JSON.stringify({
              message: 'agents use more',
              details: { reason: 'stops_agents', agents: LIMIT.stopped },
            }),
            { status: 409, headers: { 'Content-Type': 'application/json' } },
          );
    },
  }),
  play: async (context) => {
    await LimitStopsAgents.play!(context);
    const dialog = within(await within(document.body).findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: /^Save and stop/ }));
    await dialog.findByText('The agents service did not answer');
  },
};

const DELIVERED: MockRoutes = {
  'GET /api/trigger-deliveries': (req: MockRequest) => {
    const ids = req.url.searchParams.getAll('trigger_id');
    const deliveries = DESK_DELIVERIES().filter((d) => ids.includes(d.trigger_id!));
    return { data: { deliveries, next_cursor: null } };
  },
};

/** What reached the triggers of the factory. */
export const Deliveries: Story = story(DESK, DESK_ACTIVITY(), {
  query: { tab: 'deliveries' },
  routes: DELIVERED,
});

/** The same for one step, as its panel opens it. */
export const DeliveriesOfStep: Story = story(DESK, DESK_ACTIVITY(), {
  query: { tab: 'deliveries', step: 'build' },
  routes: DELIVERED,
});

export const DeliveriesPhone: Story = inFrame(Deliveries, PHONE);

/** Changes that people proposed from the console and nobody merged yet. */
export const Proposals: Story = story({ ...DESK, proposals: PROPOSALS }, DESK_ACTIVITY(), {
  query: { tab: 'repository' },
});

const REPOSITORIES: MockRoutes = {
  [`GET /api/agents/factories/${SUPPORT.id}/export`]: FILES,
  'GET /api/agents/connectors': {
    data: [{ name: 'github-example-org', adapter: 'github_app' }],
  },
  'GET /api/agents/environment-suggestions': {
    repositories: ['example-org/agents', 'example-org/shop'],
  },
  'GET /api/agents/repository-import-branches': { branches: ['live', 'main'], default: 'main' },
};

const intoRepository = (factory: Factory): Story =>
  story(factory, NO_ACTIVITY(factory), { query: { tab: 'repository' }, routes: REPOSITORIES });

/** A factory of the console can go into a repository. */
export const NoRepository: Story = intoRepository(SUPPORT);

/** An empty one has nothing to download. */
export const NothingToExport: Story = intoRepository(DOCS);

/** The files could not be made, and the page says why. */
export const DownloadFailed: Story = {
  ...story(SUPPORT, NO_ACTIVITY(SUPPORT), {
    query: { tab: 'repository' },
    routes: {
      ...REPOSITORIES,
      [`GET /api/agents/factories/${SUPPORT.id}/export/archive`]: refuse(
        409,
        'nothing of this factory can be written into a repository',
      ),
    },
  }),
  play: async ({ canvasElement }) => {
    const page = within(canvasElement);
    await userEvent.click(await page.findByRole('button', { name: 'Download' }));
    await page.findByText(/^nothing of this factory/i);
  },
};

export const ExportWaiting: Story = intoRepository({ ...SUPPORT, export: EXPORT });

/** GitHub merged it, and the files cannot be read as they are now. */
export const ExportTrouble: Story = intoRepository({
  ...SUPPORT,
  export: {
    ...EXPORT,
    error:
      'the repository cannot be imported: keelgate/agents/helper.yaml: spec.model.name: must not be empty',
  },
});

export const ExportClosed: Story = intoRepository({
  ...SUPPORT,
  export: { ...EXPORT, state: 'closed' },
});

export const Export: Story = {
  ...NoRepository,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'Export to a repository' }),
    );
    const dialog = within(await within(document.body).findByRole('dialog'));
    await dialog.findByRole('option', { name: 'example-org/agents' });
    await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'example-org/agents');
    await dialog.findByText(/go into the repository/);
  },
};

/** What a builder of the factory sees: agents and switches, and nothing to manage. */
export const AsBuilder: Story = story(
  { ...SUPPORT, rights: ['read', 'run', 'triggers:switch', 'agents:delegated:write'] },
  NO_ACTIVITY(SUPPORT),
  {
    query: { tab: 'triggers' },
    agents: OURS,
    triggers: OUR_TRIGGERS.map((t) => ({ ...t, can_switch: true })),
    routes: {
      ...DELIVERED,
      ...sessionRoutes([
        `factories:${SUPPORT.id}:read`,
        `factories:${SUPPORT.id}:agents:delegated:write`,
        'triggers:agents:helper:read',
      ]),
    },
  },
);

/** The dialog of a trigger, which a builder may turn on and off and not write. */
export const AsBuilderTrigger: Story = {
  ...AsBuilder,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByText('question'));
    await within(document.body).findByRole('dialog');
  },
};
