import { describe, expect, it } from 'vitest';
import { groupScopes } from './access';

describe('groupScopes', () => {
  it('groups scopes by what they open, models first', () => {
    expect(
      groupScopes([
        'mcp:github:pull_requests.get:use',
        'agents:usage:read',
        'inference:invoke',
        'models:anthropic:use',
        'mcp:linear:issues.get:use',
      ]),
    ).toEqual([
      { label: 'Models', scopes: ['inference:invoke', 'models:anthropic:use'] },
      {
        label: 'MCP tools',
        scopes: ['mcp:github:pull_requests.get:use', 'mcp:linear:issues.get:use'],
      },
      { label: 'Other', scopes: ['agents:usage:read'] },
    ]);
  });

  it('leaves out a group with no scope', () => {
    expect(groupScopes(['inference:invoke'])).toEqual([
      { label: 'Models', scopes: ['inference:invoke'] },
    ]);
    expect(groupScopes([])).toEqual([]);
  });
});
