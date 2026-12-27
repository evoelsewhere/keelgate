import { describe, expect, it } from 'vitest';

import type { ModelObject } from '@keelgate/shared/api';
import {
  DEFAULT_ROUTING,
  decisionModelsOf,
  initialState,
  routingRowOf,
  toDraft,
  inAnotherFactory,
  toRoutingAgent,
  validateDelivery,
  validateRouting,
  validateTarget,
} from './wizard-state';
import { TRIGGER_KINDS } from './kinds';
import type { RoutingDraft, RoutingOptions, WizardContext } from './types';
import { toRoutingRequest, toRoutingRow, toTriggerRow } from '../../_types';
import type { Trigger } from '@keelgate/shared/api';

function model(
  id: string,
  capabilities: ModelObject['capabilities'],
  status: ModelObject['status'] = 'available',
): ModelObject {
  return {
    id,
    object: 'model',
    created: 0,
    owned_by: 'x',
    family: 'x',
    display_name: id === 'liquid/d1' ? 'Liquid d1' : '',
    status,
    aliases: [],
    input_modalities: ['text'],
    output_modalities: ['text'],
    dialects: [],
    capabilities,
  };
}

const AGENTS = [
  toRoutingAgent({ id: 'a1', slug: 'coder', name: 'Coder', description: '', runnable: true }),
  toRoutingAgent({ id: 'a2', slug: 'reviewer', name: 'Reviewer', description: '', runnable: true }),
];

const READY: RoutingOptions = {
  candidates: { status: 'ready', items: AGENTS },
  models: { status: 'ready', items: [{ id: 'liquid/d1', name: 'Liquid d1' }] },
  chatModels: { status: 'ready', items: [{ id: 'openai/mini', name: 'Mini' }] },
};

const CHOSEN: RoutingDraft = {
  ...DEFAULT_ROUTING,
  mode: 'decision',
  candidateIds: ['a1', 'a2'],
  modelId: 'liquid/d1',
  fallbackId: 'a1',
};

describe('inAnotherFactory', () => {
  const agent = (id: string, factory_id: string) =>
    toRoutingAgent({ id, slug: id, name: id, description: '', runnable: true, factory_id });
  const [here, beside, there] = [agent('a', ''), agent('b', ''), agent('c', 'f-1')];

  it('keeps the candidates in the factory of the first one', () => {
    expect(inAnotherFactory(there, [])).toBe(false);
    expect(inAnotherFactory(beside, [here])).toBe(false);
    expect(inAnotherFactory(there, [here])).toBe(true);
  });

  it('lets a trigger that crosses factories already drop any of its agents, and take none', () => {
    expect(inAnotherFactory(there, [here, there])).toBe(false);
    expect(inAnotherFactory(here, [here, there])).toBe(false);
    expect(inAnotherFactory(beside, [here, there])).toBe(true);
  });
});

describe('decisionModelsOf', () => {
  it('keeps only available models with the decision capability', () => {
    const models = decisionModelsOf([
      model('anthropic/claude-sonnet-4-6', ['chat']),
      model('liquid/d1', ['decision']),
      model('liquid/d1-old', ['decision'], 'unavailable'),
      model('mixed/m1', ['chat', 'decision']),
    ]);
    expect(models).toEqual([
      { id: 'liquid/d1', name: 'Liquid d1' },
      { id: 'mixed/m1', name: 'mixed/m1' },
    ]);
  });

  it('skips a model the gateway lists without capabilities', () => {
    const bare = {
      ...model('openai/gpt-5-5', []),
      capabilities: undefined,
    } as unknown as ModelObject;
    expect(decisionModelsOf([bare, model('liquid/d1', ['decision'])])).toEqual([
      { id: 'liquid/d1', name: 'Liquid d1' },
    ]);
  });
});

describe('validateRouting', () => {
  it('needs a candidate, a model and a fallback among the candidates', () => {
    expect(validateRouting({ ...CHOSEN, candidateIds: [] }, READY).hint).toBe(
      'Pick at least one candidate agent.',
    );
    expect(
      validateRouting({ ...CHOSEN, candidateIds: ['a1'], fallbackId: 'a1' }, READY).valid,
    ).toBe(true);
    expect(validateRouting({ ...CHOSEN, modelId: '' }, READY).hint).toBe(
      'Choose a decision model.',
    );
    expect(validateRouting({ ...CHOSEN, fallbackId: 'other' }, READY).hint).toBe(
      'Choose the fallback agent.',
    );
    expect(validateRouting({ ...CHOSEN, unsure: 'none', fallbackId: '' }, READY).valid).toBe(true);
    expect(validateRouting(CHOSEN, READY).valid).toBe(true);
  });

  it('blocks Continue without a hint when the catalog has no decision model', () => {
    const none: RoutingOptions = { ...READY, models: { status: 'ready', items: [] } };
    expect(validateRouting(CHOSEN, none)).toEqual({ valid: false });
    expect(validateRouting({ ...CHOSEN, candidateIds: [] }, none)).toEqual({ valid: false });
  });

  it('refuses a join key over 256 bytes', () => {
    expect(validateRouting({ ...CHOSEN, joinKey: 'k'.repeat(257) }, READY).valid).toBe(false);
    expect(
      validateRouting({ ...CHOSEN, joinKey: 'k'.repeat(257), joinOpenRuns: false }, READY).valid,
    ).toBe(true);
  });
});

