import { describe, expect, it } from 'vitest';
import { MODEL_GATEWAY_NAV, NAV_GROUPS, type NavGroup } from './nav-entries';
import {
  entryMatches,
  findActive,
  isBranchOpen,
  isEntryVisible,
  isGroupOpen,
  resolveLayout,
} from './nav-layout';

const MODEL: NavGroup[] = [
  {
    id: 'g1',
    label: 'One',
    items: [
      { id: 'a', label: 'A', href: '/a', icon: 'bot' },
      {
        id: 'b',
        label: 'B',
        href: '/b',
        icon: 'bot',
        children: [
          { id: 'b.x', label: 'X', href: '/b?tab=x' },
          { id: 'b.y', label: 'Y', href: '/b?tab=y', requiredScope: 'y:read' },
        ],
      },
      { id: 'c', label: 'C', href: '/c', icon: 'bot', requiredScope: 'c:read' },
    ],
  },
  {
    id: 'g2',
    label: 'Two',
    items: [{ id: 'd', label: 'D', href: '/d', icon: 'bot', requiredScope: 'd:read' }],
  },
  {
    id: 'g3',
    label: 'Three',
    items: [
      {
        id: 'e',
        label: 'E',
        href: '/e',
        icon: 'bot',
        requiredScope: 'e:read',
        children: [{ id: 'e.f', label: 'F', href: '/e/f', requiredScope: 'f:read' }],
      },
    ],
  },
];

describe('isEntryVisible', () => {
  it('admits an entry with no scope', () => {
    expect(isEntryVisible({}, [])).toBe(true);
  });

  it('needs a covering scope, or a narrower one when allowNarrowerScope is set', () => {
    expect(isEntryVisible({ requiredScope: 'agents:types:read' }, ['agents:types:read'])).toBe(
      true,
    );
    expect(isEntryVisible({ requiredScope: 'agents:types:read' }, [])).toBe(false);
    expect(
      isEntryVisible({ requiredScope: 'agents:types:read', allowNarrowerScope: true }, [
        'agents:types:abc:read',
      ]),
    ).toBe(true);
    expect(isEntryVisible({ requiredScope: 'agents:types:read' }, ['agents:types:abc:read'])).toBe(
      false,
    );
  });
});

describe('resolveLayout', () => {
  it('keeps the order of the model', () => {
    const groups = resolveLayout(MODEL, ['c:read', 'd:read']);
    expect(groups.map((g) => g.id)).toEqual(['g1', 'g2']);
    expect(groups[0]!.items.map((i) => i.id)).toEqual(['a', 'b', 'c']);
  });

  it('hides entries the scopes do not admit and drops a group left empty', () => {
    const groups = resolveLayout(MODEL, []);
    expect(groups.map((g) => g.id)).toEqual(['g1']);
    expect(groups[0]!.items.map((i) => i.id)).toEqual(['a', 'b']);
  });

  it('filters children on their own scope', () => {
    expect(resolveLayout(MODEL, ['y:read'])[0]!.items[1]!.children.map((c) => c.id)).toEqual([
      'b.x',
      'b.y',
    ]);
    expect(resolveLayout(MODEL, [])[0]!.items[1]!.children.map((c) => c.id)).toEqual(['b.x']);
  });

  it('keeps an item whose own page is closed to the viewer while a child is open, and leads to the child', () => {
    const groups = resolveLayout(MODEL, ['f:read']);
    const e = groups.find((g) => g.id === 'g3')!.items[0]!;
    expect(e.id).toBe('e');
    expect(e.href).toBe('/e/f');
    expect(e.children.map((c) => c.id)).toEqual(['e.f']);
  });

  it('shows an item at its own page when the viewer may open it', () => {
    const e = resolveLayout(MODEL, ['e:read']).find((g) => g.id === 'g3')!.items[0]!;
    expect(e.href).toBe('/e');
    expect(e.children).toEqual([]);
  });

  it('resolves the real model with no scopes', () => {
    const ids = resolveLayout(NAV_GROUPS, []).map((g) => g.id);
    expect(ids).toEqual(['control-plane', 'model-gateway']);
  });
});

