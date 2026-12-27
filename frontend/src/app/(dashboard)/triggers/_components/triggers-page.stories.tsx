import type { Meta, StoryObj } from '@storybook/react';
import { fireEvent, userEvent, waitFor, within } from 'storybook/test';
import type { TriggerRoutingCandidate } from '@keelgate/shared/api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { catalogRoutes, deliveryRoutes } from './triggers-story-routes';
import { TriggersShell } from './triggers-shell';
import TriggersLoading from '../loading';
import {
  AGENTS,
  DELIVERIES,
  FAILED_DELIVERY,
  LONG_IDENTIFIER_TRIGGERS,
  MANY_DELIVERIES,
  MANY_TRIGGERS,
  ROUTED_TRIGGER,
  SOURCES,
  SOURCES_WITH_ALERTS,
  TENANT_STATS,
  TRIGGERS,
  modelCatalog,
  routedDelivery,
  languageDecision,
  routingCandidates,
} from './triggers-mock-data';
import type { RoutingCase } from './triggers-mock-data';

/** The Triggers page as an operator sees it, with a mock fleet and delivery history. */
const meta: Meta<typeof TriggersShell> = {
  title: 'Pages/Triggers',
  component: TriggersShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/triggers' } },
  },
  args: {
    sources: SOURCES,
    triggers: TRIGGERS,
    stats: TENANT_STATS,
    range: '24h',
    agents: AGENTS,
    initialError: null,
  },
};

export default meta;
type Story = StoryObj<typeof TriggersShell>;

// Decorators stack across meta and story, so each story installs its own frame once.
const frame = [dashboardPage(catalogRoutes)];
/** The deliveries' address, with these filters. */
const deliveriesAt = (query: Record<string, string>) => ({
  nextjs: {
    appDirectory: true,
    navigation: { pathname: '/triggers', query: { tab: 'deliveries', ...query } },
  },
});
const onDeliveries = deliveriesAt({});

/** A frame whose Deliveries tab lists these deliveries. */
const frameWith = (rows: typeof DELIVERIES) => [
  dashboardPage({ ...catalogRoutes, ...deliveryRoutes(rows) }),
];

/** A busy fleet: healthy, degraded and failing triggers of every kind, with a day of deliveries. */
export const Default: Story = { decorators: frame };

/** Opened from the GitHub Integration's page: only the triggers on its source, with a way back to all. */
export const SourceFromIntegration: Story = {
  decorators: frame,
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/triggers', query: { source: 'github-example-org' } },
    },
  },
};

/** A new workspace with nothing configured. */
export const Empty: Story = {
  decorators: frameWith([]),
  args: { sources: [], triggers: [], stats: null },
};

/** The server could not load triggers: the page says so and offers to try again, and nothing else. */
export const LoadError: Story = {
  decorators: frameWith([]),
  args: {
    sources: [],
    triggers: [],
    stats: null,
    range: '24h',
    agents: [],
    initialError: 'Failed to load triggers (503). The triggers service is not reachable.',
  },
};

/** The list limited to what needs attention, as its figure leaves the address. */
export const AttentionFilter: Story = {
  decorators: frame,
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/triggers', query: { attention: '1' } },
    },
  },
};

/** All history has no window counts, so the strip keeps the two figures that need none. */
export const AllHistory: Story = {
  decorators: frame,
  args: { range: 'all', stats: null },
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/triggers', query: { window: 'all' } },
    },
  },
};

/** Without `triggers:write`: the action and the switches say why they cannot be used. */
export const ReadOnly: Story = {
  decorators: [dashboardPage({ ...sessionRoutes(['triggers:read']), ...catalogRoutes })],
};

export const Phone: Story = {
  ...PHONE,
  decorators: frame,
  parameters: { ...meta.parameters, ...PHONE.parameters },
};

export const Tablet: Story = {
  ...TABLET,
  decorators: frame,
  parameters: { ...meta.parameters, ...TABLET.parameters },
};

/** Thirty-odd triggers and sixty deliveries, to check pagination and density. */
export const ManyTriggers: Story = {
  decorators: frameWith(MANY_DELIVERIES),
  args: { triggers: MANY_TRIGGERS },
};

