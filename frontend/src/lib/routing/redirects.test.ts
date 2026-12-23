import { unstable_getResponseFromNextConfig } from 'next/experimental/testing/server';
import { describe, expect, it } from 'vitest';
import nextConfig from '../../../next.config';

const follow = async (path: string) => {
  const response = await unstable_getResponseFromNextConfig({
    url: `http://localhost${path}`,
    nextConfig,
  });
  const location = response.headers.get('location');
  if (!location) return null;
  const url = new URL(location);
  return { status: response.status, to: `${url.pathname}${url.search}` };
};

describe('old skill addresses', () => {
  it.each([
    ['/skills', '/catalogs'],
    ['/skills?tab=bundles', '/catalogs?tab=bundles'],
    ['/skills/bundles/code-review', '/catalogs/bundles/code-review'],
    ['/skills/sources/acme-tools', '/catalogs/sources/acme-tools'],
    ['/skills/drafts/d1?source=acme', '/catalogs/drafts/d1?source=acme'],
    ['/skills/team/skills/pdf?search=ing', '/catalogs/skills/team/skills/pdf?search=ing'],
    ['/skills/team/tools/caf%C3%A9%20notes', '/catalogs/skills/team/tools/caf%C3%A9%20notes'],
    ['/skills/team%2Frepo/skills/50%25%3F', '/catalogs/skills/team%2Frepo/skills/50%25%3F'],
  ])('%s leads to %s', async (from, to) => {
    expect(await follow(from)).toEqual({ status: 307, to });
  });

  it.each(['/catalogs', '/api/skills', '/api/skills/plugins'])('leaves %s alone', async (path) => {
    expect(await follow(path)).toBeNull();
  });
});
