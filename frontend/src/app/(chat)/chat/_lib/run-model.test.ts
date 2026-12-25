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

const model = (id: string, dialect = 'anthropic') =>
  ({ id, dialects: [dialect] }) as unknown as ModelObject;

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
    model('openai/gpt', 'responses'),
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

  it('offers Evo Harness every model it has an API for', () => {
    const ids = offeredModels(
      [...models, model('acme/chat', 'openai'), { id: 'acme/embed', dialects: [] } as never],
      agent({ frameworkKey: 'evo' }),
      ['inference:invoke', 'inference:anthropic:use', 'inference:openai:use', 'inference:acme:use'],
    ).map((m) => m.id);
    expect(ids).toEqual([
      'anthropic/sonnet',
      'anthropic/opus',
      'openai/gpt',
      'anthropic/haiku',
      'acme/chat',
    ]);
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