/** Names, sources, agents and cron expressions far longer than their columns: all truncate. */
export const LongIdentifiers: Story = {
  decorators: frame,
  args: { triggers: [...LONG_IDENTIFIER_TRIGGERS, ...TRIGGERS.slice(0, 3)] },
};

/** The route's loading skeleton, shown while the server fetches triggers and stats. */
export const Loading: Story = {
  decorators: frame,
  render: () => <TriggersLoading />,
};

/** The Deliveries tab, where the feed of arrivals and outcomes lives. */
export const DeliveriesTab: Story = {
  decorators: frame,
  parameters: onDeliveries,
};

/** The Deliveries tab narrowed to the deliveries whose sender was matched to the viewer. */
export const DeliveriesFromMe: Story = {
  decorators: frame,
  parameters: deliveriesAt({ person: 'me' }),
};

/** Another period with the filters still on: the address holds the status, as it does the period. */
export const DeliveriesFailedInSevenDays: Story = {
  decorators: frame,
  args: { range: '7d' },
  parameters: deliveriesAt({ window: '7d', status: 'failed' }),
};

/** A shared link to a person with no delivery in the period: the filter says it is on, unnamed. */
export const DeliveriesFromAnUnnamedPerson: Story = {
  decorators: frame,
  parameters: deliveriesAt({ person: 'usr_0a91c3' }),
};

/** Another period with the kind still chosen, from the address. */
export const KindInSevenDays: Story = {
  decorators: frame,
  args: { range: '7d' },
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/triggers', query: { window: '7d', kind: 'chat' } },
    },
  },
};

/** A delivery from a person, open in the detail modal: the From fact names them. */
export const DeliveryDetailFromPerson: Story = {
  decorators: frame,
  parameters: onDeliveries,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const row = (await canvas.findAllByText('Maya Chen'))[0];
    if (row === undefined) throw new Error('no delivery from Maya Chen');
    await userEvent.click(row);
  },
};

/** A failed delivery open in the detail modal, with its wrapped error chain. */
export const DeliveryDetailOpen: Story = {
  decorators: frame,
  parameters: onDeliveries,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const rows = await canvas.findAllByText(/failed to start run/i);
    const row = rows[0];
    if (row === undefined) throw new Error(`no row for ${FAILED_DELIVERY.id}`);
    await userEvent.click(row);
  },
};

/** A dispatched delivery in the detail modal: payload and the run it started, no error. */
export const DeliveryDetailDispatched: Story = {
  decorators: frame,
  parameters: onDeliveries,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const row = (await canvas.findAllByText('dispatched'))[0];
    if (row === undefined) throw new Error('no dispatched delivery row');
    await userEvent.click(row);
  },
};

/** The page's frame, with `fire` answering Run now. What it queues shows as a delivery. */
const fireFrame = (fire: (queue: () => void) => Response) => {
  const rows = [...DELIVERIES];
  const queue = () => {
    rows.unshift({
      ...FAILED_DELIVERY,
      id: 'dlv_queued',
      kind: 'manual',
      eventType: '',
      status: 'verified',
      error: null,
      triggerId: 'trg_0b73e9c6',
      triggerName: 'rerun-flaky-tests',
      receivedAt: new Date().toISOString(),
      runs: [],
    });
  };
  return [
    dashboardPage({
      ...catalogRoutes,
      ...deliveryRoutes(rows),
      'POST /api/triggers/:id/fire': () => fire(queue),
    }),
  ];
};

/** Opens a manual trigger, fills in its form and runs it. */
const runNow: NonNullable<Story['play']> = async ({ canvasElement }) => {
  await userEvent.click(await within(canvasElement).findByText('rerun-flaky-tests'));
  const body = within(document.body);
  await userEvent.click(await body.findByRole('button', { name: 'Run now' }));
  // A change event: typed keys do not reach React's state on a field in a dialog.
  fireEvent.change(await body.findByLabelText(/Test pattern/), { target: { value: 'TestLogin' } });
  await userEvent.click(body.getByRole('button', { name: 'Run agent' }));
};

