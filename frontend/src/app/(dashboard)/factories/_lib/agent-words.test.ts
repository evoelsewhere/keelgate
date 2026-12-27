import { describe, expect, it } from 'vitest';
import { accessLines, environmentWords, limitWords, modelWords } from './agent-words';

describe('modelWords', () => {
  it('leaves out the provider, and names the effort when it is set', () => {
    expect(modelWords({ model_id: 'anthropic/claude-sonnet-5-6', reasoning_effort: 'high' })).toBe(
      'claude-sonnet-5-6, high effort',
    );
    expect(modelWords({})).toBe('The default model');
  });
});

describe('environmentWords', () => {
  const attached = [
    { environment_id: 'a', is_default: false },
    { environment_id: 'b', is_default: true },
  ];
  it('starts with the default one, and counts them when their names cannot be read', () => {
    expect(environmentWords(attached, new Map([['b', 'Dev']]))).toBe('Dev, Deleted environment');
    expect(environmentWords(attached, null)).toBe('2 environments');
    expect(environmentWords([], null)).toBe('The base image');
  });
});

describe('limitWords', () => {
  it('says each limit that is set, and nothing when none is known', () => {
    expect(limitWords({ per_run_limit_usd: 10, limit_usd: 100 })).toBe(
      '$10.00 a run, $100.00 a month',
    );
    expect(limitWords({ limit_usd: 20, reset_cadence: 'weekly' })).toBe('$20.00 a week');
    expect(limitWords({ limit_usd: 0 })).toBeNull();
    expect(limitWords(null)).toBeNull();
  });
});

describe('accessLines', () => {
  it('has a line for each connection and one for the tools', () => {
    expect(
      accessLines({
        connectors: [{ connection: 'github', actions: ['issues:write'], resources: ['shop'] }],
        mcp_tools: ['mcp:plane:list:use'],
      }),
    ).toEqual(['github: issues:write (limited to shop)', '1 tool on 1 server']);
    expect(accessLines({})).toEqual([]);
  });
});
