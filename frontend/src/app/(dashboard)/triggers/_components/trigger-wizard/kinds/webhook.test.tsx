import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';

import { chatKind, webhookKind } from './webhook';
import { initialState } from '../wizard-state';
import { NEW_SOURCE } from '../types';
import { EMPTY_GENERIC_DRAFT } from '../../../_lib/generic-source';
import { ALERT_DOCUMENT_EXAMPLE } from '../../../_lib/alert-source';
import type { TriggerWizardSource, WizardContext } from '../types';

const CONTEXT: WizardContext = {
  agents: [{ id: 'at-1', slug: 'coder', name: 'Coder' }],
  sources: [
    { id: 'src-1', name: 'prod-alertmanager', provider: 'alertmanager', category: 'alert' },
  ],
  ingestHost: 'local.keelgate.evoelsewhere.asia:8443',
};

const GITHUB_SOURCE: TriggerWizardSource = {
  id: 'src-7',
  name: 'github-example-org',
  provider: 'github',
  category: 'webhook',
  integration: 'github-example-org',
};

function renderDone(props: { endpoint?: string; secret?: string }) {
  const state = initialState(webhookKind, CONTEXT.sources);
  const DoneContent = webhookKind.doneContent;
  return render(<DoneContent state={state} context={CONTEXT} triggerId="trg-1" {...props} />);
}

describe('webhook DoneContent', () => {
  it('shows the required application/json content type beside a new source secret', () => {
    renderDone({ endpoint: 'https://keelgate.test/api/v1/webhooks/src-1', secret: 'whsec_abc' });
    expect(screen.getByText('application/json')).toBeInTheDocument();
    expect(screen.getByText(/content type/, { selector: 'span' })).toBeInTheDocument();
  });

  it('shows the content type when reusing an existing source without a secret', () => {
    renderDone({ endpoint: 'https://keelgate.test/api/v1/webhooks/src-1' });
    expect(screen.getByText('application/json')).toBeInTheDocument();
  });

  it('names no provider in its own wording', () => {
    renderDone({ endpoint: 'https://keelgate.test/api/v1/webhooks/src-1', secret: 'whsec_abc' });
    expect(screen.queryByText(/Slack/)).toBeNull();
  });

  it('renders nothing without an endpoint', () => {
    const { container } = renderDone({});
    expect(container).toBeEmptyDOMElement();
  });
  it('says a pasted generic secret verifies deliveries, and shows none', () => {
    const state = {
      ...initialState(webhookKind, CONTEXT.sources),
      sourceChoice: NEW_SOURCE,
      newSourceProvider: 'generic',
      newSourceGeneric: {
        ...EMPTY_GENERIC_DRAFT,
        method: 'hmac_sha256' as const,
        secretChoice: 'paste' as const,
      },
    };
    const DoneContent = webhookKind.doneContent;
    render(
      <DoneContent
        state={state}
        context={CONTEXT}
        triggerId="trg-1"
        endpoint="https://keelgate.test/api/v1/webhooks/src-1"
      />,
    );
    expect(screen.getByText(/verified with the secret you pasted/)).toBeInTheDocument();
    expect(screen.queryByText(/shown when the source was created/)).toBeNull();
  });
});

const CHAT_PATHS = [
  'text',
  'platform',
  'user.id',
  'conversation.id',
  'thread.id',
  'workspace.id',
  'meta.event_type',
  'meta.delivery_id',
  'meta.source',
];

const SLACK_SOURCE: TriggerWizardSource = {
  id: 'src-9',
  name: 'slack-example-org',
  provider: 'slack',
  category: 'chat',
  integration: 'slack-example-org',
};

describe('DoneContent of an Integration source', () => {
  it.each([
    ['webhook', webhookKind, GITHUB_SOURCE, [], [/application\/json/, /webhook settings/]],
    [
      'chat',
      chatKind,
      SLACK_SOURCE,
      [/Invite the bot to the channels/],
      [/Event Subscriptions/, /secret/],
    ],
  ])(
    'links the %s source to its Integration and asks for no URL or secret',
    (_name, kind, source, shown, absent) => {
      const DoneContent = kind.doneContent;
      const endpoint = `https://keelgate.test/api/v1/webhooks/${source.id}`;
      render(
        <DoneContent
          state={{ ...initialState(kind, [source]), sourceChoice: source.id }}
          context={{ ...CONTEXT, sources: [source] }}
          triggerId="trg-1"
          endpoint={endpoint}
        />,
      );
      expect(screen.getByRole('link', { name: `Open ${source.name}` })).toHaveAttribute(
        'href',
        `/integrations/${source.integration}`,
      );
      expect(screen.queryByText(endpoint)).toBeNull();
      for (const text of shown) expect(screen.getByText(text)).toBeInTheDocument();
      for (const text of absent) expect(screen.queryByText(text)).toBeNull();
    },
  );
});