/** After Run now: the dialog says that the run is queued, and lists its delivery. */
export const ManualRunQueued: Story = {
  decorators: fireFrame((queue) => {
    queue();
    return new Response(JSON.stringify({ data: { delivery_id: 'dlv_queued' } }), { status: 202 });
  }),
  play: runNow,
};

/** A refused run: the form said why, and so does the dialog once the form is closed. */
export const ManualRunRefused: Story = {
  decorators: fireFrame(
    () => new Response(JSON.stringify({ message: 'The queue is full.' }), { status: 429 }),
  ),
  play: async (context) => {
    await runNow(context);
    const body = within(document.body);
    await body.findByText('The queue is full.');
    await userEvent.click(body.getByRole('button', { name: 'Cancel' }));
  },
};

/** Turned off with an edit not saved yet: the dialog stays, and so does the edit. */
export const TurnedOffWhileEditing: Story = {
  decorators: [
    dashboardPage({ ...catalogRoutes, 'PATCH /api/triggers/:id': { data: TRIGGERS[0] } }),
  ],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    // A phone's list shows ten triggers at a time, so the one to open is searched for.
    await userEvent.click(await canvas.findByPlaceholderText(/^Search triggers/));
    await userEvent.paste('review-opened-prs');
    await userEvent.click(await canvas.findByText('review-opened-prs'));
    const body = within(document.body);
    await userEvent.click(await body.findByRole('tab', { name: 'Configuration' }));
    // A change event: typed keys do not reach React's state on a field in a dialog.
    fireEvent.change(await body.findByLabelText(/Trigger name/), {
      target: { value: 'review-every-pr' },
    });
    await userEvent.click(body.getByRole('switch', { name: 'Disable review-opened-prs' }));
  },
};

/** The new-trigger wizard on its first step, choosing what starts the run. */
export const WizardOpen: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openWizard(canvasElement);
  },
};

/** A platform event that sends a message to Slack, on the step where the target is chosen. */
export const WizardMessage: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Platform event/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'tell-when-a-run-fails');
    await userEvent.click(await body.findByRole('button', { name: 'Event type' }));
    const options = await body.findAllByText(/agents\.run\.failed/);
    await userEvent.click(options[options.length - 1]!);
    await userEvent.click(
      await body.findByRole('switch', { name: 'Send a message instead of starting a run' }),
    );
    await next(body);
    await userEvent.selectOptions(
      await body.findByLabelText(/Slack integration/),
      await body.findByRole('option', { name: /slack/i }),
    );
    fireEvent.change(await body.findByLabelText(/Channel id/), { target: { value: 'C0123ABCD' } });
  },
};

/** A manual trigger with a choice among its inputs, which names what can be chosen. */
export const WizardManualChoice: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /^Manual/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'deploy');
    await userEvent.type(await body.findByLabelText('Field 1 label'), 'Environment');
    await userEvent.click(await body.findByRole('button', { name: 'Choice' }));
    await userEvent.type(await body.findByLabelText(/Choices/), 'staging{enter}production');
  },
};

/** A schedule trigger taken through every step to the review screen. */
export const WizardReview: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Schedule/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'daily-standup-digest');
    await userEvent.type(
      await body.findByLabelText('Prompt'),
      'Summarise yesterday’s merged pull requests and post a digest.',
    );
    const next = async () => {
      const button = await body.findByRole('button', { name: /Continue/ });
      await waitFor(() => {
        if ((button as HTMLButtonElement).disabled) throw new Error('Continue is disabled');
      });
      await userEvent.click(button);
    };
    await next();
    await userEvent.click(await body.findByRole('radio', { name: 'Code Reviewer' }));
    await next();
    await next();
  },
};

/** The webhook kind's first step, where the source, event type and filters are chosen. */
export const WizardWebhook: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
  },
};

