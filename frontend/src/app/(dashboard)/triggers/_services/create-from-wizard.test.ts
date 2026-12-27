import { beforeEach, describe, expect, it, vi } from 'vitest';

import { createFromWizardDraft } from './create-from-wizard';
import { createSource, createTrigger, errorMessageOf } from './triggers-api';
import { deleteUnusedSource } from './delete-unused-source';
import type { TriggerDraft } from '../_components/trigger-wizard';

vi.mock('./triggers-api', async (original) => ({
  errorMessageOf: (await original<typeof import('./triggers-api')>()).errorMessageOf,
  createSource: vi.fn(),
  createTrigger: vi.fn(),
}));
vi.mock('./delete-unused-source', () => ({ deleteUnusedSource: vi.fn() }));

const mockRemove = vi.mocked(deleteUnusedSource);
const mockCreateSource = vi.mocked(createSource);
const mockCreateTrigger = vi.mocked(createTrigger);

const OPTIONS = { ingestHost: 'api.example.com' };

function draft(overrides: Partial<TriggerDraft> = {}): TriggerDraft {
  return {
    kind: 'webhook',
    name: 'gh-push',
    promptTemplate: 'Review {{ push.branch }}',
    source: { existingId: 'src-1' },
    eventType: 'push',
    targetKind: 'agent',
    agentTypeId: 'at-1',
    maxParallel: 4,
    overflow: 'wait',
    maxQueueDepth: 32,
    timeoutSeconds: 30,
    dedupeEnabled: true,
    autopauseEnabled: true,
    runAgainOnLoss: false,
    ...overrides,
  };
}

function trigger(id = 't1') {
  return { trigger: { id }, error: null };
}

beforeEach(() => {
  vi.resetAllMocks();
  mockCreateTrigger.mockResolvedValue(trigger() as never);
});

describe('the factory of a trigger', () => {
  it('is sent with a message, which starts no agent', async () => {
    const message = { channel: 'slack' as const, integration: 'team', slack_channel: 'C0123ABCD' };
    await createFromWizardDraft(
      draft({ targetKind: 'message', agentTypeId: '', message, factoryId: 'f-1' }),
      OPTIONS,
    );
    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ target_kind: 'message', message, factory_id: 'f-1' }),
    );
  });
});