describe('chat DoneContent', () => {
  const DoneContent = chatKind.doneContent;

  it('renders nothing without an endpoint', () => {
    const { container } = render(
      <DoneContent state={initialState(chatKind, [])} context={CONTEXT} triggerId="trg-1" />,
    );
    expect(container).toBeEmptyDOMElement();
  });
});

describe('chat validation, review and draft', () => {
  const validate = chatKind.steps[0]!.validate;
  const ready = {
    ...initialState(chatKind, [SLACK_SOURCE]),
    name: 'ask',
    promptTemplate: 'Answer {{ text }}',
    eventFields: CHAT_PATHS,
  };

  it('asks for the message to listen for', () => {
    expect(validate(ready, CONTEXT)).toEqual({
      valid: false,
      hint: 'Choose the message this trigger listens for.',
    });
    expect(validate({ ...ready, eventType: 'mention' }, CONTEXT).valid).toBe(true);
  });

  it('waits for the message fields before it lets the step pass', () => {
    expect(validate({ ...ready, eventType: 'mention', eventFields: null }, CONTEXT)).toEqual({
      valid: false,
      hint: 'Loading the message fields…',
    });
    expect(
      validate(
        { ...ready, eventType: 'mention', eventFields: null, eventFieldsFailed: true },
        CONTEXT,
      ),
    ).toEqual({
      valid: false,
      hint: 'Could not load the message fields. Close the wizard and open it again to retry.',
    });
  });

  it('names the first placeholder or filter field that is not a chat field', () => {
    const at = (overrides: Partial<typeof ready>) =>
      validate({ ...ready, eventType: 'mention', ...overrides }, CONTEXT);
    expect(at({ promptTemplate: 'Answer {{ event.text }}' })).toEqual({
      valid: false,
      hint: 'event.text is not a field of this message. Use one listed under Insert field.',
    });
    // A parent renders every key under it, so the backend refuses it too.
    expect(at({ promptTemplate: 'From {{ user }}' }).hint).toMatch(/^user is not a field/);
    expect(at({ filters: [{ field: 'channel', values: 'C1' }] }).hint).toMatch(
      /^channel is not a field/,
    );
    expect(
      at({
        promptTemplate: '{{ text }} {{user.id}} {{ meta.event_type }}',
        filters: [{ field: 'conversation.id', values: 'C1' }],
      }).valid,
    ).toBe(true);
  });

  it('never checks a webhook trigger against the chat fields', () => {
    const webhook = webhookKind.steps[0]!.validate;
    expect(
      webhook(
        {
          ...initialState(webhookKind, CONTEXT.sources),
          name: 'gh',
          eventType: 'push',
          promptTemplate: '{{ anything.at.all }}',
        },
        CONTEXT,
      ).valid,
    ).toBe(true);
  });

  it('asks for a source when none is chosen', () => {
    expect(validate({ ...ready, sourceChoice: '' }, CONTEXT)).toEqual({
      valid: false,
      hint: 'Choose where messages come from.',
    });
  });

  it('shows the event by its label on review', () => {
    const rows = chatKind.summarize({ ...ready, eventType: 'direct_message' }, CONTEXT);
    expect(rows).toEqual(expect.arrayContaining([{ key: 'Event', value: 'Direct message' }]));
  });

  it('puts sender ids on the draft', () => {
    expect(
      chatKind.draftPatch({
        ...ready,
        eventType: 'mention',
        senders: { ids: 'U012AB3CD U045EF6GH', roles: [] },
      }).senderRestriction,
    ).toEqual({ ids: ['U012AB3CD', 'U045EF6GH'], roles: [] });
  });

  it('gives a conversation key example per event', () => {
    expect(chatKind.coalesceKeyExample?.('mention')).toBe('{{ conversation.id }}:{{ thread.id }}');
    expect(chatKind.coalesceKeyExample?.('direct_message')).toBe('{{ conversation.id }}');
    expect(webhookKind.coalesceKeyExample).toBeUndefined();
  });
});