/** Back from Review with a step left half done: no mark leads past it, and the footer says why. */
export const WizardStepAtFault: Story = {
  decorators: frame,
  play: async (context) => {
    await WizardReview.play?.(context);
    const body = within(document.body);
    for (let i = 0; i < 3; i++)
      await userEvent.click(await body.findByRole('button', { name: /Back/ }));
    await userEvent.clear(await body.findByLabelText(/Trigger name/));
    await body.findByText('Give the trigger a name.');
  },
};

/** An existing source chosen on the webhook step, with Delete source under it. */
export const WizardDeleteSource: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /issue-tracker/ }));
  },
};

/** A new generic webhook source, verified by HMAC with a secret the sender issued. */
export const WizardGenericSource: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByText('New source'));
    await userEvent.click(await body.findByText('Generic webhook'));
    await userEvent.click(await body.findByText('HMAC-SHA256'));
    await userEvent.type(await body.findByLabelText(/Signature header/), 'X-Signature');
    await userEvent.click(await body.findByText("Paste the sender's secret"));
  },
};

/** Opens the settings of a new generic source with one verification method chosen. */
async function openGenericMethod(canvasElement: HTMLElement, method: RegExp) {
  await openKind(canvasElement, /Webhook/);
  const body = within(document.body);
  await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
  await userEvent.click(await body.findByRole('radio', { name: /Generic webhook/ }));
  await userEvent.click(await body.findByRole('radio', { name: method }));
  return body;
}

/** Alert tools listed apart from the other sources, for a trigger on one that exists. */
export const WizardAlertSources: Story = {
  decorators: frame,
  args: { sources: SOURCES_WITH_ALERTS },
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /datadog-prod/ }));
  },
};

/** A new source for a monitoring tool that sends the alert document itself. */
export const WizardAlertWebhook: Story = {
  decorators: frame,
  args: { sources: SOURCES_WITH_ALERTS },
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
    await userEvent.click(await body.findByRole('radio', { name: /Alert webhook/ }));
    await userEvent.click(await body.findByRole('radio', { name: /Bearer token/ }));
  },
};

/** A new source for a tool that has a template: its setup is known, so nothing is asked. */
export const WizardTemplate: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
    await userEvent.click(await body.findByRole('radio', { name: 'Datadog' }));
  },
};

/** Goes through the wizard with the Datadog template to the page after the trigger is created. */
async function createFromTemplate(canvasElement: HTMLElement, tool = 'Datadog') {
  await openKind(canvasElement, /Webhook/);
  const body = within(document.body);
  await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
  await userEvent.click(await body.findByRole('radio', { name: tool }));
  const next = async (name: RegExp) => {
    const button = await body.findByRole('button', { name });
    await waitFor(() => {
      if ((button as HTMLButtonElement).disabled) throw new Error(`${button.textContent} is off`);
    });
    await userEvent.click(button);
  };
  await next(/Continue/);
  await userEvent.click(await body.findByRole('radio', { name: 'Code Reviewer' }));
  await next(/Continue/);
  await next(/Continue/);
  await next(/Create trigger/);
  await body.findByText(`Now connect ${tool}`);
}

/** What to paste into the tool, with the address and the secret filled in, waiting for its first delivery. */
export const WizardTemplateSetup: Story = {
  decorators: frame,
  play: ({ canvasElement }) => createFromTemplate(canvasElement),
};

/** A tool that makes its own secret, which is pasted into the page. */
export const WizardTemplateToolSecret: Story = {
  decorators: frame,
  play: ({ canvasElement }) => createFromTemplate(canvasElement, 'PagerDuty'),
};

/** A tool that imports a file. */
export const WizardTemplateFile: Story = {
  decorators: frame,
  play: ({ canvasElement }) => createFromTemplate(canvasElement, 'Zabbix'),
};

/** A tool with more than one trigger to start from. */
export const WizardTemplateTriggers: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
    await userEvent.click(await body.findByRole('radio', { name: 'Sentry issues' }));
  },
};

/** The same page once the tool sent with a wrong secret. */
export const WizardTemplateRefused: Story = {
  decorators: [
    dashboardPage({
      ...catalogRoutes,
      'GET /api/trigger-sources/:id': {
        data: {
          id: 'src_created01',
          accepted_count: 0,
          rejection_count: 2,
          last_rejection_reason: 'invalid signature',
        },
      },
    }),
  ],
  play: ({ canvasElement }) => createFromTemplate(canvasElement),
};

