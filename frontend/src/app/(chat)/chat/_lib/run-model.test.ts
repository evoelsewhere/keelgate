import { describe, expect, it } from 'vitest';
import type { AgentTypeRow } from '@keelgate/app/(dashboard)/agents/_types';
import type { ModelObject } from '@keelgate/shared/api';
import { effortOf, offeredModels, runFields, takesRunChoice } from './run-model';

const agent = (over: Partial<AgentTypeRow> = {}) =>
  ({
    modelId: 'anthropic/sonnet',
    frameworkKey: 'claude-code',
    runModelChoice: 'allowed',
    grantScopes: ['agents:x', 'inference:invoke', 'inference:anthropic:sonnet:use'],
    ...over,
  }) as AgentTypeRow;

const model = (id: string, harness = 'claude-code') =>
  ({
    id,
    dialects: ['anthropic', 'openai', 'responses'],
    harnesses: [harness],
  }) as unknown as ModelObject;

describe('takesRunChoice', () => {
  it('is true when the inference scopes are those of the agent’s model', () => {
    expect(takesRunChoice(agent())).toBe(true);
  });

  it('is false for a fixed agent, an agent without a model and scopes set by hand', () => {
    expect(takesRunChoice(agent({ runModelChoice: 'fixed' }))).toBe(false);
    expect(takesRunChoice(agent({ modelId: '' }))).toBe(false);
    expect(takesRunChoice(agent({ grantScopes: ['inference:invoke', 'inference:use'] }))).toBe(
      false,
    );
    expect(
      takesRunChoice(
        agent({ grantScopes: [...agent().grantScopes, 'inference:anthropic:opus:use'] }),
      ),
    ).toBe(false);
  });
});

describe('offeredModels', () => {
  const models = [
    model('anthropic/opus'),
    model('anthropic/sonnet'),
    model('openai/gpt', 'codex'),
    model('anthropic/haiku'),
  ];

  it('puts the agent’s model first, then those the caller may use and the harness can call', () => {
    const ids = offeredModels(models, agent(), [
      'inference:invoke',
      'inference:anthropic:use',
      'inference:openai:use',
    ]).map((m) => m.id);
    expect(ids).toEqual(['anthropic/sonnet', 'anthropic/opus', 'anthropic/haiku']);
  });

  it('offers a harness the models of its own provider, whatever APIs the gateway translates', () => {
    const scopes = ['inference:invoke', 'inference:use'];
    const all = [
      ...models,
      model('xiaomi/mimo', 'evo'),
      { id: 'acme/embed', dialects: [] } as never,
    ];
    const offered = (frameworkKey: string, modelId: string) =>
      offeredModels(all, agent({ frameworkKey, modelId }), scopes).map((m) => m.id);
    expect(offered('evo', 'xiaomi/mimo')).toEqual(['xiaomi/mimo']);
    expect(offered('codex', 'openai/gpt')).toEqual(['openai/gpt']);
    // The agent's own model stays, also when it is another provider's.
    expect(offered('evo', 'anthropic/sonnet')).toEqual(['anthropic/sonnet', 'xiaomi/mimo']);
  });

  it('keeps the agent’s model alone for a caller who holds no model', () => {
    expect(offeredModels(models, agent(), ['agents:types:read']).map((m) => m.id)).toEqual([
      'anthropic/sonnet',
    ]);
  });
});

describe('runFields', () => {
  const high = agent({ reasoningEffort: 'high' });

  it('says nothing when the choice is what the agent does anyway', () => {
    expect(runFields(null, high)).toEqual({});
    expect(runFields({ model: 'anthropic/sonnet', effort: 'high' }, high)).toEqual({});
    expect(runFields({ model: 'anthropic/sonnet' }, high)).toEqual({});
  });

  it('sends another effort alone for the agent’s model', () => {
    expect(runFields({ model: 'anthropic/sonnet', effort: 'low' }, high)).toEqual({
      reasoning_effort: 'low',
    });
  });

  it('leaves the agent’s effort behind with another model', () => {
    const choice = { model: 'anthropic/opus' };
    expect(runFields(choice, high)).toEqual({ model_id: 'anthropic/opus' });
    expect(effortOf(choice, high)).toBe('');
    expect(effortOf({ model: 'anthropic/sonnet' }, high)).toBe('high');
  });
});