describe('webhook validation and draft', () => {
  const validate = webhookKind.steps[0]!.validate;
  const ready = {
    ...initialState(webhookKind, CONTEXT.sources),
    name: 'gh',
    promptTemplate: 'go',
  };

  it('requires an event type', () => {
    expect(validate(ready, CONTEXT)).toEqual({
      valid: false,
      hint: 'Choose the event this trigger listens for.',
    });
    expect(validate({ ...ready, eventType: 'push' }, CONTEXT).valid).toBe(true);
  });

  it('puts the sender restriction on the draft only when something is set', () => {
    expect(webhookKind.draftPatch({ ...ready, eventType: 'push' })).not.toHaveProperty(
      'senderRestriction',
    );
    expect(
      webhookKind.draftPatch({
        ...ready,
        eventType: 'push',
        senders: { ids: 'octocat, hubot octocat', roles: ['MEMBER'] },
      }).senderRestriction,
    ).toEqual({ ids: ['octocat', 'hubot'], roles: ['MEMBER'] });
  });

  it('splits is and contains rows between the two filter maps', () => {
    const patch = webhookKind.draftPatch({
      ...ready,
      eventType: 'issue_comment',
      filters: [
        { field: 'action', values: 'created' },
        { field: 'comment.body', operator: 'contains', values: '@keelgate-agent' },
      ],
    });
    expect(patch.matchCondition).toEqual({ action: ['created'] });
    expect(patch.matchContains).toEqual({ 'comment.body': ['@keelgate-agent'] });
  });

  it('never sends a signing secret for a provider that generates one', () => {
    const alerts = {
      ...ready,
      eventType: 'alert.firing',
      sourceChoice: NEW_SOURCE,
      newSourceName: 'prod alerts',
      newSourceProvider: 'alertmanager',
      newSourceSecret: 'left over',
    };
    expect(webhookKind.draftPatch(alerts).source).toEqual({
      newName: 'prod alerts',
      provider: 'alertmanager',
    });
  });

  it('summarises the senders for review', () => {
    const rows = webhookKind.summarize(
      { ...ready, eventType: 'push', senders: { ids: '', roles: ['OWNER'] } },
      CONTEXT,
    );
    expect(rows).toEqual(expect.arrayContaining([{ key: 'Senders', value: 'OWNER', mono: true }]));
  });

  it('carries a new generic source’s event id onto the draft and the review', () => {
    const generic = {
      ...ready,
      eventType: 'alert.firing',
      sourceChoice: NEW_SOURCE,
      newSourceName: 'tracker',
      newSourceProvider: 'generic',
      newSourceGeneric: {
        ...EMPTY_GENERIC_DRAFT,
        method: 'bearer' as const,
        eventIdLocation: 'path' as const,
        eventIdKey: ' event.id ',
      },
    };
    expect(webhookKind.draftPatch(generic).source).toEqual({
      newName: 'tracker',
      provider: 'generic',
      config: { verification: { method: 'bearer' }, event_id: { path: 'event.id' } },
    });
    expect(webhookKind.summarize(generic, CONTEXT)).toEqual(
      expect.arrayContaining([{ key: 'Event id', value: 'field event.id', mono: true }]),
    );
    // Without the setting the review says nothing about it.
    expect(
      webhookKind.summarize({ ...generic, newSourceGeneric: EMPTY_GENERIC_DRAFT }, CONTEXT),
    ).not.toEqual(expect.arrayContaining([expect.objectContaining({ key: 'Event id' })]));
  });
});

describe('an alert source', () => {
  const alertState = {
    ...initialState(webhookKind, CONTEXT.sources),
    name: 'answer-alerts',
    sourceChoice: NEW_SOURCE,
    newSourceName: 'datadog-prod',
    newSourceProvider: 'alert',
    eventType: 'alert.firing',
    promptTemplate: 'Look into {{ alert.title }}.',
    // Left over from a generic source that was set up first.
    newSourceGeneric: {
      ...EMPTY_GENERIC_DRAFT,
      method: 'bearer' as const,
      eventLocation: 'path' as const,
      eventKey: '',
      attribution: { ...EMPTY_GENERIC_DRAFT.attribution, links: [{ label: '', url: '' }] },
    },
  };

  it('starts the webhook kind on an alert source', () => {
    expect(initialState(webhookKind, CONTEXT.sources).sourceChoice).toBe('src-1');
    expect(initialState(chatKind, CONTEXT.sources).sourceChoice).toBe('');
  });

  it('is created with its verification alone, whatever a generic draft left behind', () => {
    expect(webhookKind.steps[0]!.validate(alertState, CONTEXT).valid).toBe(true);
    expect(webhookKind.draftPatch(alertState)).toMatchObject({
      source: {
        newName: 'datadog-prod',
        provider: 'alert',
        config: { verification: { method: 'bearer' } },
      },
      eventType: 'alert.firing',
    });
    expect(webhookKind.draftPatch(alertState).source).not.toHaveProperty('config.event_type');
    expect(webhookKind.draftPatch(alertState).source).not.toHaveProperty('config.attribution');
  });

  it('shows a document that holds what the API requires', () => {
    const { alert } = JSON.parse(ALERT_DOCUMENT_EXAMPLE) as { alert: Record<string, string> };
    expect(alert).toMatchObject({
      status: 'firing',
      key: expect.any(String),
      title: expect.any(String),
    });
  });
});