/** A sender that signs a timestamp with the body, as Grafana does. */
export const WizardGenericSourceTimestamp: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    const body = await openGenericMethod(canvasElement, /HMAC-SHA256/);
    await userEvent.type(
      await body.findByLabelText(/Signature header/),
      'X-Grafana-Alerting-Signature',
    );
    await userEvent.click(
      within(await body.findByRole('group', { name: 'Signed timestamp' })).getByRole('button', {
        name: 'In a header',
      }),
    );
    await userEvent.type(await body.findByLabelText(/Timestamp header/), 'X-Grafana-Timestamp');
  },
};

/** A sender that logs in with a user name and a password, as Azure DevOps does. */
export const WizardGenericSourceBasic: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    const body = await openGenericMethod(canvasElement, /Basic auth/);
    await userEvent.type(await body.findByLabelText(/User name/), 'azure-devops');
  },
};

/** A sender that puts a token in a header of its own. */
export const WizardGenericSourceToken: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    const body = await openGenericMethod(canvasElement, /Bearer token/);
    await userEvent.type(await body.findByLabelText(/Token header/), 'X-Api-Key');
  },
};

/** A new generic webhook source whose events are named by a field of the body, so a late retry is a repeat. */
export const WizardGenericSourceEventId: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    // By role: "Generic webhook" is also the description of two sources in the list above.
    await userEvent.click(await body.findByRole('radio', { name: /New source/ }));
    await userEvent.click(await body.findByRole('radio', { name: /Generic webhook/ }));
    await userEvent.click(await body.findByRole('radio', { name: /Bearer token/ }));
    await userEvent.click(
      within(await body.findByRole('group', { name: 'Event id location' })).getByRole('button', {
        name: 'Payload field',
      }),
    );
    await userEvent.type(await body.findByLabelText('Event id field'), 'event.id');
  },
};

/** A new generic webhook source with its optional attribution open and one link set. */
export const WizardGenericSourceAttribution: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByText('New source'));
    await userEvent.click(await body.findByText('Generic webhook'));
    await userEvent.click(await body.findByText('Bearer token'));
    await userEvent.click(await body.findByRole('button', { name: /Attribution/ }));
    await userEvent.click(await body.findByRole('button', { name: 'Add link' }));
    await userEvent.type(await body.findByLabelText('Link 1 label'), 'Issue #{{{{ data.number }}');
    await userEvent.type(
      await body.findByLabelText('Link 1 URL'),
      'https://tracker.example.com/issues/{{{{ data.id }}',
    );
  },
};

// ── Let keelgate choose ──────────────────────────────────────────────────────────

/** The page with the routing step's answers swapped in. */
function routingFrame(routes: MockRoutes = {}) {
  return [dashboardPage({ ...catalogRoutes, ...routes })];
}

const withCandidates = (candidates: TriggerRoutingCandidate[]) => ({
  'GET /api/triggers/routing/candidates': { data: candidates },
});

/** Takes a webhook trigger through its first step to Target. */
async function openTargetStep(canvasElement: HTMLElement) {
  await openKind(canvasElement, /Webhook/);
  const body = within(document.body);
  await userEvent.type(await body.findByLabelText(/Trigger name/), 'route-github-work');
  await userEvent.click(await body.findByRole('button', { name: 'Event type' }));
  const options = await body.findAllByText('issue_comment');
  const option = options[options.length - 1];
  if (option === undefined) throw new Error('no issue_comment event');
  await userEvent.click(option);
  await userEvent.type(
    await body.findByLabelText('Prompt'),
    'Handle this comment on {{{{ issue.html_url }}.',
  );
  await next(body);
  return body;
}

async function next(body: ReturnType<typeof within>) {
  const button = await body.findByRole('button', { name: /Continue/ });
  await waitFor(() => {
    if ((button as HTMLButtonElement).disabled) throw new Error('Continue is disabled');
  });
  await userEvent.click(button);
}

