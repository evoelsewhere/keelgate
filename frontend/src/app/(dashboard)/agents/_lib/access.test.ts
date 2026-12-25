import { describe, expect, it } from 'vitest';
import { scopesByKind } from './access';

describe('scopesByKind', () => {
  it('sorts scopes by what they open, each once', () => {
    expect(
      scopesByKind([
        'mcp:github:pull_requests.get:use',
        'agents:usage:read',
        'inference:invoke',
        'models:anthropic:use',
        'mcp:linear:issues.get:use',
        'mcp:github:pull_requests.get:use',
      ]),
    ).toEqual({
      models: ['inference:invoke', 'models:anthropic:use'],
      mcpTools: ['mcp:github:pull_requests.get:use', 'mcp:linear:issues.get:use'],
      other: ['agents:usage:read'],
    });
  });
});
