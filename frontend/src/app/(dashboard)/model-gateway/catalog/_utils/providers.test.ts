import { describe, expect, it } from 'vitest';
import {
  addressProblem,
  canMarkDecisionModels,
  choicePreset,
  ENDPOINT_ENTRIES,
  clisFor,
  credentialWords,
  familyFor,
  parseModelIds,
  providerNameProblem,
  providerNames,
  providerStatus,
  testResultMessage,
  virtualNameFor,
} from './providers';
import type { ProviderStatusWire } from '../../_services/catalog-server';

const base: ProviderStatusWire = {
  name: 'compatible:my-router',
  resource: 'my-router',
  type: 'compatible',
  credential_mode: 'secret',
  status: 'ready',
  model_count: 0,
};

describe('a provider in words', () => {
  it('leads with the display name and keeps the resource under it', () => {
    expect(providerNames({ ...base, display_name: 'My router' })).toEqual({
      name: 'My router',
      detail: 'Compatible endpoint: my-router',
    });
    expect(providerNames(base)).toEqual({ name: 'my-router', detail: 'Compatible endpoint' });
    expect(providerNames({ ...base, name: 'bedrock' })).toEqual({ name: 'AWS Bedrock' });
    expect(providerNames({ ...base, name: 'anthropic' })).toEqual({ name: 'anthropic' });
  });

  it('says how the gateway signs in, for every mode the API returns', () => {
    const words = (credential_mode: string, type = 'compatible') =>
      credentialWords({ ...base, credential_mode, type });
    expect(words('secret')).toBe('API key');
    expect(words('secret', 'bedrock')).toBe('AWS access key');
    expect(words('secret', 'vertexai')).toBe('Service account key');
    expect(words('workload identity', 'bedrock')).toBe('Workload identity');
    expect(words('none')).toBe('None');
  });
});

describe('console provider rules', () => {
  it('makes a virtual model name from a model id', () => {
    expect(virtualNameFor('anthropic/Claude-3.5:beta_1')).toBe('anthropic-claude-3-5-beta_1');
  });

  it('takes the family from the preset, else from the provider name', () => {
    expect(familyFor({ ...base, preset: 'anthropic' })).toBe('anthropic');
    expect(familyFor({ ...base, preset: 'openai' })).toBe('openai');
    expect(familyFor({ ...base, preset: 'compatible' })).toBe('my-router');
  });

  it('derives the coding CLIs from the dialects', () => {
    expect(clisFor(['openai', 'responses', 'anthropic'])).toEqual([
      'Claude Code',
      'Codex',
      'Evo Harness',
    ]);
    expect(clisFor(['openai', 'responses'])).toEqual(['Codex', 'Evo Harness']);
    expect(clisFor([])).toEqual([]);
  });

  it('accepts DNS labels only as names', () => {
    expect(providerNameProblem('anthropic-2')).toBeNull();
    for (const name of ['', '-a', 'a-', 'A', 'a.b', 'a/b', '..', 'a'.repeat(64)]) {
      expect(providerNameProblem(name)).not.toBeNull();
    }
  });

  it('refuses an address with a user, query or fragment', () => {
    expect(addressProblem('https://openrouter.ai/api/v1')).toBeNull();
    for (const address of ['', 'openrouter.ai', 'ftp://a.example', 'https://u:p@a.example']) {
      expect(addressProblem(address)).not.toBeNull();
    }
    expect(addressProblem('https://a.example/v1?x=1')).not.toBeNull();
    expect(addressProblem('https://a.example/v1#x')).not.toBeNull();
  });

  it('reads model ids by line or comma without repeats', () => {
    expect(parseModelIds(' a \n\nb, a ')).toEqual(['a', 'b']);
  });

  it('has a sentence for every test result', () => {
    expect(testResultMessage({ result: 'ok', model_count: 1 })).toBe('It works. Found 1 model.');
    expect(testResultMessage({ result: 'unexpected_answer', status_code: 500 })).toContain(
      'status 500',
    );
    for (const result of [
      'key_refused',
      'unreachable',
      'address_refused',
      'no_model_list',
    ] as const) {
      expect(testResultMessage({ result })).not.toContain('unknown');
    }
  });

  it('calls a pending provider connecting', () => {
    expect(providerStatus('pending').label).toBe('Connecting');
    expect(providerStatus('disabled').label).toBe('Disabled');
  });
});

describe('decision providers', () => {
  it('fills in TypeSafe and OpenRouter as compatible endpoints that serve decisions', () => {
    for (const choice of ['typesafe', 'openrouter'] as const) {
      expect(choicePreset(choice)).toBe('compatible');
      expect(ENDPOINT_ENTRIES[choice]?.apis).toContain('systemone');
      expect(addressProblem(ENDPOINT_ENTRIES[choice]?.address ?? '')).toBeNull();
    }
    expect(choicePreset('openai')).toBe('openai');
  });

  it('asks for model names only where decisions are served beside other APIs', () => {
    expect(canMarkDecisionModels(['systemone'])).toBe(false);
    expect(canMarkDecisionModels(['chatCompletions'])).toBe(false);
    expect(canMarkDecisionModels(['chatCompletions', 'systemone'])).toBe(true);
  });

  it('says what a test found the endpoint to serve', () => {
    expect(testResultMessage({ result: 'ok', model_count: 2, apis: ['systemone'] })).toBe(
      'It works. Found 2 models. It serves Decisions.',
    );
  });
});