/** Switches the Target step to Let keelgate choose and picks the named candidates and a model. */
async function chooseKeelgate(
  body: ReturnType<typeof within>,
  candidates: string[],
  {
    model = 'Liquid d1',
    fallback = candidates[0],
  }: { model?: string | null; fallback?: string } = {},
) {
  await userEvent.click(await body.findByRole('radio', { name: /A decision model chooses/ }));
  for (const name of candidates) {
    await userEvent.click(await body.findByRole('checkbox', { name }));
  }
  if (model !== null) await userEvent.click(await body.findByRole('radio', { name: model }));
  if (fallback !== undefined && candidates.length > 0) {
    await userEvent.selectOptions(await body.findByLabelText('Fallback agent'), fallback);
  }
}

/** Brings the candidate list back into view after the settings below it took focus. */
async function showCandidates(body: ReturnType<typeof within>) {
  (await body.findByText('Candidate agents')).scrollIntoView({ block: 'start' });
}

/** Route to one agent: the step as it was, under the new mode choice. */
export const WizardTargetOneAgent: Story = {
  decorators: routingFrame(),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await userEvent.click(await body.findByRole('radio', { name: 'Code Reviewer' }));
  },
};

/** Let keelgate choose between three candidates with a decision model picked. */
export const WizardKeelgateChooses: Story = {
  decorators: routingFrame(),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, ['Code Reviewer', 'Coder', 'Security Reviewer']);
    await userEvent.type(
      await body.findByLabelText('Join key'),
      '{{{{ repository.full_name }}#{{{{ issue.number }}',
    );
  },
};

/** Twelve runnable candidates: the list searches and pages, the count tracks the selection. */
export const WizardManyCandidates: Story = {
  decorators: routingFrame(withCandidates(routingCandidates(12))),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, ['Code Reviewer', 'Coder', 'Security Reviewer', 'Docs Writer']);
    await showCandidates(body);
  },
};

/** A candidate with no description, and one too short to route on. */
export const WizardMissingDescription: Story = {
  decorators: routingFrame(withCandidates(routingCandidates(5, { coder: '' }))),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, ['Code Reviewer', 'Coder', 'Docs Writer']);
    await showCandidates(body);
  },
};

/** Nothing picked yet: Continue stays disabled until two agents are chosen. */
export const WizardEmptySelection: Story = {
  decorators: routingFrame(),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, [], { model: null });
    await showCandidates(body);
  },
};

/** The catalog has no decision model, so this mode cannot be completed. */
export const WizardNoDecisionModels: Story = {
  decorators: routingFrame({ 'GET /api/models': { data: modelCatalog(false) } }),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await userEvent.click(await body.findByRole('radio', { name: /A decision model chooses/ }));
  },
};

/** A language model chooses, and may start more than one agent. */
export const WizardLanguageModelChooses: Story = {
  decorators: routingFrame(),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await userEvent.click(await body.findByRole('radio', { name: /A language model chooses/ }));
    await userEvent.click((await body.findAllByRole('radio', { name: /gpt|claude/i }))[0]!);
    for (const name of ['Code Reviewer', 'Coder', 'Security Reviewer']) {
      await userEvent.click(await body.findByRole('checkbox', { name }));
    }
    await userEvent.click(await body.findByRole('switch', { name: /more than one agent/ }));
  },
};

/** Try it: the router's answer for a typed message, with nothing started. */
export const WizardTryRouter: Story = {
  decorators: routingFrame({
    'POST /api/triggers/routing/preview': { data: languageDecision(true) },
  }),
  play: async (context) => {
    await WizardLanguageModelChooses.play?.(context);
    const body = within(document.body);
    await userEvent.type(
      await body.findByLabelText('Message'),
      'Please review the change to the sign-in page.',
    );
    await userEvent.click(await body.findByRole('button', { name: 'Try it' }));
    (await body.findByText('What the router would do')).scrollIntoView({ block: 'start' });
  },
};