describe('NAV_GROUPS', () => {
  it('uses every id once, across groups, items and children', () => {
    const ids = NAV_GROUPS.flatMap((g) => [
      g.id,
      ...g.items.flatMap((i) => [i.id, ...(i.children ?? []).map((c) => c.id)]),
    ]);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it('keeps every page reachable, each under one parent', () => {
    const hrefs = NAV_GROUPS.flatMap((g) =>
      g.items.flatMap((i) => [i.href, ...(i.children ?? []).map((c) => c.href)]),
    );
    expect(new Set(hrefs).size).toBe(hrefs.length);
    for (const page of [
      '/dashboard',
      '/runs',
      '/agents',
      '/triggers',
      '/triggers?tab=deliveries',
      '/events',
      '/catalogs',
      '/catalogs?tab=bundles',
      '/integrations',
      '/integrations?tab=connections',
      '/integrations?tab=mcp-servers',
      '/environments',
      '/policy/overview',
      '/policy/grants',
      '/policy/roles',
      '/policy/vocabulary',
      '/policy/routes',
      '/policy/evaluate',
      '/model-gateway/overview',
      '/model-gateway/models',
      '/model-gateway/catalog',
      '/model-gateway/my-usage',
      '/model-gateway/analytics',
      '/model-gateway/budgets',
      '/model-gateway/logs',
      '/model-gateway/keys',
      '/model-gateway/setup',
    ]) {
      expect(hrefs).toContain(page);
    }
  });

  it('keeps the top level short enough to fit a laptop screen', () => {
    expect(NAV_GROUPS.flatMap((g) => g.items)).toHaveLength(14);
  });

  it('lists every Model Gateway page, parent and child, for the section index', () => {
    expect(MODEL_GATEWAY_NAV.map((e) => e.href)).toContain('/model-gateway/catalog');
    expect(MODEL_GATEWAY_NAV).toHaveLength(9);
  });
});

describe('active route', () => {
  const here = (pathname: string, tab: string | null = null) => ({ pathname, tab });

  it('matches a page and the pages beneath it', () => {
    expect(entryMatches({ href: '/agents' }, here('/agents'))).toBe(true);
    expect(entryMatches({ href: '/agents' }, here('/agents/apollo'))).toBe(true);
    expect(entryMatches({ href: '/agents' }, here('/agentsmith'))).toBe(false);
  });

  it('needs the tab for an entry that is one tab of a page', () => {
    expect(entryMatches({ href: '/catalogs?tab=bundles' }, here('/catalogs', 'bundles'))).toBe(
      true,
    );
    expect(entryMatches({ href: '/catalogs?tab=bundles' }, here('/catalogs'))).toBe(false);
  });

  it('honours alsoActiveOn prefixes', () => {
    expect(
      entryMatches(
        { href: '/integrations', alsoActiveOn: ['/mcp-gateway/'] },
        here('/mcp-gateway/x'),
      ),
    ).toBe(true);
  });

  const layout = resolveLayout(NAV_GROUPS, [
    'skills:read',
    'agents:types:read',
    'triggers:read',
    'platform:grants:read',
    'platform:roles:read',
    'platform:analytics:read',
  ]);

  it('lights a tab and not the page under it, and reports the parent and group', () => {
    expect(findActive(layout, here('/catalogs', 'bundles'))).toEqual({
      groupId: 'control-plane',
      itemId: 'skills',
      childId: 'skills.bundles',
    });
    expect(findActive(layout, here('/catalogs'))).toEqual({
      groupId: 'control-plane',
      itemId: 'skills',
      childId: null,
    });
  });

  it('lights the Deliveries tab of Triggers', () => {
    expect(findActive(layout, here('/triggers', 'deliveries')).childId).toBe('triggers.deliveries');
    expect(findActive(layout, here('/triggers')).childId).toBeNull();
  });

  it('finds a page in a later group', () => {
    expect(findActive(layout, here('/policy/roles'))).toEqual({
      groupId: 'platform',
      itemId: 'policy',
      childId: 'policy.roles',
    });
    expect(findActive(layout, here('/policy/overview')).childId).toBeNull();
    expect(findActive(layout, here('/model-gateway/analytics/principals/p1')).childId).toBe(
      'model-gateway.analytics',
    );
  });

  it('keeps Integrations open on an MCP server page', () => {
    expect(findActive(layout, here('/mcp-gateway/github'))).toEqual({
      groupId: 'control-plane',
      itemId: 'integrations',
      childId: 'integrations.mcp-servers',
    });
  });

  it('reports nothing for a page with no entry', () => {
    expect(findActive(layout, here('/profile'))).toEqual({
      groupId: null,
      itemId: null,
      childId: null,
    });
  });
});

describe('open state', () => {
  const groups = resolveLayout(NAV_GROUPS, ['platform:grants:read']);
  const none = { groupId: null, itemId: null, childId: null };
  const inPolicy = { groupId: 'platform', itemId: 'policy', childId: 'policy.roles' };

  it('opens only the group that holds the page by default', () => {
    const open = groups.map((g) => isGroupOpen(groups, g.id, inPolicy, { groupOpen: {} }));
    expect(open).toEqual([false, false, true]);
  });

  it('opens the first group on a page no group holds', () => {
    const open = groups.map((g) => isGroupOpen(groups, g.id, none, { groupOpen: {} }));
    expect(open).toEqual([true, false, false]);
  });

  it('follows what the person chose, either way', () => {
    const chosen = { groupOpen: { 'control-plane': true, platform: false } };
    const open = groups.map((g) => isGroupOpen(groups, g.id, inPolicy, chosen));
    expect(open).toEqual([true, false, false]);
  });

  it('ignores a choice about a group that is gone or hidden', () => {
    expect(isGroupOpen(groups, 'control-plane', none, { groupOpen: { retired: true } })).toBe(true);
  });

  it('opens a branch the person opened, and the branch of the active child', () => {
    expect(isBranchOpen('skills', none, { openBranches: ['skills'] })).toBe(true);
    expect(isBranchOpen('skills', none, { openBranches: [] })).toBe(false);
    expect(isBranchOpen('policy', inPolicy, { openBranches: ['retired-item'] })).toBe(true);
    // On the parent's own page the branch stays as the person left it.
    expect(
      isBranchOpen(
        'policy',
        { groupId: 'platform', itemId: 'policy', childId: null },
        {
          openBranches: [],
        },
      ),
    ).toBe(false);
  });
});
