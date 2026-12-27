import type { Meta, StoryObj } from '@storybook/react';
import { fireEvent, userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { DESK, applied } from '../../factories/_components/factories-mock-data';
import { TriggersShell } from './triggers-shell';
import { catalogRoutes, deliveryRoutes } from './triggers-story-routes';
import {
  AGENTS,
  PERMUTATION_DELIVERIES,
  PERMUTATION_TRIGGERS,
  ALERT_AGENT,
  SOURCES,
  SOURCES_WITH_ALERTS,
} from './triggers-mock-data';

/**
 * One story per layout the trigger detail modal takes.
 *
 * The modal changes shape along three axes (see the permutations in
 * `triggers-mock-data.ts`): the trigger's kind, whether it runs one agent or
 * lets keelgate choose, and a state such as auto-paused or managed in git. Each
 * story is named `<Trigger><Tab>[<Section>]`, where the trigger is the fixture
 * it opens (`WebhookAgent` opens `webhook-agent`). Overview stories cover every
 * fixture, with its target and delivery history; Configuration stories cover the
 * sections where the fixtures differ, the Danger zone last.
 */
const meta: Meta<typeof TriggersShell> = {
  title: 'Pages/Triggers/Detail modal',
  component: TriggersShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/triggers' } },
  },
  args: {
    sources: SOURCES,
    triggers: PERMUTATION_TRIGGERS,
    stats: null,
    range: '24h',
    agents: AGENTS,
    initialError: null,
  },
  decorators: [dashboardPage({ ...catalogRoutes, ...deliveryRoutes(PERMUTATION_DELIVERIES) })],
};

export default meta;
type Story = StoryObj<typeof TriggersShell>;

const body = () => within(document.body);

type Tab = 'Overview' | 'Configuration';

/** Opens the named trigger's modal, then optionally a tab and a Configuration section. */
function openTrigger(name: string, tab?: Tab, section?: string): Story['play'] {
  return async ({ canvasElement }) => {
    const page = within(canvasElement);
    // There are more triggers than a page of the list holds, so the named one is searched for.
    await userEvent.click(await page.findByPlaceholderText(/^Search triggers/));
    await userEvent.paste(name);
    await userEvent.click(await page.findByText(name));
    if (tab !== undefined) await userEvent.click(await body().findByRole('tab', { name: tab }));
    if (section !== undefined) {
      // Below lg the section rail folds into a select, so the same story works at every width.
      const folded = body().queryByRole('combobox', { name: 'Configuration sections' });
      if (folded !== null) {
        const option = within(folded)
          .getAllByRole('option')
          .find((o) => new RegExp(`^${section}`).test(o.textContent ?? ''));
        if (option === undefined) throw new Error(`no configuration section ${section}`);
        await userEvent.selectOptions(folded, option);
      } else {
        await userEvent.click(
          await body().findByRole('button', { name: new RegExp(`^${section}`) }),
        );
      }
    }
  };
}

// ── Overview: the layout follows the kind, with the state laid over it ──────

/** A webhook trigger: the endpoint to paste into the provider, its target and its deliveries. */
export const WebhookAgentOverview: Story = { play: openTrigger('webhook-agent') };

/** A chat command: the same, labelled as the request URL. */
export const ChatAgentOverview: Story = { play: openTrigger('chat-agent') };

/** keelgate chooses between candidates, so the Target shows the routing instead of one agent. */
export const WebhookRoutedOverview: Story = { play: openTrigger('webhook-routed') };

/** A routed chat command joins a Slack thread to its open run by key. */
export const ChatRoutedOverview: Story = { play: openTrigger('chat-routed') };

/** It sends a message: where to, and what went out, was left out or failed. */
export const WebhookMessageOverview: Story = { play: openTrigger('webhook-message') };

/** The Slack integration and the channel of a message. */
export const WebhookMessageConfigurationTarget: Story = {
  play: openTrigger('webhook-message', 'Configuration', 'Target'),
};

/** A web address: only its host is known, and a new one gets a new signing key, shown once. */
export const EventMessageConfigurationTarget: Story = {
  play: async (context) => {
    await openTrigger('event-message', 'Configuration', 'Target')?.(context);
    fireEvent.change(await body().findByLabelText(/Address/), {
      target: { value: 'https://hooks.example.com/services/new' },
    });
    await userEvent.click(await body().findByRole('button', { name: 'Save target' }));
    await body().findByText(/It is shown once/);
  },
};

/** A scheduled trigger has no endpoint and no secret, only the stats. */
export const ScheduledAgentOverview: Story = { play: openTrigger('scheduled-agent') };

/** A schedule with a command first: a check without work names no run, a failed one leads to its run. */
export const ScheduledCommandOverview: Story = { play: openTrigger('scheduled-command') };