/** A model search that matches nothing in the decision catalog. */
export const WizardModelSearchNoMatch: Story = {
  decorators: routingFrame(),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, ['Code Reviewer', 'Coder'], { model: null });
    const input = await body.findByPlaceholderText('Search decision models');
    await userEvent.type(input, 'gpt');
    input.scrollIntoView({ block: 'center' });
  },
};

/** Takes a mention trigger to Let keelgate choose and types the join key. */
function chatRoutingStory(joinKey: string): Story {
  return {
    decorators: routingFrame(),
    play: async ({ canvasElement }) => {
      await openKind(canvasElement, /Chat command/);
      const body = within(document.body);
      await userEvent.type(await body.findByLabelText(/Trigger name/), 'answer-platform-questions');
      await userEvent.click(await body.findByRole('radio', { name: /Mention/ }));
      await userEvent.type(
        await body.findByLabelText('Prompt'),
        'Answer {{{{ text }} in the thread and link anything you cite.',
      );
      await next(body);
      await chooseKeelgate(body, ['Code Reviewer', 'Coder', 'Security Reviewer']);
      const input = await body.findByLabelText('Join key');
      await userEvent.type(input, joinKey);
      input.scrollIntoView({ block: 'center' });
    },
  };
}

/** A chat command where keelgate chooses: the join key keeps a Slack thread on one run. */
export const WizardChatKeelgateChooses = chatRoutingStory(
  '{{{{ conversation.id }}:{{{{ thread.id }}',
);

/** A join key naming a Slack field instead of a chat field: Continue stays disabled. */
export const WizardChatJoinKeyNotAField = chatRoutingStory('{{{{ event.thread_ts }}');

/** Create refused because the caller lacks the decision model's scope: the wizard names it. */
export const WizardMissingScopes: Story = {
  decorators: routingFrame({
    'POST /api/triggers': () =>
      new Response(
        JSON.stringify({
          code: 'forbidden',
          message: 'caller does not hold the scopes this routed trigger would be granted',
          details: { missing_scopes: ['inference:liquid:d1:use'] },
        }),
        { status: 403, headers: { 'Content-Type': 'application/json' } },
      ),
  }),
  play: async ({ canvasElement }) => {
    const body = await openTargetStep(canvasElement);
    await chooseKeelgate(body, ['Code Reviewer', 'Security Reviewer']);
    await next(body);
    await next(body);
    await userEvent.click(await body.findByRole('button', { name: 'Create trigger' }));
    (await body.findByText(/Missing: inference:liquid:d1:use/)).scrollIntoView({
      block: 'center',
    });
  },
};

/** The delivery panel for one routing outcome, opened from the Deliveries tab. */
function deliveryStory(c: RoutingCase): Story {
  return {
    decorators: frameWith([routedDelivery(c), ...DELIVERIES]),
    parameters: onDeliveries,
    args: { triggers: [ROUTED_TRIGGER, ...TRIGGERS] },
    play: async ({ canvasElement }) => {
      const canvas = within(canvasElement);
      const rows = await canvas.findAllByText('route-github-work');
      const row = rows[0];
      if (row === undefined) throw new Error('no routed delivery');
      await userEvent.click(row);
    },
  };
}

/** keelgate was sure: a new run of the chosen agent. */
export const DeliveryConfidentNewRun = deliveryStory('confident');

/** The join key matched an open run, so no model call was made. */
export const DeliveryJoinedByKey = deliveryStory('joined-by-key');

/** Below the confidence bar: the fallback agent took it. */
export const DeliveryLowConfidenceFallback = deliveryStory('fallback');

/** Below the confidence bar with no fallback: nothing ran. */
export const DeliveryLowConfidenceNoRun = deliveryStory('no-run');

/** A language model started two agents for one delivery. */
export const DeliveryLanguageModelSeveral = deliveryStory('several');

/** The decision model did not answer: the fallback agent took it. */
export const DeliveryModelFailed = deliveryStory('model-failed');

/** Opens the wizard once the session's scopes have loaded and enabled the button. */
async function openWizard(canvasElement: HTMLElement) {
  // Disabled until the session's scopes load, which renders a new button.
  const button = await waitFor(() => {
    const b = within(canvasElement).getByRole('button', { name: /New trigger/ });
    if ((b as HTMLButtonElement).disabled) throw new Error('New trigger is disabled');
    return b;
  });
  await userEvent.click(button);
}

