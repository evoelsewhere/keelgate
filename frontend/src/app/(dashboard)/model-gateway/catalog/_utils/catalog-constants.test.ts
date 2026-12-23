import { describe, it, expect } from 'vitest';
import { providerLabel, providerTitle, STRATEGY_LABELS } from './catalog-constants';

describe('providerLabel', () => {
  it.each([
    ['bedrock:aus', 'aus'],
    ['compatible:openrouter', 'openrouter'],
    ['vertexai:gcp-prod', 'gcp-prod'],
    ['bedrock', 'AWS Bedrock'],
    ['mystery', 'mystery'],
  ])('%s shows %s', (provider, label) => {
    expect(providerLabel(provider)).toBe(label);
  });
});

describe('providerTitle', () => {
  it.each([
    ['bedrock:aus', 'AWS Bedrock: aus'],
    ['compatible:openrouter', 'Compatible endpoint: openrouter'],
    ['azure', 'Azure OpenAI'],
    ['mystery:x', 'mystery:x'],
  ])('%s is titled %s', (provider, title) => {
    expect(providerTitle(provider)).toBe(title);
  });
});

describe('STRATEGY_LABELS', () => {
  it('names every routing strategy', () => {
    expect(STRATEGY_LABELS).toEqual({
      priority: 'Priority with failover',
      weighted: 'Weighted split',
      lowest_cost: 'Lowest cost',
    });
  });
});
