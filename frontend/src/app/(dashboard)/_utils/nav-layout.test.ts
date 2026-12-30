import { describe, expect, it } from 'vitest';
import { MODEL_GATEWAY_PAGES, NAV_GROUPS, type NavGroup } from './nav-entries';
import { findActive, isEntryVisible, resolveNav } from './nav-layout';

const MODEL: NavGroup[] = [
  {
    id: 'g1',
    places: [
      { id: 'a', label: 'A', icon: 'bot', pages: [{ id: 'a.page', label: 'A', href: '/a' }] },
      {
        id: 'b',
        label: 'B',
        icon: 'bot',
        pages: [
          { id: 'b.list', label: 'B', href: '/b', requiredScope: 'b:read' },
          { id: 'b.x', label: 'X', href: '/b?tab=x' },
          { id: 'b.y', label: 'Y', href: '/b?tab=y', requiredScope: ['b:read', 'y:read'] },
        ],
      },
    ],
  },
  {
    id: 'g2',
    label: 'Two',
    places: [
      {
        id: 'c',
        label: 'C',
        icon: 'bot',
        pages: [{ id: 'c.page', label: 'C', href: '/c', requiredScope: 'c:read' }],
      },
    ],
  },
];

describe('isEntryVisible', () => {
  it('admits an entry with no scope', () => {
    expect(isEntryVisible({}, [])).toBe(true);
  });

  it('takes another scope, or one below it, where the entry names one', () => {
    const entry = { requiredScope: 'agents:types:read', orWithin: 'factories:read' };
    expect(isEntryVisible(entry, ['factories:f-1:read'])).toBe(true);
    expect(isEntryVisible(entry, ['agents:types:read'])).toBe(true);
    expect(isEntryVisible(entry, ['agents:types:coder:read', 'factories:f-1:run'])).toBe(false);
    const several = { ...entry, orWithin: ['factories:read', 'factories:create'] };
    expect(isEntryVisible(several, ['factories:create'])).toBe(true);
    expect(isEntryVisible(several, ['factories:f-1:manage'])).toBe(false);
  });

  it('needs a covering scope, or a narrower one when allowNarrowerScope is set', () => {
    const entry = { requiredScope: 'agents:types:read' };
    expect(isEntryVisible(entry, ['agents:types:read'])).toBe(true);
    expect(isEntryVisible(entry, [])).toBe(false);
    expect(isEntryVisible(entry, ['agents:types:abc:read'])).toBe(false);
    expect(isEntryVisible({ ...entry, allowNarrowerScope: true }, ['agents:types:abc:read'])).toBe(
      true,
    );
  });

  it('needs every scope of an entry that names several', () => {
    const entry = { requiredScope: ['platform:grants:read', 'platform:oauth-clients:read'] };
    expect(isEntryVisible(entry, ['platform:oauth-clients:read'])).toBe(false);
    expect(isEntryVisible(entry, ['platform:grants:read', 'platform:oauth-clients:read'])).toBe(
      true,
    );
  });
});

describe('resolveNav', () => {
  const b = (scopes: string[]) => resolveNav(MODEL, scopes)[0]!.places[1]!;

  it('keeps the order, hides what the scopes do not admit, and drops a group left empty', () => {
    expect(resolveNav(MODEL, ['c:read']).map((g) => g.id)).toEqual(['g1', 'g2']);
    expect(resolveNav(MODEL, []).map((g) => g.id)).toEqual(['g1']);
    expect(resolveNav(MODEL, [])[0]!.places.map((p) => p.id)).toEqual(['a', 'b']);
  });

  it('leads a place to the first of its pages that the viewer may open', () => {
    expect(b(['b:read'])).toMatchObject({ href: '/b' });
    expect(b(['b:read', 'y:read']).pages.map((p) => p.id)).toEqual(['b.list', 'b.x', 'b.y']);
    expect(b([])).toMatchObject({ href: '/b?tab=x' });
    expect(b([]).pages.map((p) => p.id)).toEqual(['b.x']);
  });

  it('leads who may see single agents only from Factories to the list of agents', () => {
    const factories = (scopes: string[]) =>
      resolveNav(NAV_GROUPS, scopes)
        .flatMap((g) => g.places)
        .find((p) => p.id === 'factories');
    expect(factories(['agents:types:apollo:read'])).toMatchObject({
      href: '/agents',
      pages: [{ label: 'All agents' }, { label: 'Memory' }],
    });
    expect(factories(['triggers:read'])!.pages.map((p) => p.label)).toEqual([
      'All triggers',
      'Deliveries',
    ]);
  });

  it('shows someone with no scopes what needs none', () => {
    const places = resolveNav(NAV_GROUPS, []).flatMap((g) => g.places);
    expect(places.map((p) => [p.label, p.href])).toEqual([
      ['Dashboard', '/dashboard'],
      ['Runs', '/runs'],
      ['Integrations', '/integrations?tab=mcp-servers'],
      ['Usage', '/model-gateway/my-usage'],
      ['API keys', '/model-gateway/keys'],
    ]);
  });
});

