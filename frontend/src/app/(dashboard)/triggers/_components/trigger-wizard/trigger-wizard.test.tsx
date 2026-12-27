import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';

import type { TriggerEventTypes, TriggerField } from '@keelgate/shared/api';

// The wizard reads each provider's schema catalogue from the API.
const GITHUB_FIELDS: Record<string, TriggerField[]> = {
  issue_comment: [
    { path: 'action', group: 'event', description: 'What happened', enum: ['created', 'edited'] },
    { path: 'comment.body', group: 'comment', description: 'The comment text' },
    { path: 'meta.event_type', group: 'meta', description: 'The event type' },
  ],
};
const CHAT_FIELDS: TriggerField[] = [
  { path: 'text', group: 'event', description: 'The message text' },
  { path: 'conversation.id', group: 'conversation', description: 'The conversation' },
  { path: 'thread.id', group: 'thread', description: 'The thread' },
  { path: 'user.id', group: 'user', description: 'The sender' },
];
const ALERT_FIELDS: TriggerField[] = [
  { path: 'status', group: 'event', description: 'firing or resolved' },
  { path: 'commonLabels.<name>', group: 'commonLabels', description: 'A label', pattern: true },
];
const GENERIC_FIELDS: TriggerField[] = [
  { path: 'meta.event_type', group: 'meta', description: 'The event type' },
];
const api = vi.hoisted(() => ({
  fetchEventTypes: vi.fn(),
  fetchProviderEventTypes: vi.fn(),
  fetchProviderFields: vi.fn(),
  fetchPlatformEventTypes: vi.fn(async () => ({
    eventTypes: ['agents.run.failed.v1'],
    error: null,
  })),
  fetchEventTypeFields: vi.fn(async () => ({ fields: [], error: null })),
  fetchSourceTemplates: vi.fn(),
  getSource: vi.fn(),
  listDeliveryPage: vi.fn(),
  updateSource: vi.fn(),
  createSource: vi.fn(),
}));
vi.mock('../../_services/triggers-api', () => api);
const routingOptions = vi.hoisted(() => ({ useRoutingOptions: vi.fn(() => undefined) }));
vi.mock('./use-routing-options', () => routingOptions);

import { StaticPermissionsProvider } from '../../../_components/permissions-provider';
import { TriggerWizard } from './trigger-wizard';
import { mockViewport } from '../viewport-test-support';
import { SOURCE_TEMPLATES, sourceTemplate } from './source-templates';
import { StepDelivery } from './step-delivery';
import { StepReview } from './step-review';
import { StepTarget } from './step-target';
import { KIND_ORDER, PLANNED_KINDS, TRIGGER_KINDS } from './kinds';
import { initialState } from './wizard-state';
import type { ConsoleKind, TriggerWizardSource, WizardContext } from './types';

const CONTEXT: WizardContext = {
  agents: [{ id: 'at-1', slug: 'coder', name: 'Coder' }],
  sources: [
    {
      id: 'src-1',
      name: 'github-example-org',
      provider: 'github',
      category: 'webhook',
      integration: 'github-example-org',
    },
  ],
  ingestHost: 'local.keelgate.evoelsewhere.asia:8443',
};

const ALERTS: TriggerWizardSource = {
  id: 'src-2',
  name: 'prod alerts',
  provider: 'alertmanager',
  category: 'webhook',
};
const GENERIC: TriggerWizardSource = {
  id: 'src-4',
  name: 'linear',
  provider: 'generic',
  category: 'webhook',
  config: { verification: { method: 'hmac_sha256', header: 'Linear-Signature' } },
};
const SLACK: TriggerWizardSource = {
  id: 'src-3',
  name: 'slack-example-org',
  provider: 'slack',
  category: 'chat',
  integration: 'slack-example-org',
};

/** GitHub declares its roles; Alertmanager identifies no sender; Slack identifies senders without roles. */
const PROVIDER_EVENT_TYPES: Record<string, TriggerEventTypes> = {
  github: {
    declared: ['issue_comment', 'push'],
    category: 'webhook',
    senders: {
      roles: [
        { value: 'OWNER', label: 'Owner', description: 'Owns the repository' },
        { value: 'MEMBER', label: 'Member', description: 'Member of the organization' },
      ],
    },
  },
  alertmanager: { declared: ['alert.firing'], category: 'webhook' },
  generic: { declared: [], category: 'webhook' },
  slack: { declared: ['mention', 'direct_message'], category: 'chat', senders: { roles: [] } },
};

beforeEach(() => {
  api.fetchSourceTemplates.mockResolvedValue({ templates: SOURCE_TEMPLATES, error: null });
  vi.clearAllMocks();
  mockViewport(true);
  api.fetchProviderEventTypes.mockImplementation(async (provider: string) => ({
    eventTypes: PROVIDER_EVENT_TYPES[provider] ?? PROVIDER_EVENT_TYPES.github,
    error: null,
  }));
  api.fetchEventTypes.mockImplementation(async (sourceId: string) => ({
    eventTypes:
      sourceId === 'src-2'
        ? PROVIDER_EVENT_TYPES.alertmanager
        : sourceId === GENERIC.id
          ? { declared: [], observed: ['issue.created'], category: 'webhook' }
          : sourceId === 'src-3'
            ? PROVIDER_EVENT_TYPES.slack
            : { ...PROVIDER_EVENT_TYPES.github, observed: ['custom'] },
    error: null,
  }));
  api.fetchProviderFields.mockImplementation(async (provider: string, eventType: string) => ({
    fields:
      provider === 'alertmanager'
        ? ALERT_FIELDS
        : provider === 'generic'
          ? GENERIC_FIELDS
          : provider === 'slack'
            ? CHAT_FIELDS
            : (GITHUB_FIELDS[eventType] ?? []),
    error: null,
  }));
});

