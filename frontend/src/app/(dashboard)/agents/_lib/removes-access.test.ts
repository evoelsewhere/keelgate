import { describe, expect, it } from 'vitest';
import type { Environment } from '@keelgate/shared/api';
import { removesAccess } from './removes-access';

const before = {
  mcpTools: ['mcp:github:issues.get:use', 'mcp:github:pulls.get:use'],
  connectors: [{ connection: 'jira', actions: ['read', 'write'] }],
  connectivityMode: 'whitelist' as const,
  connectivityHosts: 'a.example.com\nb.example.com',
  environments: [{ environment_id: 'env-go', is_default: true }],
};
const environments = [
  { id: 'env-go', egress_hosts: ['proxy.golang.org'], connectors: [] },
] as unknown as Environment[];

const removes = (after: Partial<typeof before> | Record<string, unknown>) =>
  removesAccess(before, { ...before, ...after } as typeof before, environments);

describe('removesAccess', () => {
  it('is false for an edit that only adds, or changes nothing', () => {
    expect(removes({})).toBe(false);
    expect(removes({ mcpTools: [...before.mcpTools, 'mcp:slack:post:use'] })).toBe(false);
    expect(removes({ connectivityMode: 'open' })).toBe(false);
  });

  it('sees a tool, a connection action or a resource limit taken away', () => {
    expect(removes({ mcpTools: ['mcp:github:issues.get:use'] })).toBe(true);
    expect(removes({ connectors: [] })).toBe(true);
    expect(removes({ connectors: [{ connection: 'jira', actions: ['read'] }] })).toBe(true);
    expect(
      removes({
        connectors: [{ connection: 'jira', actions: ['read', 'write'], resources: ['OPS'] }],
      }),
    ).toBe(true);
  });

  it('sees a group grant removed, even where single grants keep its tools', () => {
    const group = { ...before, mcpTools: ['mcp:github:repo:use', 'mcp:github:repo:read:use'] };
    const after = { ...before, mcpTools: ['mcp:github:repo:read:use'] };

    expect(removesAccess(group, after, environments)).toBe(true);
  });

  it('does not call a single grant removed while a group still covers it', () => {
    const group = { ...before, mcpTools: ['mcp:github:repo:use', 'mcp:github:repo:read:use'] };
    const after = { ...before, mcpTools: ['mcp:github:repo:use'] };

    expect(removesAccess(group, after, environments)).toBe(false);
  });

  it('sees a host taken away, by the list or by the mode', () => {
    expect(removes({ connectivityHosts: 'a.example.com' })).toBe(true);
    expect(removes({ connectivityMode: 'none' })).toBe(true);
    expect(removesAccess({ ...before, connectivityMode: 'open' }, before, environments)).toBe(true);
  });

  it('sees an environment with hosts or connections detached', () => {
    expect(removes({ environments: [] })).toBe(true);
    expect(removesAccess(before, { ...before, environments: [] }, [])).toBe(false);
  });
});