describe('webhook drafts', () => {
  it('uses an existing source without creating one', async () => {
    const result = await createFromWizardDraft(draft(), OPTIONS);

    expect(mockCreateSource).not.toHaveBeenCalled();
    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ source_id: 'src-1', event_type: 'push' }),
    );
    expect(result).toEqual({
      ok: true,
      triggerId: 't1',
      sourceId: 'src-1',
      endpoint: 'https://api.example.com/api/v1/webhooks/src-1',
    });
  });

  it("sends a new generic source's config and pasted secret", async () => {
    mockCreateSource.mockResolvedValue({ source: { id: 'src-9' }, error: null } as never);
    const config = { verification: { method: 'standard_webhooks' } };
    await createFromWizardDraft(
      draft({
        source: { newName: 'linear', provider: 'generic', config, signingSecret: 'whsec_x' },
      }),
      OPTIONS,
    );
    expect(mockCreateSource).toHaveBeenCalledWith({
      name: 'linear',
      provider: 'generic',
      config,
      signing_secret: 'whsec_x',
    });
  });

  it('sends the sender restriction when the draft carries one, and omits it otherwise', async () => {
    await createFromWizardDraft(
      draft({ senderRestriction: { ids: ['octocat'], roles: ['MEMBER'] } }),
      OPTIONS,
    );
    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({
        sender_restriction: { ids: ['octocat'], roles: ['MEMBER'] },
      }),
    );

    await createFromWizardDraft(draft(), OPTIONS);
    expect(mockCreateTrigger.mock.calls[1]?.[0]).not.toHaveProperty('sender_restriction');
  });

  it('sends coalesce for a webhook draft that carries it, and omits it otherwise', async () => {
    await createFromWizardDraft(
      draft({ coalesce: { key: '{{ pr.number }}', windowSeconds: 30 } }),
      OPTIONS,
    );
    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ coalesce: { key: '{{ pr.number }}', window_seconds: 30 } }),
    );

    await createFromWizardDraft(draft(), OPTIONS);
    expect(mockCreateTrigger.mock.calls[1]?.[0]).not.toHaveProperty('coalesce');
  });

  it('never sends coalesce for a scheduled or manual draft', async () => {
    const coalesce = { key: 'k', windowSeconds: 30 };
    await createFromWizardDraft(
      draft({
        kind: 'scheduled',
        source: undefined,
        eventType: undefined,
        coalesce,
        schedule: { cronExpression: '0 2 * * *', timezone: 'UTC', catchUp: false },
      }),
      OPTIONS,
    );
    await createFromWizardDraft(
      draft({ kind: 'manual', source: undefined, eventType: undefined, coalesce }),
      OPTIONS,
    );
    expect(mockCreateTrigger.mock.calls[0]?.[0]).not.toHaveProperty('coalesce');
    expect(mockCreateTrigger.mock.calls[1]?.[0]).not.toHaveProperty('coalesce');
  });

  it('creates the source first, and passes its one-time secret through', async () => {
    mockCreateSource.mockResolvedValue({
      source: { id: 'src-new', secret: 'whsec_abc' },
      error: null,
    } as never);

    const result = await createFromWizardDraft(
      draft({ source: { newName: 'prod-alertmanager', provider: 'alertmanager' } }),
      OPTIONS,
    );

    expect(mockCreateSource).toHaveBeenCalledWith({
      name: 'prod-alertmanager',
      provider: 'alertmanager',
    });
    expect(result).toEqual({
      ok: true,
      triggerId: 't1',
      sourceId: 'src-new',
      endpoint: 'https://api.example.com/api/v1/webhooks/src-new',
      secret: 'whsec_abc',
    });
  });

  it('does not create a source the source step already created', async () => {
    const result = await createFromWizardDraft(
      draft({ source: { existingId: 'src-slack' } }),
      OPTIONS,
    );

    expect(mockCreateSource).not.toHaveBeenCalled();
    expect(result).toEqual({
      ok: true,
      triggerId: 't1',
      sourceId: 'src-slack',
      endpoint: 'https://api.example.com/api/v1/webhooks/src-slack',
    });
  });

  it('stops at a failed source and never creates a trigger pointing nowhere', async () => {
    mockCreateSource.mockResolvedValue({ source: null, error: 'name already taken' } as never);

    const result = await createFromWizardDraft(
      draft({ source: { newName: 'prod-alertmanager', provider: 'alertmanager' } }),
      OPTIONS,
    );

    expect(result).toEqual({ ok: false, error: 'name already taken' });
    expect(mockCreateTrigger).not.toHaveBeenCalled();
  });

  it('refuses a webhook draft with no source at all', async () => {
    const result = await createFromWizardDraft(draft({ source: undefined }), OPTIONS);

    expect(result).toEqual({ ok: false, error: 'Choose a source.' });
    expect(mockCreateTrigger).not.toHaveBeenCalled();
  });

  it('sends an empty event type as-is, since that means every event', async () => {
    await createFromWizardDraft(draft({ eventType: '' }), OPTIONS);

    expect(mockCreateTrigger).toHaveBeenCalledWith(expect.objectContaining({ event_type: '' }));
  });

  it('folds the match condition through when one was set', async () => {
    await createFromWizardDraft(draft({ matchCondition: { action: ['opened'] } }), OPTIONS);

    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ match_condition: { action: ['opened'] } }),
    );
  });

  it('folds the contains filters through when some were set', async () => {
    await createFromWizardDraft(
      draft({ matchContains: { 'comment.body': ['@keelgate-agent'] } }),
      OPTIONS,
    );

    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ match_contains: { 'comment.body': ['@keelgate-agent'] } }),
    );
  });
});