function renderWizard(
  initialKind?: ConsoleKind,
  sources = CONTEXT.sources,
  onCreate = vi.fn(),
  scopes = ['events:read'],
) {
  return render(
    <StaticPermissionsProvider scopes={scopes}>
      <TriggerWizard
        initialKind={initialKind}
        agents={CONTEXT.agents}
        sources={sources}
        ingestHost={CONTEXT.ingestHost}
        onCreate={onCreate}
        onClose={vi.fn()}
      />
    </StaticPermissionsProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

describe('TriggerWizard picker phase', () => {
  it('opens on the picker when no kind is given', () => {
    renderWizard();
    expect(screen.getByText('Choose what starts it.', { exact: false })).toBeTruthy();
  });

  it('lists every registry entry, and every planned kind', () => {
    renderWizard();
    for (const id of KIND_ORDER) {
      const def = TRIGGER_KINDS[id];
      expect(screen.getAllByText(def.title).length).toBeGreaterThan(0);
      expect(screen.getByText(def.example)).toBeTruthy();
    }
    for (const planned of PLANNED_KINDS) {
      expect(screen.getByText(planned.title)).toBeTruthy();
    }
  });

  it('hides the event kind without events:read', () => {
    renderWizard(undefined, CONTEXT.sources, vi.fn(), []);
    expect(screen.queryByText(TRIGGER_KINDS.event.title)).toBeNull();
    expect(screen.getByText(TRIGGER_KINDS.webhook.title)).toBeTruthy();
  });

  it('offers Chat command as a kind that can be picked, not a planned one', () => {
    renderWizard();
    const chat = screen.getByRole('radio', { name: /Chat command/ });
    expect(chat.hasAttribute('disabled')).toBe(false);
    expect(PLANNED_KINDS.map((k) => k.title)).not.toContain('Chat command');
  });
});

describe('TriggerWizard step phase', () => {
  const FIRST_STEP: Record<ConsoleKind, string> = {
    webhook: 'Source',
    chat: 'Source',
    scheduled: 'Schedule',
    manual: 'Inputs',
    event: 'Event',
  };

  it.each(KIND_ORDER)('opens %s on the step that defines the kind', (kind) => {
    const view = renderWizard(kind);
    expect(screen.getAllByText(FIRST_STEP[kind]).length).toBeGreaterThan(0);
    expect(screen.getByText(/^Step 1 of 4/)).toBeTruthy();
    view.unmount();
  });

  it('holds Continue closed until the step validates', () => {
    renderWizard('webhook');
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
  });
});

describe('filters and prompt fields', () => {
  async function chooseEvent(name: string) {
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    fireEvent.click(await screen.findByText(name));
  }

  function fillNameAndPrompt(text = 'go') {
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'gh' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = text;
    fireEvent.input(prompt);
  }

  it("lists the source's event types from its schema, and ones it has sent", async () => {
    renderWizard('webhook');
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    expect(await screen.findByText('issue_comment')).toBeTruthy();
    expect(screen.getByText('custom')).toBeTruthy();
    expect(screen.getByLabelText('Search events')).toBeTruthy();
  });

  it('holds Continue until an event is chosen', async () => {
    renderWizard('webhook');
    fillNameAndPrompt();
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
    await chooseEvent('issue_comment');
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false);
  });

  it("offers the chosen event's fields, and meta, behind the Insert field picker", async () => {
    renderWizard('webhook');
    await chooseEvent('issue_comment');
    fireEvent.click(screen.getByRole('button', { name: /Insert field/ }));
    expect(await screen.findByText('comment.body')).toBeTruthy();
    expect(screen.getByText('meta.event_type')).toBeTruthy();
  });

  it('inserts a placeholder and previews the first message with the data block', async () => {
    renderWizard('webhook');
    await chooseEvent('issue_comment');
    fireEvent.click(screen.getByRole('button', { name: /Insert field/ }));
    fireEvent.click(await screen.findByText('comment.body'));
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    expect(prompt.querySelector('[data-slot=template-token]')).toBeTruthy();
    expect(screen.getByText('First message')).toBeTruthy();
    expect(screen.getByText(/<delivery-data>/)).toBeTruthy();
  });

  it('adds and removes a filter row', () => {
    renderWizard('webhook');
    expect(screen.queryByLabelText('Filter 1 field')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Add filter/ }));
    expect(screen.getByLabelText('Filter 1 field')).toBeTruthy();
    expect(screen.getByLabelText('Filter 1 values')).toBeTruthy();

    fireEvent.mouseEnter(screen.getByLabelText('Filter 1 values'));
    fireEvent.click(screen.getByRole('button', { name: 'Remove filter 1' }));
    expect(screen.queryByLabelText('Filter 1 field')).toBeNull();
  });

  it('picks a filter field and blocks a half-written filter', async () => {
    renderWizard('webhook');
    fillNameAndPrompt();
    await chooseEvent('issue_comment');

    fireEvent.click(screen.getByRole('button', { name: /Add filter/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Filter 1 field' }));
    fireEvent.click(await screen.findByText('What happened'));

    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('Finish or remove the empty filter')).toBeTruthy();

    fireEvent.change(screen.getByLabelText('Filter 1 values'), { target: { value: 'created' } });
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false);
  });

  it('completes a pattern field with the name the author enters', async () => {
    render(
      <TriggerWizard
        initialKind="webhook"
        agents={CONTEXT.agents}
        sources={[ALERTS]}
        ingestHost={CONTEXT.ingestHost}
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    fillNameAndPrompt();
    await chooseEvent('alert.firing');
    fireEvent.click(screen.getByRole('button', { name: /Add filter/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Filter 1 field' }));
    fireEvent.click(await screen.findByText('commonLabels.<name>'));
    fireEvent.change(screen.getByLabelText('Filter 1 values'), { target: { value: 'critical' } });

    // A pattern with no name is not a field yet.
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
    fireEvent.change(screen.getByLabelText('Filter 1 name'), { target: { value: 'severity' } });
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false);
  });

  it('drops the typed senders when the source changes provider', async () => {
    render(
      <TriggerWizard
        initialKind="webhook"
        agents={CONTEXT.agents}
        sources={[...CONTEXT.sources, ALERTS]}
        ingestHost={CONTEXT.ingestHost}
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    fireEvent.click(await screen.findByRole('radio', { name: 'Specific senders' }));
    fireEvent.change(await screen.findByLabelText('Additional senders'), {
      target: { value: 'octocat' },
    });
    fireEvent.click(screen.getByText('Member'));

    fireEvent.click(screen.getByText('prod alerts'));
    fireEvent.click(screen.getByText('github-example-org'));
    // Back on a provider that identifies senders, the restriction starts over as anyone.
    expect(await screen.findByRole('radio', { name: 'Anyone' })).toBeChecked();
    fireEvent.click(screen.getByRole('radio', { name: 'Specific senders' }));
    expect(
      ((await screen.findByLabelText('Additional senders')) as HTMLTextAreaElement).value,
    ).toBe('');
    expect(screen.getByRole('checkbox', { name: 'Member' })).not.toBeChecked();
  });

  it('offers a sender restriction only when the provider identifies senders', async () => {
    const view = renderWizard('webhook');
    expect(await screen.findByText('Senders')).toBeTruthy();
    fireEvent.click(screen.getByRole('radio', { name: 'Specific senders' }));
    expect(screen.getByLabelText('Additional senders')).toBeTruthy();
    expect(screen.getByText('Member')).toBeTruthy();
    view.unmount();

    render(
      <TriggerWizard
        initialKind="webhook"
        agents={CONTEXT.agents}
        sources={[ALERTS]}
        ingestHost={CONTEXT.ingestHost}
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    await screen.findByRole('button', { name: 'Event type' });
    expect(screen.queryByText('Senders')).toBeNull();
  });

  it("reads a new source's catalogue from the provider being created", async () => {
    render(
      <TriggerWizard
        initialKind="webhook"
        agents={CONTEXT.agents}
        sources={[]}
        ingestHost={CONTEXT.ingestHost}
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    expect(await screen.findByText('alert.firing')).toBeTruthy();
    expect(api.fetchProviderEventTypes).toHaveBeenCalledWith('alertmanager');
    expect(api.fetchEventTypes).not.toHaveBeenCalled();
    expect(screen.queryByText('custom')).toBeNull();
  });
});

describe('webhook kind beside chat sources', () => {
  it('lists only webhook sources, never a chat source', async () => {
    renderWizard('webhook', [...CONTEXT.sources, SLACK]);
    expect(screen.getByRole('radio', { name: 'github-example-org' })).toBeTruthy();
    expect(screen.queryByText('slack-example-org')).toBeNull();
  });

  it('offers Alertmanager and generic webhook for a new source, never GitHub or Slack', () => {
    renderWizard('webhook', []);
    fireEvent.click(screen.getByText('New source'));
    expect(screen.getByRole('radio', { name: /Prometheus Alertmanager/ })).toBeTruthy();
    expect(screen.getByRole('radio', { name: /Generic webhook/ })).toBeTruthy();
    expect(screen.queryByRole('radio', { name: /GitHub/ })).toBeNull();
    expect(screen.queryByRole('radio', { name: /Slack/ })).toBeNull();
  });

  it('lists the GitHub Integration source and names its Integration', () => {
    renderWizard('webhook');
    expect(screen.getByRole('radio', { name: 'github-example-org' })).toBeTruthy();
    expect(screen.getByText('From github-example-org')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Open github-example-org' })).toBeTruthy();
    expect(screen.queryByText(/api\/v1\/webhooks/)).toBeNull();
  });

  it('shows the role cards from the labels the provider declares', async () => {
    renderWizard('webhook');
    fireEvent.click(await screen.findByRole('radio', { name: 'Specific senders' }));
    expect(await screen.findByText('Owns the repository')).toBeTruthy();
    expect(screen.getByRole('checkbox', { name: 'Owner' })).toBeTruthy();
  });
});

describe('chat command kind', () => {
  function fillNameAndPrompt() {
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'ask' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Answer {{ text }}';
    fireEvent.input(prompt);
  }

  it('lists only chat sources', () => {
    renderWizard('chat', [...CONTEXT.sources, SLACK]);
    expect(screen.getByRole('radio', { name: 'slack-example-org' })).toBeTruthy();
    expect(screen.queryByText('github-example-org')).toBeNull();
  });

  it('offers no new source, and names the Integration when there is no chat source', () => {
    renderWizard('chat', CONTEXT.sources);
    expect(screen.queryByText('github-example-org')).toBeNull();
    expect(screen.queryByText('New source')).toBeNull();
    expect(screen.getByText(/Add a Slack integration to use chat commands\./)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
  });

  it('offers no new source beside a chat source', () => {
    renderWizard('chat', [SLACK]);
    expect(screen.queryByText('New source')).toBeNull();
    expect(screen.queryByText(/Add a Slack integration to use chat commands\./)).toBeNull();
  });

  it('names a prompt placeholder that is not a chat field before Continue', async () => {
    renderWizard('chat', [SLACK]);
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'ask' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Answer {{ event.text }} for {{ user }}';
    fireEvent.input(prompt);
    fireEvent.click(await screen.findByRole('radio', { name: /Mention/ }));
    expect(
      await screen.findByText(
        'event.text is not a field of this message. Use one listed under Insert field.',
      ),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);

    prompt.textContent = 'Answer {{ text }} for {{ user.id }}';
    fireEvent.input(prompt);
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false),
    );
  });

  it('keeps the message fields when the chosen message is picked again', async () => {
    renderWizard('chat', [SLACK]);
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'ask' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Answer {{ text }}';
    fireEvent.input(prompt);
    const mention = await screen.findByRole('radio', { name: /Mention/ });
    fireEvent.click(mention);
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false),
    );
    fireEvent.click(mention);
    expect(screen.queryByText('Loading the message fields…')).toBeNull();
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(false);
    expect(api.fetchProviderFields).toHaveBeenCalledTimes(1);
  });

  it('says so when the message fields could not be loaded', async () => {
    api.fetchProviderFields.mockResolvedValue({ fields: [], error: 'unavailable' });
    renderWizard('chat', [SLACK]);
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'ask' } });
    fireEvent.click(await screen.findByRole('radio', { name: /Mention/ }));
    expect(
      await screen.findByText(
        'Could not load the message fields. Close the wizard and open it again to retry.',
      ),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: /Continue/ }).hasAttribute('disabled')).toBe(true);
  });

  async function chooseEventAndContinue() {
    fireEvent.click(await screen.findByRole('radio', { name: /Direct message/ }));
    const next = screen.getByRole('button', { name: /Continue/ });
    await waitFor(() => expect(next.hasAttribute('disabled')).toBe(false));
    fireEvent.click(next);
  }

  it('offers the chat events with readable labels', async () => {
    renderWizard('chat', [SLACK]);
    expect(await screen.findByRole('radio', { name: /Mention/ })).toBeTruthy();
    expect(screen.getByRole('radio', { name: /Direct message/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Event type' })).toBeNull();
  });

  it('offers the chat fields to the prompt and no role cards', async () => {
    renderWizard('chat', [SLACK]);
    fireEvent.click(await screen.findByRole('radio', { name: /Mention/ }));
    fireEvent.click(screen.getByRole('radio', { name: 'Specific senders' }));
    fireEvent.click(screen.getByRole('button', { name: /Insert field/ }));
    expect(await screen.findByText('conversation.id')).toBeTruthy();
    expect(screen.getByLabelText('Allowed senders')).toHaveAttribute(
      'placeholder',
      'U012AB3CD, U045EF6GH',
    );
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('creates the trigger on the chosen chat source', async () => {
    const onCreate = vi.fn().mockResolvedValue({ ok: true, triggerId: 'trg-1' });
    renderWizard('chat', [SLACK], onCreate);
    fillNameAndPrompt();
    await chooseEventAndContinue();
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(screen.getByRole('button', { name: /Continue/ }));
    fireEvent.click(screen.getByRole('button', { name: /Continue/ }));
    expect(screen.getByText('Chat command')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));

    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: 'webhook',
        eventType: 'direct_message',
        source: { existingId: SLACK.id },
      }),
    );
    expect(api.createSource).not.toHaveBeenCalled();
  });
});