const GOOGLE_DRAFT = {
  ...EMPTY_GENERIC_DRAFT,
  method: 'google_id_token' as const,
  audience: ' orders-events ',
  serviceAccount: 'push@my-project.iam.gserviceaccount.com',
  eventIdLocation: 'path' as const,
  eventIdKey: 'message.messageId',
};

const GOOGLE_CONFIG = {
  verification: {
    method: 'google_id_token',
    audience: 'orders-events',
    service_account: 'push@my-project.iam.gserviceaccount.com',
  },
  event_id: { path: 'message.messageId' },
};

describe.each(['generic', 'alert'])('a new %s source verified by a Google ID token', (provider) => {
  const state = {
    ...initialState(webhookKind, CONTEXT.sources),
    name: 'on-push',
    sourceChoice: NEW_SOURCE,
    newSourceName: 'orders',
    newSourceProvider: provider,
    newSourceGeneric: GOOGLE_DRAFT,
    newSourceSecret: 'left over',
    eventType: 'webhook',
    promptTemplate: 'go',
  };
  const validate = webhookKind.steps[0]!.validate;

  it.each([
    ['audience', { audience: ' ' }, 'Give the audience your sender puts in its token.'],
    ['service account', { serviceAccount: '' }, /Name the sender's service account/],
    [
      'account of a person',
      { serviceAccount: 'someone@example.com' },
      /Name the sender's service account/,
    ],
    ['event id location', { eventIdLocation: 'none' as const }, /Say where the id of each event/],
    ['event id field', { eventIdKey: '' }, /Name the event id field/],
  ])('does not go on without the %s', (_, missing, hint) => {
    expect(validate(state, CONTEXT).valid).toBe(true);
    const result = validate(
      { ...state, newSourceGeneric: { ...GOOGLE_DRAFT, ...missing } },
      CONTEXT,
    );
    expect(result.valid).toBe(false);
    expect(result.hint).toMatch(hint);
  });

  it('is created with the audience and the account, and no secret', () => {
    expect(webhookKind.draftPatch(state).source).toEqual({
      newName: 'orders',
      provider,
      config: GOOGLE_CONFIG,
    });
  });

  it('is reviewed as a Google ID token, naming no secret', () => {
    const rows = webhookKind.summarize(state, CONTEXT);
    expect(rows).toContainEqual({ key: 'Verification', value: 'Google ID token' });
    expect(JSON.stringify(rows)).not.toMatch(/secret/i);
  });

  it('ends on the address, the audience and the account', () => {
    const DoneContent = webhookKind.doneContent;
    const endpoint = 'https://keelgate.test/api/v1/webhooks/src-1';
    const { container } = render(
      <DoneContent state={state} context={CONTEXT} triggerId="trg-1" endpoint={endpoint} />,
    );
    expect(screen.getByText(endpoint)).toBeInTheDocument();
    expect(screen.getByText('orders-events')).toBeInTheDocument();
    expect(screen.getByText(GOOGLE_DRAFT.serviceAccount)).toBeInTheDocument();
    expect(container).not.toHaveTextContent(/secret/i);
  });
});

describe('a trigger on an existing Google ID token source', () => {
  const source: TriggerWizardSource = {
    id: 'src-g',
    name: 'orders',
    provider: 'generic',
    category: 'webhook',
    config: GOOGLE_CONFIG,
  };

  it('ends without speaking of a secret', () => {
    const DoneContent = webhookKind.doneContent;
    const { container } = render(
      <DoneContent
        state={{ ...initialState(webhookKind, [source]), sourceChoice: source.id }}
        context={{ ...CONTEXT, sources: [source] }}
        triggerId="trg-1"
        endpoint="https://keelgate.test/api/v1/webhooks/src-g"
      />,
    );
    expect(screen.getByText('orders-events')).toBeInTheDocument();
    expect(container).not.toHaveTextContent(/secret/i);
  });
});