describe('scheduled drafts', () => {
  it('maps the schedule to snake_case and names no source', async () => {
    const result = await createFromWizardDraft(
      draft({
        kind: 'scheduled',
        source: undefined,
        eventType: undefined,
        schedule: { cronExpression: '0 2 * * *', timezone: 'UTC', catchUp: true },
      }),
      OPTIONS,
    );

    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: 'scheduled',
        schedule_config: { cron_expression: '0 2 * * *', timezone: 'UTC', catch_up: true },
      }),
    );
    // No source, so nothing to point a provider at.
    expect(result).toEqual({ ok: true, triggerId: 't1' });
  });

  it('does not send an event type for a kind that has none', async () => {
    await createFromWizardDraft(
      draft({
        kind: 'scheduled',
        source: undefined,
        schedule: { cronExpression: '0 2 * * *', timezone: 'UTC', catchUp: false },
      }),
      OPTIONS,
    );

    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.not.objectContaining({ event_type: expect.anything() }),
    );
  });
});

describe('manual drafts', () => {
  it('maps declared inputs into manual_config', async () => {
    await createFromWizardDraft(
      draft({
        kind: 'manual',
        source: undefined,
        eventType: undefined,
        manualInputs: [
          { name: 'question', label: 'Question', type: 'text', required: true },
          { name: 'mode', label: 'Mode', type: 'choice', required: false, choices: ['a', 'b'] },
        ],
      }),
      OPTIONS,
    );

    expect(mockCreateTrigger).toHaveBeenCalledWith(
      expect.objectContaining({
        manual_config: {
          inputs: [
            { name: 'question', label: 'Question', type: 'text', required: true },
            { name: 'mode', label: 'Mode', type: 'choice', required: false, choices: ['a', 'b'] },
          ],
        },
      }),
    );
  });
});

describe('failures', () => {
  it('reports the trigger failure, leaving a just-created source in place', async () => {
    mockCreateSource.mockResolvedValue({
      source: { id: 'src-new', secret: 'whsec_abc' },
      error: null,
    } as never);
    mockCreateTrigger.mockResolvedValue({ trigger: null, error: 'agent not found' } as never);

    const result = await createFromWizardDraft(
      draft({ source: { newName: 'prod-alertmanager', provider: 'alertmanager' } }),
      OPTIONS,
    );

    // The source is real and is not rolled back; the wizard's retry reuses it.
    expect(mockCreateSource).toHaveBeenCalledTimes(1);
    expect(result).toEqual({
      ok: false,
      error: 'agent not found',
      createdSource: {
        id: 'src-new',
        name: 'prod-alertmanager',
        provider: 'alertmanager',
        secret: 'whsec_abc',
      },
    });
  });

  describe('a source that replaces the one of an earlier try', () => {
    const replacing = draft({
      source: { newName: 'prod', provider: 'generic', replaces: 'src-old' },
    });

    it('deletes the old one first, as two cannot have one name', async () => {
      mockRemove.mockResolvedValue({ error: null });
      mockCreateSource.mockResolvedValue({ source: { id: 'src-new' }, error: null } as never);
      expect(await createFromWizardDraft(replacing, OPTIONS)).toMatchObject({
        ok: true,
        sourceId: 'src-new',
      });
      expect(mockRemove).toHaveBeenCalledWith('src-old');
      expect(mockRemove.mock.invocationCallOrder[0]).toBeLessThan(
        mockCreateSource.mock.invocationCallOrder[0]!,
      );
      expect(mockCreateSource).toHaveBeenCalledWith({ name: 'prod', provider: 'generic' });
    });

    it('makes nothing when the old one stays, and says why', async () => {
      mockRemove.mockResolvedValue({ error: 'The source is in use by other.' });
      expect(await createFromWizardDraft(replacing, OPTIONS)).toEqual({
        ok: false,
        error:
          'The source prod exists already with other settings and could not be replaced: The source is in use by other.',
      });
      expect(mockCreateSource).not.toHaveBeenCalled();
      expect(mockCreateTrigger).not.toHaveBeenCalled();
    });

    it('says that the old one is gone when what follows fails', async () => {
      mockRemove.mockResolvedValue({ error: null });
      mockCreateSource.mockResolvedValue({ source: null, error: 'Refused.' } as never);
      expect(await createFromWizardDraft(replacing, OPTIONS)).toEqual({
        ok: false,
        error: 'Refused.',
        removedSource: 'src-old',
      });
    });
  });

  it('falls back to a sentence when the API gives no message', async () => {
    mockCreateTrigger.mockResolvedValue({ trigger: null, error: null } as never);

    expect(await createFromWizardDraft(draft(), OPTIONS)).toEqual({
      ok: false,
      error: 'Failed to create the trigger.',
    });
  });
});