describe('a tool with a template', () => {
  const continueButton = () => screen.getByRole('button', { name: /Continue/ });
  const field = (label: RegExp) => screen.getByLabelText<HTMLInputElement>(label);
  const prompt = () => screen.getByRole('textbox', { name: 'Prompt' });

  it('is set up by its card alone, and shows what to paste into the tool', async () => {
    api.getSource.mockResolvedValue({
      source: { rejection_count: 1, last_rejection_reason: 'invalid signature' },
      error: null,
    });
    const onCreate = vi.fn().mockResolvedValue({
      ok: true,
      triggerId: 'trg-1',
      sourceId: 'src-new',
      endpoint: 'https://api.example.com/api/v1/webhooks/src-new',
      secret: 'the-secret',
    });
    renderWizard('webhook', [], onCreate);
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(await screen.findByRole('radio', { name: 'Datadog' }));
    expect(screen.queryByText('Verification')).toBeNull();
    expect(field(/Trigger name/).value).toBe('datadog-alerts');
    expect(field(/Source name/).value).toBe('datadog');

    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(continueButton());
    expect(screen.getByRole('radio', { name: 'Tell the run' })).toBeTruthy();
    fireEvent.click(continueButton());
    expect(screen.getByText('datadog (new, Datadog)')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));

    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        eventType: 'alert.firing',
        alertOver: 'tell',
        promptTemplate: sourceTemplate('datadog').triggers[0]!.prompt.trimEnd(),
        source: {
          newName: 'datadog',
          provider: 'alert',
          config: sourceTemplate('datadog').source.config,
        },
      }),
    );
    expect(await screen.findByText('Now connect Datadog')).toBeTruthy();
    expect(screen.getByText('the-secret')).toBeTruthy();
    expect(screen.getByText('https://api.example.com/api/v1/webhooks/src-new')).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/\[\[/);
    expect(await screen.findByText(/the secret is not/)).toBeTruthy();
    expect(api.getSource).toHaveBeenCalledWith('src-new');
  });

  it('keeps what a person typed when they choose another provider', async () => {
    renderWizard('webhook', []);
    fireEvent.change(field(/Trigger name/), { target: { value: 'on-call' } });
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(await screen.findByRole('radio', { name: 'Datadog' }));
    expect(field(/Trigger name/).value).toBe('on-call');
    expect(prompt().textContent).toContain('A Datadog monitor alerts');

    fireEvent.click(screen.getByRole('radio', { name: 'Generic webhook' }));
    expect(field(/Trigger name/).value).toBe('on-call');
    expect(field(/Source name/).value).toBe('');
    expect(prompt().textContent).not.toContain('Datadog');
    expect(screen.getByText('Verification')).toBeTruthy();
  });

  it('starts from one of its triggers, and takes the secret that the tool makes', async () => {
    api.getSource.mockResolvedValue({ source: {}, error: null });
    const onCreate = vi.fn().mockResolvedValue({
      ok: true,
      triggerId: 'trg-1',
      sourceId: 'src-new',
      endpoint: 'https://api.example.com/api/v1/webhooks/src-new',
      secret: 'a-placeholder',
    });
    renderWizard('webhook', [], onCreate);
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(await screen.findByRole('radio', { name: 'Sentry issues' }));
    expect(screen.getByRole('radio', { name: 'A new issue' })).toBeChecked();
    fireEvent.click(screen.getByRole('radio', { name: 'An issue that came back' }));
    expect(prompt().textContent).toContain('is back in Sentry');

    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(continueButton());
    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));
    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        eventType: 'issue',
        matchCondition: { action: ['unresolved'], 'data.issue.substatus': ['regressed'] },
        maxParallel: 2,
      }),
    );

    // The secret of the new source is replaced, so it is not shown as one to paste.
    const secret = await screen.findByLabelText<HTMLInputElement>('Secret of Sentry issues');
    expect(document.body.textContent).not.toContain('a-placeholder');
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    api.updateSource.mockResolvedValueOnce({ source: null, error: 'not allowed' });
    fireEvent.change(secret, { target: { value: ' from-sentry ' } });
    fireEvent.click(save);
    expect(await screen.findByText('not allowed')).toBeTruthy();
    api.updateSource.mockResolvedValueOnce({ source: {}, error: null });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText(/^Saved\./)).toBeTruthy();
    expect(api.updateSource).toHaveBeenLastCalledWith('src-new', {
      rotate_secret: true,
      signing_secret: 'from-sentry',
    });
  });

  it.each([
    ['the New source card is pressed again', []],
    ['an existing source is looked at', ['linear']],
  ])('keeps the event and the filters of its template when %s', async (_when, first) => {
    renderWizard('webhook', [GENERIC]);
    fireEvent.click(screen.getByRole('radio', { name: 'New source' }));
    fireEvent.click(await screen.findByRole('radio', { name: 'Sentry issues' }));
    const eventType = () => screen.getByRole('textbox', { name: 'Event type' });
    await waitFor(() => expect(eventType()).toHaveValue('issue'));
    for (const name of first) fireEvent.click(screen.getByRole('radio', { name }));

    fireEvent.click(screen.getByRole('radio', { name: 'New source' }));
    expect(screen.getByRole('radio', { name: 'Sentry issues' })).toBeChecked();
    expect(eventType()).toHaveValue('issue');
    expect(screen.getByLabelText('Filter 1 values')).toHaveValue('created');
  });

  it('keeps what a person changed when a choice that is made already is pressed again', async () => {
    renderWizard('webhook', []);
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(await screen.findByRole('radio', { name: 'Sentry issues' }));
    fireEvent.change(await screen.findByLabelText('Filter 1 values'), {
      target: { value: 'assigned' },
    });
    for (const name of ['Sentry issues', 'A new issue', 'New source'])
      fireEvent.click(screen.getByRole('radio', { name }));
    expect(screen.getByLabelText('Filter 1 values')).toHaveValue('assigned');
  });

  it('gives the parallel runs of a template back with it', async () => {
    renderWizard('webhook', []);
    fireEvent.click(screen.getByText('New source'));
    fireEvent.click(await screen.findByRole('radio', { name: 'Sentry issues' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Datadog' }));
    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(continueButton());
    expect(screen.getByText(/more wait in order/).textContent).toMatch(/^Up to 4 runs at once/);
  });

  it('leaves the other ways when the templates do not load', async () => {
    api.fetchSourceTemplates.mockResolvedValue({ templates: [], error: 'down' });
    renderWizard('webhook', []);
    fireEvent.click(screen.getByText('New source'));
    expect(await screen.findByText(/could not be loaded/)).toBeTruthy();
    expect(screen.getByRole('radio', { name: 'Alert webhook' })).toBeTruthy();
  });
});

describe('generic webhook source', () => {
  function fillNameAndPrompt() {
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'linear' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Triage {{ data.title }}';
    fireEvent.input(prompt);
  }

  async function chooseGeneric() {
    fireEvent.click(screen.getByText('New source'));
    fireEvent.change(screen.getByLabelText(/Source name/), { target: { value: 'linear' } });
    fireEvent.click(await screen.findByText('Generic webhook'));
  }

  const continueButton = () => screen.getByRole('button', { name: /Continue/ });

  it('asks for the signature header, prefix and encoding of an HMAC source', async () => {
    renderWizard('webhook', []);
    fillNameAndPrompt();
    await chooseGeneric();
    expect(screen.getByText('Verification')).toBeTruthy();
    expect(screen.getByText('Choose how deliveries are verified.')).toBeTruthy();

    fireEvent.click(screen.getByText('HMAC-SHA256'));
    expect(screen.getByText('Name the header that carries the signature.')).toBeTruthy();
    fireEvent.change(screen.getByLabelText(/Signature header/), {
      target: { value: 'Linear-Signature' },
    });
    expect(screen.getByLabelText(/Prefix/)).toBeTruthy();
    expect(screen.getByRole('group', { name: 'Encoding' })).toBeTruthy();
    expect(continueButton().hasAttribute('disabled')).toBe(false);
  });

  it('offers to generate or paste the secret, and asks for a pasted one', async () => {
    renderWizard('webhook', []);
    fillNameAndPrompt();
    await chooseGeneric();
    fireEvent.click(screen.getByText('Standard Webhooks'));
    expect(screen.queryByLabelText(/^Secret/)).toBeNull();

    fireEvent.click(screen.getByText("Paste the sender's secret"));
    expect(screen.getByText("Paste the sender's signing secret.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText(/^Secret/), { target: { value: 'whsec_abc' } });
    expect(continueButton().hasAttribute('disabled')).toBe(false);
  });

  it('always generates a bearer token', async () => {
    renderWizard('webhook', []);
    await chooseGeneric();
    fireEvent.click(screen.getByText('Bearer token'));
    expect(screen.queryByText("Paste the sender's secret")).toBeNull();
    expect(screen.getByText(/generates the token and shows it once/)).toBeTruthy();
  });

  it('starts on the event type webhook and takes a typed one once a location is set', async () => {
    renderWizard('webhook', []);
    await chooseGeneric();
    const eventType = () => screen.getByRole('textbox', { name: 'Event type' });
    await waitFor(() => expect(eventType()).toHaveValue('webhook'));

    fireEvent.click(screen.getByText('Payload field'));
    expect(eventType()).toHaveValue('');
    fireEvent.change(screen.getByLabelText('Event type field'), { target: { value: 'type' } });
    fireEvent.change(eventType(), { target: { value: 'Issue' } });
    expect(eventType()).toHaveValue('Issue');
  });

  it('starts an existing generic source with no event type location on webhook', async () => {
    renderWizard('webhook', [{ ...GENERIC, config: { verification: { method: 'bearer' } } }]);
    expect(await screen.findByRole('textbox', { name: 'Event type' })).toHaveValue('webhook');
  });

  it('refuses an event type that is only whitespace', async () => {
    renderWizard('webhook', [GENERIC]);
    fillNameAndPrompt();
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: '   ' },
    });
    expect(screen.getByText('Choose the event this trigger listens for.')).toBeTruthy();
    expect(continueButton().hasAttribute('disabled')).toBe(true);
  });

  it('trims the typed event type in the draft', async () => {
    const onCreate = vi.fn().mockResolvedValue({ ok: true, triggerId: 'trg-1' });
    renderWizard('webhook', [GENERIC], onCreate);
    fillNameAndPrompt();
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: ' Issue ' },
    });
    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(continueButton());
    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));
    expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ eventType: 'Issue' }));
  });

  it('resets the event type to webhook when the location goes back to None', async () => {
    renderWizard('webhook', []);
    await chooseGeneric();
    const eventType = () => screen.getByRole('textbox', { name: 'Event type' });
    await waitFor(() => expect(eventType()).toHaveValue('webhook'));
    fireEvent.click(screen.getByText('Header'));
    fireEvent.change(eventType(), { target: { value: 'Issue' } });
    fireEvent.click(screen.getByText('None'));
    expect(eventType()).toHaveValue('webhook');
  });

  it('still clears the filters when a GitHub event is picked', async () => {
    renderWizard('webhook');
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    fireEvent.click(await screen.findByText('issue_comment'));
    fireEvent.click(screen.getByRole('button', { name: /Add filter/ }));
    expect(screen.getByLabelText('Filter 1 values')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    fireEvent.click(await screen.findByText('push'));
    expect(screen.queryByLabelText('Filter 1 values')).toBeNull();
  });

  it('suggests the event types an existing source has received', async () => {
    renderWizard('webhook', [GENERIC]);
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: 'x' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Suggestions for event type' }));
    fireEvent.click(await screen.findByText('issue.created'));
    expect(screen.getByRole('textbox', { name: 'Event type' })).toHaveValue('issue.created');
  });

  it('takes a typed filter field and refuses one that is not a path', async () => {
    renderWizard('webhook', [GENERIC]);
    fillNameAndPrompt();
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: 'Issue' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Add filter/ }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Filter 1 field' }), {
      target: { value: 'data.state name' },
    });
    fireEvent.change(screen.getByLabelText('Filter 1 values'), { target: { value: 'open' } });
    expect(screen.getByText(/data.state name is not a field path/)).toBeTruthy();

    fireEvent.change(screen.getByRole('textbox', { name: 'Filter 1 field' }), {
      target: { value: 'data.state' },
    });
    expect(continueButton().hasAttribute('disabled')).toBe(false);
  });

  it('offers no sender restriction', async () => {
    renderWizard('webhook', [GENERIC]);
    await screen.findByRole('textbox', { name: 'Event type' });
    expect(screen.queryByText('Senders')).toBeNull();
  });

  it('sends the config and the pasted secret with the new source', async () => {
    const onCreate = vi.fn().mockResolvedValue({ ok: true, triggerId: 'trg-1' });
    renderWizard('webhook', [], onCreate);
    fillNameAndPrompt();
    await chooseGeneric();
    fireEvent.click(screen.getByText('HMAC-SHA256'));
    fireEvent.change(screen.getByLabelText(/Signature header/), { target: { value: 'X-Sig' } });
    fireEvent.change(screen.getByLabelText(/Prefix/), { target: { value: 'sha256=' } });
    fireEvent.click(screen.getByText("Paste the sender's secret"));
    fireEvent.change(screen.getByLabelText(/^Secret/), { target: { value: ' s3cret ' } });
    // The event id group offers a Header too, so name the one this is about.
    fireEvent.click(
      within(screen.getByRole('group', { name: 'Event type location' })).getByRole('button', {
        name: 'Header',
      }),
    );
    fireEvent.change(screen.getByLabelText('Event type header'), {
      target: { value: 'X-Event-Key' },
    });
    fireEvent.change(screen.getByRole('textbox', { name: 'Event type' }), {
      target: { value: 'Issue' },
    });
    fireEvent.click(continueButton());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(continueButton());
    fireEvent.click(continueButton());
    expect(screen.getByText('HMAC-SHA256, pasted secret')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));

    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        eventType: 'Issue',
        source: {
          newName: 'linear',
          provider: 'generic',
          config: {
            verification: {
              method: 'hmac_sha256',
              header: 'X-Sig',
              prefix: 'sha256=',
              encoding: 'hex',
            },
            event_type: { header: 'X-Event-Key' },
          },
          signingSecret: 's3cret',
        },
      }),
    );
  });
});