describe('NAV_GROUPS', () => {
  const places = NAV_GROUPS.flatMap((g) => g.places);
  const pages = places.flatMap((p) => p.pages);

  it('uses every id and every address once', () => {
    const ids = [...NAV_GROUPS, ...places, ...pages].map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);
    const hrefs = pages.map((p) => p.href);
    expect(new Set(hrefs).size).toBe(hrefs.length);
  });

  it('leads to every page of the console', () => {
    expect(pages.map((p) => p.href).sort()).toEqual(
      [
        '/dashboard',
        '/factories',
        '/runs',
        '/runs/tickets',
        '/agents',
        '/memory',
        '/triggers',
        '/triggers?tab=deliveries',
        '/environments',
        '/environments/images',
        '/environments/services',
        '/catalogs',
        '/catalogs?tab=bundles',
        '/catalogs/sources',
        '/integrations',
        '/integrations?tab=connections',
        '/integrations?tab=mcp-servers',
        '/model-gateway/overview',
        '/model-gateway/models',
        '/model-gateway/catalog',
        '/model-gateway/my-usage',
        '/model-gateway/analytics',
        '/model-gateway/budgets',
        '/model-gateway/logs',
        '/model-gateway/keys',
        '/model-gateway/setup',
        '/events',
        '/policy/overview',
        '/policy/overview?tab=applications',
        '/policy/grants',
        '/policy/roles',
        '/policy/vocabulary',
        '/policy/routes',
        '/policy/evaluate',
        '/settings/platform',
      ].sort(),
    );
  });

  it('keeps the sidebar short enough to fit a laptop screen', () => {
    expect(places).toHaveLength(12);
  });

  it('opens the Model Gateway index on its overview', () => {
    expect(MODEL_GATEWAY_PAGES).toHaveLength(9);
    expect(MODEL_GATEWAY_PAGES[0]!.href).toBe('/model-gateway/overview');
  });
});

describe('findActive', () => {
  const all = ['agents:read', 'platform:read', 'inference:list', 'skills:read', 'triggers:read'];
  const at = (pathname: string, tab: string | null = null, scopes = all) => {
    const active = findActive(resolveNav(NAV_GROUPS, scopes), { pathname, tab });
    return active && [active.place.id, active.page.id, active.exact];
  };

  it.each([
    ['/agents', null, ['factories', 'factories.agents', true]],
    ['/agents/apollo/runs/1', null, ['factories', 'factories.agents', false]],
    ['/triggers', null, ['factories', 'factories.triggers', true]],
    ['/triggers', 'deliveries', ['factories', 'factories.deliveries', true]],
    ['/factories/4f1c', null, ['factories', 'factories.page', false]],
    ['/memory', null, ['factories', 'factories.memory', true]],
    ['/environments/images', null, ['environments', 'environments.images', true]],
    ['/catalogs/bundles/review', null, ['skills', 'skills.bundles', false]],
    ['/catalogs/skills/team/pdf', null, ['skills', 'skills.list', false]],
    ['/catalogs/plugins/team/kit', null, ['skills', 'skills.list', false]],
    ['/catalogs/sources', null, ['skills', 'skills.sources', true]],
    ['/catalogs/sources/team', null, ['skills', 'skills.sources', false]],
    ['/mcp-gateway/github', null, ['integrations', 'integrations.mcp-servers', false]],
    ['/policy/overview', 'applications', ['policy', 'policy.applications', true]],
    [
      '/model-gateway/analytics/principals/p1',
      null,
      ['model-gateway.usage', 'model-gateway.analytics', false],
    ],
  ])('finds %s with tab %s', (pathname, tab, expected) => {
    expect(at(pathname, tab)).toEqual(expected);
  });

  it('takes an unknown tab for the first page of the address', () => {
    expect(at('/triggers', 'gone')).toEqual(['factories', 'factories.triggers', true]);
  });

  it('keeps the place for a viewer who may not open the page of the bare address', () => {
    expect(at('/integrations', null, [])).toEqual([
      'integrations',
      'integrations.mcp-servers',
      true,
    ]);
  });

  it('finds nothing on a page the navigation does not hold, or that only starts alike', () => {
    expect(at('/profile')).toBeNull();
    expect(at('/agentsmith')).toBeNull();
  });
});
