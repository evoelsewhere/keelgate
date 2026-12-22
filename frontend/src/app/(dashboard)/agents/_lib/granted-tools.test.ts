import { describe, expect, it } from 'vitest';
import type { McpCatalogTool } from '@keelgate/shared/api';
import { grantedCounts, readGrants } from './granted-tools';

const tool = (server: string, name: string): McpCatalogTool => ({
  server_slug: server,
  tenant_id: '',
  tool_name: name,
  description: '',
  scope: `mcp:${server}:${name.replaceAll('.', ':')}:use`,
});

const CATALOG = [tool('github', 'repo.read'), tool('github', 'repo.write'), tool('jira', 'search')];

describe('readGrants', () => {
  it('counts only the tools the catalogue lists, and names the others', () => {
    expect(readGrants(CATALOG, ['mcp:github:repo:read:use', 'mcp:github:repo:delete:use'])).toEqual(
      { servers: 1, tools: 1, missing: ['mcp:github:repo:delete:use'] },
    );
  });

  it('does not call a grant over a group of listed tools missing', () => {
    expect(readGrants(CATALOG, ['mcp:github:repo:use', 'mcp:jira:use']).missing).toEqual([]);
  });
});

describe('grantedCounts', () => {
  it('counts the grants themselves, for when there is no catalogue to check', () => {
    expect(grantedCounts(['mcp:github:repo:read:use', 'mcp:jira:search:use'])).toEqual({
      servers: 2,
      tools: 2,
      missing: [],
    });
  });
});
