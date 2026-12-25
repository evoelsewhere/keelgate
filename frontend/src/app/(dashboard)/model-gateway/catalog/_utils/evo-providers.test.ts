import { describe, expect, it } from 'vitest';
import file from './evo-providers.json';
import {
  foundryOrigin,
  listedHost,
  loadListedProviders,
  OWN_ENDPOINT,
  providerInitials,
  type ListedProvider,
} from './evo-providers';
import { addressProblem, providerNameProblem, PROVIDER_APIS } from './providers';

const listed = file.providers as ListedProvider[];
const KNOWN_APIS: string[] = PROVIDER_APIS.map((a) => a.value);

describe('the generated list', () => {
  it('names the commit it was made from and the licences', () => {
    expect(file.source).toMatch(/evo-harness\/blob\/[0-9a-f]{40}\//);
    expect(file.license).toContain('Apache-2.0');
    expect(file.license).toContain('MIT');
  });

  it.each(listed.map((p) => [p.id, p] as const))('can connect %s as it is', (_, p) => {
    expect(providerNameProblem(p.id)).toBeNull();
    expect(p.name).not.toBe('');
    if (p.form) {
      expect([p.address, p.apis]).toEqual(['', []]);
      return;
    }
    expect(p.address).toMatch(/^https:\/\/[^/]+\.[a-z]+(\/|$)/);
    expect(p.address).not.toMatch(/\/$/);
    expect(addressProblem(p.address)).toBeNull();
    expect(p.apis.length).toBeGreaterThan(0);
    for (const api of p.apis) expect(KNOWN_APIS).toContain(api);
    // The gateway refuses an address of Messages that does not end in /v1.
    if (p.apis.includes('messages')) expect(p.address).toMatch(/\/v1$/);
    for (const url of [p.keysUrl, p.docsUrl]) if (url) expect(url).toMatch(/^https:\/\//);
  });

  it('leaves out what a key cannot connect, and Claude, which has its own card', () => {
    const ids = listed.map((p) => p.id);
    expect(new Set(ids).size).toBe(ids.length);
    for (const id of ['anthropic', 'codex', 'copilot', 'ollama']) expect(ids).not.toContain(id);
    expect(listed.filter((p) => p.form).map((p) => p.id)).toEqual(['bedrock', 'foundry']);
  });
});

describe('a Foundry resource', () => {
  it('is found from its name, its host and any address of it', () => {
    const origin = 'https://made-up.services.ai.azure.com';
    for (const text of [' made-up ', 'made-up.services.ai.azure.com', `${origin}/openai/v1/`]) {
      expect(foundryOrigin(text)).toBe(origin);
    }
    expect(foundryOrigin('https://made-up.openai.azure.com')).toBe(
      'https://made-up.openai.azure.com',
    );
    for (const text of [
      '',
      'two words',
      'http://made-up.services.ai.azure.com',
      'https://u:p@a.example',
    ]) {
      expect(foundryOrigin(text)).toBeUndefined();
    }
  });
});

describe('the list offered', () => {
  it('starts with the recommended ones and ends with an endpoint of your own', async () => {
    const all = await loadListedProviders();
    const groups = all.map((p) => p.group);
    expect([...new Set(groups)]).toEqual(['recommended', 'more', 'catalog', 'other']);
    expect(groups).toEqual(
      ['recommended', 'more', 'catalog', 'other'].flatMap((g) => groups.filter((x) => x === g)),
    );
    expect(all.at(-1)).toBe(OWN_ENDPOINT);
    expect(all.map((p) => p.id)).toEqual(
      expect.arrayContaining(['openai', 'openrouter', 'typesafe']),
    );
  });

  it('shows the host, and initials for a provider without a mark', () => {
    expect(listedHost({ ...OWN_ENDPOINT, address: 'https://api.a.example/v1' })).toBe(
      'api.a.example',
    );
    expect(listedHost(OWN_ENDPOINT)).toBe('An address you enter');
    expect(['Together AI', '302.AI', 'ai&', 'NaN'].map(providerInitials)).toEqual([
      'TA',
      '3A',
      'AI',
      'NA',
    ]);
  });
});