/** Opens the wizard and picks a kind from the first phase. */
async function openKind(canvasElement: HTMLElement, kind: RegExp) {
  await openWizard(canvasElement);
  await userEvent.click(await within(document.body).findByRole('radio', { name: kind }));
}

/** The chat command source step: the Slack source its Integration projects, and no new source. */
export const WizardChatCommand: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Chat command/);
  },
};

/** The chat command source step with no chat source: it links to the Integrations page. */
export const WizardChatCommandNoSource: Story = {
  decorators: frame,
  args: { sources: SOURCES.filter((s) => s.provider !== 'slack') },
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Chat command/);
    await within(document.body).findByText(/Add a Slack integration to use chat commands\./);
  },
};

/** A chat command on the existing Slack source: the mention event, a channel filter and two specific senders. */
export const WizardChatEvent: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Chat command/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'answer-platform-questions');
    await userEvent.click(await body.findByRole('radio', { name: /Mention/ }));
    await userEvent.click(await body.findByRole('button', { name: /Add filter/ }));
    await userEvent.click(await body.findByRole('button', { name: 'Filter 1 field' }));
    await userEvent.click(await body.findByText('conversation.id'));
    await userEvent.type(await body.findByLabelText('Filter 1 values'), 'C04PLATFORM | C07ONCALL');
    await userEvent.click(await body.findByRole('radio', { name: /Specific senders/ }));
    await userEvent.type(await body.findByLabelText('Allowed senders'), 'U012AB3CD, U045EF6GH');
    (await body.findByText('Senders')).scrollIntoView({ block: 'center' });
  },
};

/** The done step for a chat command on the existing Slack source. */
export const WizardChatDone: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Chat command/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'answer-platform-questions');
    await userEvent.click(await body.findByRole('radio', { name: /Mention/ }));
    await userEvent.type(
      await body.findByLabelText('Prompt'),
      'Answer the question in the thread and link anything you cite.',
    );
    await next(body);
    await userEvent.click(await body.findByRole('radio', { name: 'Triage Bot' }));
    await next(body);
    await next(body);
    await userEvent.click(await body.findByRole('button', { name: /Create trigger/ }));
    await body.findByText('Trigger created');
  },
};

/** The webhook source step: the GitHub integration's source is named, with a link to its integration. */
export const WizardWebhookIntegrationSource: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /github-example-org/ }));
    await body.findByRole('link', { name: /^Open .*example-org$/ });
  },
};

/** The done step for a webhook trigger on the GitHub Integration's source: nothing to set up. */
export const WizardWebhookIntegrationDone: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.type(await body.findByLabelText(/Trigger name/), 'review-pull-requests');
    await userEvent.click(await body.findByRole('radio', { name: /github-example-org/ }));
    await userEvent.click(await body.findByRole('button', { name: 'Event type' }));
    const options = await body.findAllByText('issue_comment');
    const option = options[options.length - 1];
    if (option === undefined) throw new Error('no issue_comment event');
    await userEvent.click(option);
    await userEvent.type(await body.findByLabelText('Prompt'), 'Answer the comment.');
    await next(body);
    await userEvent.click(await body.findByRole('radio', { name: 'Triage Bot' }));
    await next(body);
    await next(body);
    await userEvent.click(await body.findByRole('button', { name: /Create trigger/ }));
    await body.findByText('Trigger created');
  },
};

/** The webhook kind on a GitHub source: choosing Specific senders shows role cards read from the labels GitHub declares. */
export const WizardWebhookSenders: Story = {
  decorators: frame,
  play: async ({ canvasElement }) => {
    await openKind(canvasElement, /Webhook/);
    const body = within(document.body);
    await userEvent.click(await body.findByRole('radio', { name: /Specific senders/ }));
    await body.findByText('Owns the repository');
    (await body.findByText('Senders')).scrollIntoView({ block: 'center' });
  },
};