describe('a step left half done after Review was reached', () => {
  const button = (name: RegExp) => screen.getByRole('button', { name });
  const mark = (step: string) => screen.getByRole('button', { name: step });
  const type = (label: RegExp | string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });

  it('holds the mark of Review back while a filter is half written', async () => {
    renderWizard('webhook', [GENERIC]);
    type(/Trigger name/, 'linear');
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Triage it';
    fireEvent.input(prompt);
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: 'issue.created' },
    });
    fireEvent.click(button(/Continue/));
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(button(/Continue/));
    fireEvent.click(button(/Continue/));
    expect(button(/Create trigger/)).toBeEnabled();

    fireEvent.click(mark('Source'));
    fireEvent.click(button(/Add filter/));
    type('Filter 1 values', 'created');
    fireEvent.click(mark('Review'));
    expect(screen.queryByRole('button', { name: /Create trigger/ })).toBeNull();
    expect(screen.getByText('Finish or remove the empty filter')).toBeTruthy();

    type('Filter 1 values', '');
    fireEvent.click(mark('Review'));
    expect(button(/Create trigger/)).toBeEnabled();
  });

  /** A message to a web address on a platform event, taken to Review. */
  async function messageOnReview() {
    renderWizardWithRouting();
    type(/Trigger name/, 'tell');
    fireEvent.click(screen.getByRole('button', { name: 'Event type' }));
    fireEvent.click(await screen.findByText('agents.run.failed.v1'));
    fireEvent.click(screen.getByRole('switch', { name: /Send a message/ }));
    fireEvent.click(button(/Continue/));
    fireEvent.click(screen.getByRole('radio', { name: 'A web address' }));
    type(/Address/, 'https://hooks.example.com/x');
    fireEvent.click(button(/Continue/));
    fireEvent.click(button(/Continue/));
    expect(screen.getByText('hooks.example.com')).toBeTruthy();
  }

  const routing = (models: { id: string; name: string }[]) =>
    routingOptions.useRoutingOptions.mockReturnValue({
      candidates: {
        status: 'ready',
        items: [
          { id: 'at-1', slug: 'coder', name: 'Coder', description: 'Codes.', runnable: true },
        ],
      },
      models: { status: 'ready', items: models },
      chatModels: { status: 'ready', items: [] },
    } as never);
  const wizard = (kind: ConsoleKind) => (
    <StaticPermissionsProvider scopes={['events:read']}>
      <TriggerWizard
        initialKind={kind}
        agents={CONTEXT.agents}
        sources={[]}
        ingestHost={CONTEXT.ingestHost}
        allowRouting
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />
    </StaticPermissionsProvider>
  );
  const renderWizardWithRouting = () => {
    routing([]);
    return render(wizard('event'));
  };
  afterEach(() => void routingOptions.useRoutingOptions.mockReturnValue(undefined));

  it.each(['', 'https://'])('stays on Target while the address is %j', async (url) => {
    await messageOnReview();
    fireEvent.click(mark('Target'));
    type(/Address/, url);
    fireEvent.click(mark('Review'));
    expect(screen.getByLabelText(/Address/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Create trigger/ })).toBeNull();
  });

  it('draws Review for an address that is half typed', () => {
    const state = initialState(TRIGGER_KINDS.event, []);
    for (const url of ['', 'https://', 'hooks']) {
      const view = render(
        <StepReview
          state={{
            ...state,
            sendsMessage: true,
            message: { ...state.message, channel: 'webhook', url },
          }}
          patch={vi.fn()}
          context={CONTEXT}
          definition={TRIGGER_KINDS.event}
          error={null}
        />,
      );
      expect(screen.getByText('Host')).toBeTruthy();
      view.unmount();
    }
  });

  it('names the step at fault when it stops being valid while Review is open', () => {
    routing([{ id: 'liquid/d1', name: 'Liquid d1' }]);
    const view = render(wizard('scheduled'));
    type(/Trigger name/, 'nightly');
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Report';
    fireEvent.input(prompt);
    fireEvent.click(button(/Continue/));
    fireEvent.click(screen.getByRole('radio', { name: 'A decision model chooses' }));
    fireEvent.click(screen.getByRole('radio', { name: 'Liquid d1' }));
    fireEvent.click(screen.getByRole('checkbox', { name: /Coder/ }));
    fireEvent.click(screen.getByRole('radio', { name: "Don't start a run" }));
    fireEvent.click(button(/Continue/));
    fireEvent.click(button(/Continue/));
    expect(button(/Create trigger/)).toBeEnabled();

    routing([]);
    view.rerender(wizard('scheduled'));
    expect(button(/Create trigger/)).toBeDisabled();
    expect(screen.getByText('Target: This step is not complete.')).toBeTruthy();
  });
});