/** The command that runs before the agent, and its time limit. */
export const ScheduledCommandConfigurationSchedule: Story = {
  play: async (context) => {
    await openTrigger('scheduled-command', 'Configuration', 'Schedule')?.(context);
    (await body().findByLabelText('Run this command first')).scrollIntoView({ block: 'center' });
  },
};

/** A manual trigger shows the form it publishes and the way to run it. */
export const ManualAgentOverview: Story = { play: openTrigger('manual-agent') };

/** The platform disabled the trigger after repeated failures, and says so. */
export const ScheduledAgentAutoPausedOverview: Story = {
  play: openTrigger('scheduled-agent-auto-paused'),
};

/** The source was deleted: no endpoint, and the trigger can only be turned off or deleted. */
export const WebhookAgentSourceDeletedOverview: Story = {
  play: openTrigger('webhook-agent-source-deleted'),
};

/** Declared in the configuration repository: read-only, under the managed-in-git notice. */
export const WebhookAgentManagedInGitOverview: Story = {
  play: openTrigger('webhook-agent-managed-in-git'),
};

// ── Configuration: the sections follow the wizard's steps ───────────────────

/** Name is editable; the source is fixed at creation and labelled Read-only. */
export const WebhookAgentConfigurationTrigger: Story = {
  play: openTrigger('webhook-agent', 'Configuration', 'Trigger'),
};

/** The event, and the filters that narrow which of its deliveries start a run. */
export const WebhookAgentConfigurationEventFilters: Story = {
  play: openTrigger('webhook-agent', 'Configuration', 'Event filters'),
};

/** No filters: every delivery of the event starts a run. */
export const WebhookAgentUnfilteredConfigurationEventFilters: Story = {
  play: openTrigger('webhook-agent-unfiltered', 'Configuration', 'Event filters'),
};

/**
 * Everything the Senders step can show: the help line that mentions roles, the allowed-senders
 * field and its hint, a card per role the provider reports (two ticked, one not), and, once a
 * role is changed, the unsaved-changes marks and the Save and Discard row.
 */
export const WebhookAgentConfigurationSenders: Story = {
  play: async (context) => {
    await openTrigger('webhook-agent', 'Configuration', 'Senders')?.(context);
    await userEvent.click(await body().findByRole('checkbox', { name: 'Collaborator' }));
  },
};

/** A chat command on Slack: sender ids only, since Slack reports no roles. */
export const ChatAgentConfigurationSenders: Story = {
  play: openTrigger('chat-agent', 'Configuration', 'Senders'),
};

/** One agent, with the two routers beside it. */
export const WebhookAgentConfigurationTarget: Story = {
  play: openTrigger('webhook-agent', 'Configuration', 'Target'),
};

/** Switched to a language model: its model and candidates to pick, and what is still missing. */
export const WebhookAgentConfigurationTargetLanguageModel: Story = {
  play: async (ctx) => {
    await openTrigger('webhook-agent', 'Configuration', 'Target')?.(ctx);
    await userEvent.click(await body().findByRole('radio', { name: 'A language model chooses' }));
  },
};

/** A stored router with its candidates, fallback and join key. */
export const WebhookRoutedConfigurationTarget: Story = {
  play: openTrigger('webhook-routed', 'Configuration', 'Target'),
};

/** Managed in git: what the trigger starts, with nothing to change. */
export const WebhookAgentManagedInGitConfigurationTarget: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Target'),
};

/** Capacity, overflow, timeout, coalescing and safety, saved together. */
export const WebhookAgentConfigurationDelivery: Story = {
  play: openTrigger('webhook-agent', 'Configuration', 'Delivery'),
};

/** A trigger on firing alerts chooses what happens when the alert is over. */
export const AlertAgentConfigurationDelivery: Story = {
  args: { sources: SOURCES_WITH_ALERTS, triggers: [...PERMUTATION_TRIGGERS, ALERT_AGENT] },
  play: async (ctx) => {
    await openTrigger('alert-agent', 'Configuration', 'Delivery')?.(ctx);
    (await body().findByText('Follow each alert to its end')).scrollIntoView({ block: 'center' });
  },
};

/** The second run after the platform cut one off, turned on and not saved yet. */
export const WebhookAgentConfigurationRunAgain: Story = {
  play: async (ctx) => {
    await openTrigger('webhook-agent', 'Configuration', 'Delivery')?.(ctx);
    const option = await body().findByRole('switch', { name: /^Run again once/ });
    await userEvent.click(option);
    option.scrollIntoView({ block: 'center' });
  },
};