describe('routed drafts', () => {
  it('sends target_kind and routing without an agent', async () => {
    await createFromWizardDraft(
      draft({
        targetKind: 'routed',
        agentTypeId: '',
        routing: {
          candidates: ['at-1', 'at-2'],
          model: 'liquid/d1',
          confidence: 'balanced',
          fallbackAgentTypeId: null,
          joinRuns: true,
          joinKey: '{{ issue.number }}',
        },
      }),
      OPTIONS,
    );
    const sent = mockCreateTrigger.mock.calls[0]?.[0];
    expect(sent).toMatchObject({
      target_kind: 'routed',
      routing: {
        candidates: ['at-1', 'at-2'],
        model: 'liquid/d1',
        confidence: 'balanced',
        fallback_agent_type_id: null,
        join_runs: true,
        join_key: '{{ issue.number }}',
      },
    });
    expect(sent).not.toHaveProperty('agent_type_id');
  });

  it('shows the decision model scope a refused routed trigger is missing', async () => {
    mockCreateTrigger.mockResolvedValue({
      trigger: null,
      error: errorMessageOf(403, {
        message: 'caller does not hold the scopes this routed trigger would be granted',
        details: { missing_scopes: ['inference:liquid:d1:use'] },
      }),
    } as never);
    const result = await createFromWizardDraft(draft(), OPTIONS);
    expect(result).toEqual({
      ok: false,
      error: 'You do not hold every scope this trigger needs. Missing: inference:liquid:d1:use.',
    });
  });

  it('shows the refusal for a candidate the caller cannot run', async () => {
    mockCreateTrigger.mockResolvedValue({
      trigger: null,
      error: errorMessageOf(403, {
        message: 'not authorized to run the agent this trigger binds: agent type "at_coder"',
      }),
    } as never);
    const result = await createFromWizardDraft(draft(), OPTIONS);
    expect(result).toEqual({
      ok: false,
      error: 'not authorized to run the agent this trigger binds: agent type "at_coder"',
    });
  });
});

describe('message drafts', () => {
  it('sends where the message goes and hands back the signing key', async () => {
    mockCreateTrigger.mockResolvedValue({
      trigger: { id: 't1', message: { channel: 'webhook', url_host: 'h', signing_key: 'k1' } },
      error: null,
    } as never);
    const message = { channel: 'webhook' as const, url: 'https://hooks.example.com/x' };
    const result = await createFromWizardDraft(
      draft({ targetKind: 'message', agentTypeId: '', message, promptTemplate: '' }),
      OPTIONS,
    );
    const sent = mockCreateTrigger.mock.calls[0]?.[0];
    expect(sent).toMatchObject({ target_kind: 'message', message, prompt_template: '' });
    expect(sent).not.toHaveProperty('agent_type_id');
    expect(result).toMatchObject({ ok: true, signingKey: 'k1' });
  });
});