describe('a create that is tried again', () => {
  type CreateMock = NonNullable<Parameters<typeof renderWizard>[2]>;
  const button = (name: RegExp) => screen.getByRole('button', { name });
  const goTo = (step: string) => fireEvent.click(screen.getByRole('button', { name: step }));
  const create = async (onCreate: CreateMock, times: number) => {
    fireEvent.click(button(/Create trigger/));
    await waitFor(() => expect(onCreate).toHaveBeenCalledTimes(times));
    return onCreate.mock.calls[times - 1]![0].source;
  };

  /** Makes the source `prod` in a first try, whose trigger is refused, and stays on Review. */
  async function refusedOnce(sources: TriggerWizardSource[], onCreate: CreateMock) {
    api.getSource.mockResolvedValue({ source: {}, error: null });
    onCreate.mockResolvedValueOnce({
      ok: false,
      error: 'The name is taken.',
      createdSource: { id: 'src-new', name: 'prod', provider: 'generic', secret: 'secret-of-prod' },
    });
    renderWizard('webhook', sources, onCreate);
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'linear' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Triage it';
    fireEvent.input(prompt);
    fireEvent.click(screen.getByRole('radio', { name: 'New source' }));
    fireEvent.change(screen.getByLabelText(/Source name/), { target: { value: 'prod' } });
    fireEvent.click(await screen.findByRole('radio', { name: 'Generic webhook' }));
    fireEvent.click(screen.getByText('Bearer token'));
    fireEvent.click(button(/Continue/));
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(button(/Continue/));
    fireEvent.click(button(/Continue/));
    await create(onCreate, 1);
    await screen.findByText('The name is taken.');
  }

  const onAddress = (id: string) => ({
    ok: true,
    triggerId: 'trg-1',
    sourceId: id,
    endpoint: `https://api.example.com/api/v1/webhooks/${id}`,
  });

  it('uses the source of the first try while its settings are the same', async () => {
    const onCreate = vi.fn();
    await refusedOnce([], onCreate);
    onCreate.mockResolvedValueOnce(onAddress('src-new'));
    expect(await create(onCreate, 2)).toEqual({ existingId: 'src-new' });
    expect(await screen.findByText('secret-of-prod')).toBeTruthy();
  });

  it('replaces the source of the first try when its verification changed', async () => {
    const onCreate = vi.fn();
    await refusedOnce([], onCreate);
    goTo('Source');
    fireEvent.click(screen.getByText('HMAC-SHA256'));
    fireEvent.change(screen.getByLabelText(/Signature header/), { target: { value: 'X-Sig' } });
    goTo('Review');
    expect(screen.getByText('HMAC-SHA256, generated secret')).toBeTruthy();

    // The old source goes, and the new one is refused: the next try has nothing to replace.
    onCreate.mockResolvedValueOnce({ ok: false, error: 'No.', removedSource: 'src-new' });
    const changed = {
      newName: 'prod',
      provider: 'generic',
      config: { verification: { method: 'hmac_sha256', header: 'X-Sig', encoding: 'hex' } },
    };
    expect(await create(onCreate, 2)).toEqual({ ...changed, replaces: 'src-new' });
    await screen.findByText('No.');
    onCreate.mockResolvedValueOnce({ ...onAddress('src-2nd'), secret: 'secret-of-2nd' });
    expect(await create(onCreate, 3)).toEqual(changed);
    expect(await screen.findByText('secret-of-2nd')).toBeTruthy();
  });

  it('shows the secret of a new source only beside that source', async () => {
    const onCreate = vi.fn();
    await refusedOnce([GENERIC], onCreate);
    goTo('Source');
    fireEvent.click(screen.getByRole('radio', { name: 'linear' }));
    fireEvent.change(await screen.findByRole('textbox', { name: 'Event type' }), {
      target: { value: 'issue.created' },
    });
    goTo('Review');
    onCreate.mockResolvedValueOnce(onAddress(GENERIC.id));
    expect(await create(onCreate, 2)).toEqual({ existingId: GENERIC.id });
    expect(await screen.findByText(onAddress(GENERIC.id).endpoint)).toBeTruthy();
    expect(screen.queryByText('secret-of-prod')).toBeNull();
  });
});