/** A delivery whose first run the platform cut off links both of its runs. */
export const ScheduledAgentRunAgainDelivery: Story = {
  play: async (ctx) => {
    await openTrigger('scheduled-agent')?.(ctx);
    // The deliveries are cards on a phone and a table elsewhere. A click on the event opens either.
    const events = await within(await body().findByRole('dialog')).findAllByText('scheduled');
    await userEvent.click(events[0]!);
    (await body().findByText('run_4a1c77e0b2')).scrollIntoView({ block: 'center' });
  },
};

/** Choosing Refuse on a webhook: the unsaved-changes dot on the rail, the refuse summary, no queue fields. */
export const WebhookAgentConfigurationDeliveryRefuse: Story = {
  play: async (ctx) => {
    await openTrigger('webhook-agent', 'Configuration', 'Delivery')?.(ctx);
    await userEvent.click(await body().findByRole('radio', { name: 'Refuse' }));
  },
};

/** Out-of-range values: the message under each field, the summary withheld, the count beside Save. */
export const WebhookAgentConfigurationDeliveryInvalid: Story = {
  play: async (ctx) => {
    await openTrigger('webhook-agent', 'Configuration', 'Delivery')?.(ctx);
    const user = userEvent;
    const set = async (label: string, value: string) => {
      const input = await body().findByLabelText(label);
      await user.clear(input);
      if (value !== '') await user.type(input, value);
    };
    await set('Queue size', '600');
    const coalesce = await body().findByRole('switch', { name: /Coalesce events/ });
    if (coalesce.getAttribute('aria-checked') !== 'true') await user.click(coalesce);
    await set('Key', '');
    await set('Window', '600');
    await set('Time to start', '2');
  },
};

/** A manual trigger: Wait is recommended and there is no coalescing. */
export const ManualAgentConfigurationDelivery: Story = {
  play: openTrigger('manual-agent', 'Configuration', 'Delivery'),
};

/** Refuse on a manual trigger: the summary promises the 429 the caller will see. */
export const ManualAgentConfigurationDeliveryRefuse: Story = {
  play: async (ctx) => {
    await openTrigger('manual-agent', 'Configuration', 'Delivery')?.(ctx);
    await userEvent.click(await body().findByRole('radio', { name: 'Refuse' }));
  },
};

/** Without triggers:write the controls are dead and the footer says why. */
export const WebhookAgentConfigurationDeliveryViewOnly: Story = {
  decorators: [dashboardPage({ ...catalogRoutes, ...sessionRoutes(['triggers:read']) })],
  play: openTrigger('webhook-agent', 'Configuration', 'Delivery'),
};

/** A chat command offers its events as cards instead of a searchable list. */
export const ChatAgentConfigurationEventFilters: Story = {
  play: openTrigger('chat-agent', 'Configuration', 'Event filters'),
};

/** The cron expression, in words, with its timezone and catch-up. */
export const ScheduledAgentConfigurationSchedule: Story = {
  play: openTrigger('scheduled-agent', 'Configuration', 'Schedule'),
};

/** Weekly: day buttons and a time, with the timezone and the scheduler's next runs in the summary. */
export const ScheduledWeeklyConfigurationSchedule: Story = {
  play: openTrigger('scheduled-weekly', 'Configuration', 'Schedule'),
};

/** Minutes: the interval, with the minutes past the hour it lands on. */
export const ScheduledMinutesConfigurationSchedule: Story = {
  play: openTrigger('scheduled-minutes', 'Configuration', 'Schedule'),
};

/** More minutes than an hour has: the field says why, and it cannot be saved. */
export const ScheduledMinutesOverAnHourConfigurationSchedule: Story = {
  play: async (ctx) => {
    await openTrigger('scheduled-minutes', 'Configuration', 'Schedule')?.(ctx);
    const every = await body().findByRole('textbox', { name: 'Run every' });
    await userEvent.clear(every);
    await userEvent.type(every, '90');
  },
};

/** Monthly: a day of the month and a time. */
export const ScheduledMonthlyConfigurationSchedule: Story = {
  play: openTrigger('scheduled-monthly', 'Configuration', 'Schedule'),
};

/** A saved expression the builder cannot show opens on Custom expression, with its parts spelled out; the Cron builder card warns that going back replaces it. */
export const ScheduledCustomConfigurationSchedule: Story = {
  play: openTrigger('scheduled-custom', 'Configuration', 'Schedule'),
};

/** An out-of-range field is marked in the parts and named under the input; Save is blocked only for a malformed expression. */
export const ScheduledCustomInvalidConfigurationSchedule: Story = {
  play: openTrigger('scheduled-custom-invalid', 'Configuration', 'Schedule'),
};