describe('validateTarget', () => {
  const base = initialState(TRIGGER_KINDS.webhook, []);
  const context: WizardContext = { agents: [], sources: [], ingestHost: 'h', routing: READY };

  it('checks the routing settings only when keelgate chooses', () => {
    expect(validateTarget({ ...base, routing: CHOSEN }, context).valid).toBe(true);
    expect(validateTarget({ ...base, routing: { ...CHOSEN, mode: 'one' } }, context).hint).toBe(
      'Choose the agent this trigger runs.',
    );
  });

  it('needs one agent where routing is not offered', () => {
    const offline: WizardContext = { agents: [], sources: [], ingestHost: 'h' };
    expect(validateTarget({ ...base, routing: CHOSEN }, offline).valid).toBe(false);
  });

  it('refuses a chat join key that names a field outside the chat fields', () => {
    const chat = {
      ...initialState(TRIGGER_KINDS.chat, []),
      eventFields: ['text', 'user.id', 'conversation.id', 'thread.id', 'meta.delivery_id'],
    };
    const withKey = (joinKey: string, joinOpenRuns = true) =>
      validateTarget({ ...chat, routing: { ...CHOSEN, joinKey, joinOpenRuns } }, context);
    expect(withKey('{{ conversation.id }}:{{ thread.id }}').valid).toBe(true);
    expect(withKey('{{ meta.delivery_id }}').valid).toBe(true);
    expect(withKey('{{ event.thread_ts }}').hint).toBe(
      'event.thread_ts is not a field of this message. Use a chat field such as {{ conversation.id }}.',
    );
    expect(withKey('{{ thread }}').valid).toBe(false);
    expect(withKey('{{ event.thread_ts }}', false).valid).toBe(true);
  });
});

describe('the routing payload', () => {
  it('maps a routed draft to target_kind and the routing object', () => {
    const state = {
      ...initialState(TRIGGER_KINDS.webhook, []),
      agentTypeId: 'a1',
      routing: { ...CHOSEN, confidence: 'strict' as const, joinKey: ' {{ issue.number }} ' },
    };
    const draft = toDraft(TRIGGER_KINDS.webhook, state);
    expect(draft.targetKind).toBe('routed');
    expect(draft.agentTypeId).toBe('');
    expect(draft.routing && toRoutingRequest(draft.routing)).toEqual({
      candidates: ['a1', 'a2'],
      model: 'liquid/d1',
      confidence: 'strict',
      fallback_agent_type_id: 'a1',
      join_runs: true,
      join_key: '{{ issue.number }}',
    });
  });

  it('sends a null fallback for the no-run choice and no join key while joining is off', () => {
    const row = routingRowOf({ ...CHOSEN, unsure: 'none', joinOpenRuns: false, joinKey: 'k' });
    expect(toRoutingRequest(row)).toEqual({
      candidates: ['a1', 'a2'],
      model: 'liquid/d1',
      confidence: 'balanced',
      fallback_agent_type_id: null,
      join_runs: false,
    });
  });

  it('routes a chat command, which the API stores as a webhook trigger', () => {
    const state = {
      ...initialState(TRIGGER_KINDS.chat, []),
      routing: { ...CHOSEN, joinKey: '{{ conversation.id }}' },
    };
    const draft = toDraft(TRIGGER_KINDS.chat, state);
    expect(draft.kind).toBe('webhook');
    expect(draft.targetKind).toBe('routed');
    expect(draft.routing?.joinKey).toBe('{{ conversation.id }}');
  });

  it('routes a scheduled trigger, which joins no run', () => {
    const state = {
      ...initialState(TRIGGER_KINDS.scheduled, []),
      agentTypeId: 'a1',
      routing: CHOSEN,
    };
    const draft = toDraft(TRIGGER_KINDS.scheduled, state);
    expect(draft.targetKind).toBe('routed');
    expect(draft.agentTypeId).toBe('');
    expect(draft.routing).toMatchObject({ joinRuns: false, joinKey: '' });
  });

  it('asks a language model and may start several agents, which join no run', () => {
    const state = {
      ...initialState(TRIGGER_KINDS.webhook, []),
      routing: { ...CHOSEN, mode: 'chat' as const, modelId: 'openai/mini', multiple: true },
    };
    expect(toDraft(TRIGGER_KINDS.webhook, state).routing).toMatchObject({
      router: 'chat',
      multiple: true,
      joinRuns: false,
    });
  });

  it('needs 3 parallel runs for a trigger that may start several agents', () => {
    const state = {
      ...initialState(TRIGGER_KINDS.webhook, []),
      routing: { ...CHOSEN, multiple: true },
      maxParallel: 2,
    };
    expect(validateDelivery(state).valid).toBe(false);
    expect(validateDelivery({ ...state, maxParallel: 3 }).valid).toBe(true);
  });

  it('reads a routed trigger back with its routing and no agent', () => {
    const wire = {
      id: 't1',
      tenant_id: 'x',
      kind: 'webhook',
      name: 'route',
      target_kind: 'routed',
      agent_type_id: '',
      agent_slug: '',
      prompt_template: 'p',
      enabled: true,
      created_at: '',
      updated_at: '',
      routing: {
        candidates: ['a1', 'a2'],
        model: 'liquid/d1',
        confidence: 'loose',
        fallback_agent_type_id: null,
        join_runs: false,
      },
    } satisfies Trigger;
    const row = toTriggerRow(wire);
    expect(row.targetKind).toBe('routed');
    expect(row.routing).toEqual({
      candidates: ['a1', 'a2'],
      model: 'liquid/d1',
      confidence: 'loose',
      fallbackAgentTypeId: null,
      joinRuns: false,
      joinKey: '',
    });
    expect(toRoutingRow({ ...wire.routing, join_runs: undefined }).joinRuns).toBe(true);
  });
});