describe('shared steps', () => {
  const state = {
    ...initialState(TRIGGER_KINDS.webhook, CONTEXT.sources),
    name: 'github-push',
    agentTypeId: 'at-1',
  };
  const shared = {
    state,
    patch: vi.fn(),
    context: CONTEXT,
    definition: TRIGGER_KINDS.webhook,
    error: null,
  };

  it('asks the target step one question: which agent', () => {
    render(<StepTarget {...shared} />);
    expect(screen.getByText('Agent to run')).toBeTruthy();
    // Capacity is a rule about the queue, so it lives on Delivery with the
    // other two bounds rather than beside the agent picker.
    expect(screen.queryByText('Max parallel runs')).toBeNull();
    expect(screen.queryByText('Capacity')).toBeNull();
  });

  it('gathers all three queue bounds on the delivery step, capacity first', () => {
    render(<StepDelivery {...shared} />);
    expect(screen.getByText('Capacity')).toBeTruthy();
    expect(screen.getByText('Max parallel runs')).toBeTruthy();
    expect(screen.getByText('Queue size')).toBeTruthy();
    expect(screen.getByText('Time to start')).toBeTruthy();
    expect(screen.getByText('Suppress duplicates')).toBeTruthy();
  });

  it('summarises the three bounds as one sentence', () => {
    render(<StepDelivery {...shared} />);
    const summary = screen.getByText(/more wait in order/);
    expect(summary.textContent).toBe(
      'Up to 4 runs at once. Up to 32 more wait in order, and each has 30 seconds to start once admitted.',
    );
  });

  it('offers coalescing to a webhook that waits', () => {
    render(<StepDelivery {...shared} />);
    expect(screen.getByText('Coalesce events')).toBeTruthy();
  });

  it('shows the key and window only when coalescing is on', () => {
    const { rerender } = render(<StepDelivery {...shared} />);
    expect(screen.queryByLabelText('Key')).toBeNull();
    rerender(<StepDelivery {...shared} state={{ ...state, coalesceEnabled: true }} />);
    expect(screen.getByLabelText('Key')).toBeTruthy();
    expect(screen.getByLabelText('Window')).toBeTruthy();
  });

  it('hides coalescing unless overflow is wait', () => {
    render(<StepDelivery {...shared} state={{ ...state, overflow: 'replace' }} />);
    expect(screen.queryByText('Coalesce events')).toBeNull();
  });

  it('offers coalescing to a chat command, keyed on the conversation in the example', () => {
    render(
      <StepDelivery
        {...shared}
        definition={TRIGGER_KINDS.chat}
        state={{ ...state, eventType: 'mention', coalesceEnabled: true }}
      />,
    );
    expect(screen.getByLabelText('Key')).toHaveAttribute(
      'placeholder',
      '{{ conversation.id }}:{{ thread.id }}',
    );
  });

  it('keys a direct message example on the conversation alone', () => {
    render(
      <StepDelivery
        {...shared}
        definition={TRIGGER_KINDS.chat}
        state={{ ...state, eventType: 'direct_message', coalesceEnabled: true }}
      />,
    );
    expect(screen.getByLabelText('Key')).toHaveAttribute('placeholder', '{{ conversation.id }}');
  });

  it('shows coalescing on the review step for a chat command', () => {
    render(<StepReview {...shared} definition={TRIGGER_KINDS.chat} />);
    expect(screen.getByText('Coalescing')).toBeTruthy();
  });

  it('hides coalescing for scheduled and manual triggers', () => {
    render(<StepDelivery {...shared} definition={TRIGGER_KINDS.scheduled} />);
    expect(screen.queryByText('Coalesce events')).toBeNull();
  });

  it('hides the queue depth when nothing queues', () => {
    render(<StepDelivery {...shared} state={{ ...state, overflow: 'refuse' }} />);
    expect(screen.queryByText('Max queued deliveries')).toBeNull();
  });

  it('says on the review step that every run is checked against the agent grants', () => {
    render(<StepReview {...shared} />);
    expect(screen.getByText(/checked against that agent's grants/)).toBeTruthy();
  });

  it('keeps the steps rail to the steps, with no note under them', () => {
    renderWizard('webhook');
    expect(screen.queryByText('Policy-checked')).toBeNull();
  });

  it('marks each source with the mark of its provider', () => {
    const github = CONTEXT.sources[0]!;
    renderWizard('webhook', [github, GENERIC]);
    const mark = (name: string) =>
      screen.getByRole('radio', { name }).closest('[data-slot="radio-card"]')!.querySelector('svg')!
        .innerHTML;
    expect(mark(github.name)).not.toBe(mark(GENERIC.name));
  });

  it('renders the review step, including a create error', () => {
    render(<StepReview {...shared} error="source already exists" />);
    expect(screen.getByText('source already exists')).toBeTruthy();
    // The overlap row follows its controls into the Delivery group.
    expect(screen.getByText('Up to 4 at once, then wait')).toBeTruthy();
  });
});

describe('let keelgate choose', () => {
  it.each([
    ['chat', true],
    ['webhook', true],
    ['event', true],
    ['scheduled', true],
    ['manual', true],
  ] as const)('loads routing options for a %s trigger: %s', (kind, routed) => {
    render(
      <TriggerWizard
        initialKind={kind}
        agents={CONTEXT.agents}
        sources={CONTEXT.sources}
        ingestHost={CONTEXT.ingestHost}
        allowRouting
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(routingOptions.useRoutingOptions).toHaveBeenLastCalledWith(routed, undefined);
  });

  it('asks for the candidates of the factory it is opened from', () => {
    render(
      <TriggerWizard
        initialKind="webhook"
        agents={CONTEXT.agents}
        sources={CONTEXT.sources}
        ingestHost={CONTEXT.ingestHost}
        allowRouting
        factoryId="f-1"
        onCreate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(routingOptions.useRoutingOptions).toHaveBeenLastCalledWith(true, 'f-1');
  });

  const routingContext = (models: { id: string; name: string }[]): WizardContext => ({
    ...CONTEXT,
    routing: {
      candidates: {
        status: 'ready',
        items: [
          {
            id: 'at-1',
            slug: 'coder',
            name: 'Coder',
            description: 'Implements a change from an issue and opens a pull request for it.',
            runnable: true,
          },
          {
            id: 'at-2',
            slug: 'billing',
            name: 'Billing',
            description: 'Reconciles invoices against usage and raises disputes.',
            runnable: false,
            reason: 'you do not hold agent:billing:run',
          },
          {
            id: 'at-3',
            slug: 'assistant',
            name: 'Assistant',
            description: '',
            identityMode: 'delegated',
            runnable: false,
            reason: 'delegated agents act for the person who runs them',
          },
        ],
      },
      chatModels: { status: 'ready', items: [{ id: 'openai/mini', name: 'Mini' }] },
      models: { status: 'ready', items: models },
    },
  });
  const base = { ...initialState(TRIGGER_KINDS.webhook, CONTEXT.sources), name: 'route' };
  const props = (context: WizardContext, mode: 'one' | 'decision') => ({
    state: { ...base, routing: { ...base.routing, mode } },
    patch: vi.fn(),
    context,
    definition: TRIGGER_KINDS.webhook,
    error: null,
  });

  it('keeps the one-agent picker under the mode choice', () => {
    render(
      <StepTarget {...props(routingContext([{ id: 'liquid/d1', name: 'Liquid d1' }]), 'one')} />,
    );
    expect(screen.getByRole('radio', { name: /One agent/ })).toBeTruthy();
    expect(screen.getByText('Agent to run')).toBeTruthy();
  });

  it('lists the candidates with the reason a disabled one cannot be picked', () => {
    render(
      <StepTarget
        {...props(routingContext([{ id: 'liquid/d1', name: 'Liquid d1' }]), 'decision')}
      />,
    );
    expect(screen.getByText('Candidate agents')).toBeTruthy();
    expect(screen.getByText('Cannot be picked: you do not hold agent:billing:run.')).toBeTruthy();
    expect(
      screen.getByText('Cannot be picked: delegated agents act for the person who runs them.'),
    ).toBeTruthy();
    expect(screen.getByRole('checkbox', { name: 'Coder' })).toBeEnabled();
    expect(screen.getByRole('checkbox', { name: 'Billing' })).toBeDisabled();
    expect(screen.getByText('Liquid d1')).toBeTruthy();
  });

  it.each([
    ['checkbox', () => screen.getByRole('checkbox', { name: 'Coder' })],
    ['card', () => screen.getByText('Coder')],
  ])('selects a candidate once when its %s is clicked', (_, target) => {
    const p = props(routingContext([{ id: 'liquid/d1', name: 'Liquid d1' }]), 'decision');
    render(<StepTarget {...p} />);
    fireEvent.click(target());
    expect(p.patch).toHaveBeenCalledTimes(1);
    expect(p.patch).toHaveBeenCalledWith({
      routing: expect.objectContaining({ candidateIds: ['at-1'] }),
    });
  });

  it('hides the routing settings when no decision model is enabled', () => {
    render(<StepTarget {...props(routingContext([]), 'decision')} />);
    expect(screen.getByText('No decision model is offered to you yet.')).toBeTruthy();
    expect(screen.queryByText('Candidate agents')).toBeNull();
    expect(screen.queryByText('Confidence')).toBeNull();
  });

  it('offers one agent only when routing is not offered', () => {
    render(<StepTarget {...props(CONTEXT, 'decision')} />);
    expect(screen.queryByText('A decision model chooses')).toBeNull();
    expect(screen.getByText('Agent to run')).toBeTruthy();
  });

  it.each([
    ['mention', '{{ conversation.id }}:{{ thread.id }}'],
    ['direct_message', '{{ conversation.id }}'],
  ])('suggests the chat join key for a %s', (eventType, example) => {
    const chat = initialState(TRIGGER_KINDS.chat, []);
    render(
      <StepTarget
        {...props(routingContext([{ id: 'liquid/d1', name: 'Liquid d1' }]), 'decision')}
        state={{ ...chat, eventType, routing: { ...chat.routing, mode: 'decision' } }}
        definition={TRIGGER_KINDS.chat}
      />,
    );
    expect(screen.getByLabelText('Join key')).toHaveAttribute('placeholder', example);
  });

  it('cannot pick an agent that is started by people, and says why in words', () => {
    const agent = {
      ...CONTEXT.agents[0]!,
      id: 'a1',
      name: 'Helper',
      identityMode: 'delegated' as const,
    };
    render(<StepTarget {...props({ ...CONTEXT, agents: [agent] }, 'one')} />);
    expect(screen.getByRole('radio', { name: 'Helper' })).toBeDisabled();
    expect(screen.getByText('Delegated, started by people')).toBeTruthy();
  });

  it('reviews the candidates and settings of a routed trigger', () => {
    const context = routingContext([{ id: 'liquid/d1', name: 'Liquid d1' }]);
    render(
      <StepReview
        {...props(context, 'decision')}
        state={{
          ...base,
          routing: {
            ...base.routing,
            mode: 'decision',
            candidateIds: ['at-1', 'at-2'],
            modelId: 'liquid/d1',
            fallbackId: 'at-1',
          },
        }}
      />,
    );
    expect(screen.getByText('Coder, Billing')).toBeTruthy();
    expect(screen.getByText('Send to Coder')).toBeTruthy();
  });
});

describe('manual kind', () => {
  it('asks a choice for its choices and creates the trigger with them', async () => {
    const onCreate = vi.fn().mockResolvedValue({ ok: true, triggerId: 'trg-1' });
    renderWizard('manual', [], onCreate);
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'deploy' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Deploy to {{ var.env }}';
    fireEvent.input(prompt);
    fireEvent.change(screen.getByLabelText('Field 1 label'), { target: { value: 'Env' } });
    fireEvent.click(screen.getByRole('button', { name: 'Choice' }));

    const next = () => screen.getByRole('button', { name: /Continue/ });
    expect(screen.getByText('Enter the choices of Env.')).toBeTruthy();
    expect(next()).toBeDisabled();
    fireEvent.change(screen.getByLabelText(/Choices/), {
      target: { value: 'staging\nproduction' },
    });
    fireEvent.click(next());
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(next());
    fireEvent.click(next());
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));
    expect(onCreate).toHaveBeenCalledWith(
      expect.objectContaining({
        manualInputs: [
          {
            name: 'env',
            label: 'Env',
            type: 'choice',
            required: false,
            choices: ['staging', 'production'],
          },
        ],
      }),
    );
    expect(await screen.findByText('Trigger created')).toBeTruthy();
  });
});

describe('closing the wizard', () => {
  it.each(Object.keys(TRIGGER_KINDS) as ConsoleKind[])(
    'asks about nothing on a %s trigger nobody typed in',
    async (kind) => {
      renderWizard(kind, [...CONTEXT.sources, SLACK]);
      await screen.findAllByRole('textbox');
      await waitFor(() =>
        expect(
          api.fetchProviderFields.mock.settledResults.every((r) => r.type !== 'incomplete'),
        ).toBe(true),
      );
      fireEvent.click(screen.getByRole('button', { name: 'Close New trigger' }));
      expect(screen.queryByText('Discard your changes?')).toBeNull();
    },
  );

  it('stays open while the trigger is created', async () => {
    let answer = (_: unknown) => {};
    const onCreate = vi.fn(() => new Promise((resolve) => (answer = resolve)));
    const onClose = vi.fn();
    render(
      <StaticPermissionsProvider scopes={[]}>
        <TriggerWizard
          initialKind="scheduled"
          agents={CONTEXT.agents}
          sources={[]}
          ingestHost={CONTEXT.ingestHost}
          onCreate={onCreate as never}
          onClose={onClose}
        />
      </StaticPermissionsProvider>,
    );
    fireEvent.change(screen.getByLabelText(/Trigger name/), { target: { value: 'nightly' } });
    const prompt = screen.getByRole('textbox', { name: 'Prompt' });
    prompt.textContent = 'Report';
    fireEvent.input(prompt);
    fireEvent.click(screen.getByRole('button', { name: /Continue/ }));
    fireEvent.click(screen.getByRole('radio', { name: 'Coder' }));
    fireEvent.click(screen.getByRole('button', { name: /Continue/ }));
    fireEvent.click(screen.getByRole('button', { name: /Continue/ }));
    fireEvent.click(screen.getByRole('button', { name: /Create trigger/ }));

    const close = screen.getByRole('button', { name: 'Close New trigger' });
    fireEvent.click(close);
    expect(screen.queryByText('Discard your changes?')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    await act(async () => answer({ ok: true, triggerId: 'trg-1' }));
    expect(await screen.findByText('Trigger created')).toBeTruthy();
    fireEvent.click(close);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('asks before it drops a name', async () => {
    renderWizard('manual');
    const [name] = await screen.findAllByRole('textbox');
    fireEvent.change(name!, { target: { value: 'Deploy' } });
    fireEvent.click(screen.getByRole('button', { name: 'Close New trigger' }));
    expect(await screen.findByText('Discard your changes?')).toBeTruthy();
  });
});