/** Daily, switched to Hourly to see the other frequency's field. */
export const ScheduledAgentConfigurationScheduleHourly: Story = {
  play: async (ctx) => {
    await openTrigger('scheduled-agent', 'Configuration', 'Schedule')?.(ctx);
    await userEvent.click(await body().findByRole('radio', { name: 'Hourly' }));
  },
};

/** No coalescing: that only exists for deliveries that arrive from outside. */
export const ScheduledAgentConfigurationDelivery: Story = {
  play: openTrigger('scheduled-agent', 'Configuration', 'Delivery'),
};

/** A manual trigger has only a name to set here; there is no source. */
export const ManualAgentConfigurationTrigger: Story = {
  play: openTrigger('manual-agent', 'Configuration', 'Trigger'),
};

/** The same trigger for who may propose changes to the repository that holds it. */
export const WebhookAgentProposeConfigurationDelivery: Story = {
  decorators: [
    dashboardPage({
      ...catalogRoutes,
      ...deliveryRoutes(PERMUTATION_DELIVERIES),
      'GET /api/agents/factories': {
        factories: [
          {
            ...DESK,
            import: {
              ...DESK.import!,
              items: PERMUTATION_TRIGGERS.map((t) => applied('triggers', t.name, { id: t.id })),
            },
          },
        ],
      },
    }),
  ],
  play: async (ctx) => {
    await openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Delivery')!(ctx);
    await userEvent.click(await body().findByRole('button', { name: 'Fewer parallel runs' }));
  },
};

/** Every control disabled under the managed-in-git notice. */
export const WebhookAgentManagedInGitConfigurationEventFilters: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Event filters'),
};

/** The Trigger section of a trigger managed in git: the notice leads, every control is dimmed. */
export const WebhookAgentManagedInGitConfigurationTrigger: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Trigger'),
};

/** The Senders section of a trigger managed in git: the notice leads, every control is dimmed. */
export const WebhookAgentManagedInGitConfigurationSenders: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Senders'),
};

/** The Prompt section of a trigger managed in git: the notice leads, every control is dimmed. */
export const WebhookAgentManagedInGitConfigurationPrompt: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Prompt'),
};

/** The Delivery section of a trigger managed in git: the notice leads, every control is dimmed. */
export const WebhookAgentManagedInGitConfigurationDelivery: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Delivery'),
};

/** The Danger zone section of a trigger managed in git: the notice leads, every control is dimmed. */
export const WebhookAgentManagedInGitConfigurationDangerZone: Story = {
  play: openTrigger('webhook-agent-managed-in-git', 'Configuration', 'Danger zone'),
};

// ── Attribution: generic sources only ───────────────────────────────────────

/** A generic source's links, event summary and verbs, editable for every trigger on the source. */
export const WebhookGenericConfigurationAttribution: Story = {
  play: openTrigger('webhook-generic', 'Configuration', 'Attribution'),
};

/** A declared generic source: the attribution is shown read-only under the managed notice. */
export const WebhookGenericDeclaredSourceConfigurationAttribution: Story = {
  play: openTrigger('webhook-generic-declared-source', 'Configuration', 'Attribution'),
};

// ── Danger zone: the last Configuration section ─────────────────────────────

/** A GitHub Integration's source: no secret to rotate here, and deleting the trigger, in red. */
export const WebhookAgentConfigurationDangerZone: Story = {
  play: openTrigger('webhook-agent', 'Configuration', 'Danger zone'),
};

/** Rotating a generic source's signing secret, in amber, and deleting the trigger, in red. */
export const WebhookGenericConfigurationDangerZone: Story = {
  play: openTrigger('webhook-generic', 'Configuration', 'Danger zone'),
};

/** A source an integration owns: its signing secret is set by that integration. */
export const ChatAgentConfigurationDangerZone: Story = {
  play: openTrigger('chat-agent', 'Configuration', 'Danger zone'),
};

/** The Trigger section of a trigger on an Integration's source names the Integration. */
export const ChatAgentConfigurationTrigger: Story = {
  play: openTrigger('chat-agent', 'Configuration', 'Trigger'),
};

/** No secret to manage: only delete. */
export const ScheduledAgentConfigurationDangerZone: Story = {
  play: openTrigger('scheduled-agent', 'Configuration', 'Danger zone'),
};

/** The idle timeout switched on, with a value outside its limits. */
export const WebhookAgentIdleTimeoutRefused: Story = {
  play: async (context) => {
    await openTrigger('webhook-agent', 'Configuration', 'Delivery')?.(context);
    const toggle = await body().findByRole('switch', { name: /Idle timeout/ });
    await userEvent.click(toggle);
    const input = await body().findByLabelText('Idle timeout in seconds');
    // A change event: typed keys do not reach React's state on a field in a dialog.
    fireEvent.change(input, { target: { value: '90000' } });
    input.scrollIntoView({ block: 'center' });
  },
};
