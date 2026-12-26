/** Unit tests for the library as one list: its order, its pages, its numbers and who has what. */
import { describe, expect, it } from 'vitest';
import type { BundlePlugin, PluginSummary, SkillSummary } from '@keelgate/shared/api';
import { PAGE_SIZE, WHOLE_LIBRARY, type BundleRow, type LibraryBrowse } from '../_types';
import { libraryItems, libraryPage } from './library';

const skill = (path: string, title = path, marketplace = 'team') =>
  ({ marketplace, path, name: path, title, description: '' }) as SkillSummary;
const plugin = (name: string, title = name, source = 'team') =>
  ({ source, name, title, description: '' }) as PluginSummary;
const agent = (name: string) => ({ slug: name.toLowerCase(), name });
const bundle = (slug: string, holds: Partial<BundleRow>): BundleRow =>
  ({ slug, name: slug, skills: [], agents: [], ...holds }) as BundleRow;

const show = (
  items: ReturnType<typeof libraryItems>,
  browse: Partial<LibraryBrowse> = {},
  favourites: string[] = [],
) => libraryPage(items, { ...WHOLE_LIBRARY, ...browse }, favourites);
const titles = (page: { items: { title: string }[] }) => page.items.map((i) => i.title);

describe('the order and the pages', () => {
  // 23 skills and 9 plugins whose titles take turns, so that pages hold both kinds.
  const skills = Array.from({ length: 23 }, (_, i) => skill(`s${i}`, `Item ${i % 10} skill ${i}`));
  const plugins = Array.from({ length: 9 }, (_, i) => plugin(`p${i}`, `item ${i} plugin`));

  it('shows every item once over the pages, in one order, with one total', () => {
    const items = libraryItems(skills, plugins, []);
    const pages = [1, 2, 3, 4].map((page) => show(items, { page }));

    expect(pages.map((p) => p.items.length)).toEqual([10, 10, 10, 2]);
    expect(pages.map((p) => p.total)).toEqual([32, 32, 32, 32]);
    const keys = pages.flatMap((p) => p.items.map((i) => i.key));
    expect(new Set(keys).size).toBe(32);
    expect(new Set(pages[0]!.items.map((i) => i.kind))).toEqual(new Set(['skill', 'plugin']));

    // The answers of the services can come in another order; the pages do not change.
    const again = libraryItems([...skills].reverse(), [...plugins].reverse(), []);
    expect([1, 2, 3, 4].flatMap((page) => show(again, { page }).items.map((i) => i.key))).toEqual(
      keys,
    );
  });

  it('keeps apart what has one title, and lists a skill that came twice once', () => {
    const items = libraryItems(
      [skill('review', 'Review'), skill('review', 'Review'), skill('review', 'Review', 'other')],
      [plugin('review', 'Review')],
      [],
    );

    expect(items.map((i) => i.key)).toEqual([
      'plugin:team/review',
      'skill:other:review',
      'skill:team:review',
    ]);
  });

  it('sorts as a person does, whatever the case and the accents', () => {
    const items = libraryItems(
      [skill('a', 'zebra'), skill('b', 'Café')],
      [plugin('c', 'cache')],
      [],
    );
    expect(titles(show(items))).toEqual(['cache', 'Café', 'zebra']);
  });

  it('shows the last page for one past the end', () => {
    const page = show(libraryItems(skills, plugins, []), { page: 99 });
    expect(page.offset).toBe(3 * PAGE_SIZE);
    expect(page.items).toHaveLength(2);
    expect(show([], { page: 5 })).toMatchObject({ items: [], total: 0, offset: 0 });
  });
});

describe('the numbers of the filters', () => {
  const items = libraryItems(
    [skill('a'), skill('b'), skill('c', 'c', 'other')],
    [plugin('p'), plugin('q', 'q', 'other')],
    [bundle('kit', { skills: [skill('a')] as never, agents: [agent('Coder')] })],
  );

  it('counts each choice under the other filters', () => {
    const page = show(items, { kind: 'skill', source: 'team' });
    expect(titles(page)).toEqual(['a', 'b']);
    expect(page.total).toBe(2);
    expect(page.kinds).toEqual({ skill: 2, plugin: 1 });
    expect(page.sources).toEqual({ team: 2, other: 1 });
  });

  it('shows what an agent has, what none has, and the favourites', () => {
    expect(titles(show(items, { show: 'used' }))).toEqual(['a']);
    expect(titles(show(items, { show: 'unused' }))).toEqual(['b', 'c', 'p', 'q']);
    const favourites = show(items, { show: 'favourites' }, ['other:c', 'gone:x']);
    expect(titles(favourites)).toEqual(['c']);
    expect(favourites.kinds).toEqual({ skill: 1, plugin: 0 });
  });
});

describe('who has what', () => {
  const kit = (holds: Partial<BundlePlugin>) =>
    ({ source: 'team', name: 'kit', skills: [], ...holds }) as unknown as BundlePlugin;

  it('names each agent once, over all the bundles that bring the item', () => {
    const [item] = libraryItems(
      [skill('a')],
      [],
      [
        bundle('one', { skills: [skill('a')] as never, agents: [agent('Writer'), agent('Coder')] }),
        bundle('two', { skills: [skill('a')] as never, agents: [agent('Coder')] }),
      ],
    );
    expect(item!.agents).toEqual([agent('Coder'), agent('Writer')]);
    expect(item!.bundles).toEqual([
      { slug: 'one', name: 'one' },
      { slug: 'two', name: 'two' },
    ]);
  });

  it('counts a skill that a plugin of the bundle brings', () => {
    const items = libraryItems(
      [skill('kit/skills/a'), skill('kit/skills/b')],
      [plugin('kit')],
      [
        bundle('one', {
          plugins: [kit({ skills: [skill('kit/skills/a')] as never })],
          agents: [agent('Coder')],
        }),
      ],
    );
    const agents = Object.fromEntries(items.map((i) => [i.key, i.agents]));
    expect(agents).toEqual({
      'plugin:team/kit': [agent('Coder')],
      'skill:team:kit/skills/a': [agent('Coder')],
      'skill:team:kit/skills/b': [],
    });
  });

  it('says nothing where the agents or the bundles cannot be read', () => {
    const hidden = bundle('one', { skills: [skill('a')] as never, agents: null });
    const [held, free] = libraryItems([skill('a'), skill('b')], [], [hidden]);
    expect(held).toMatchObject({ agents: null, bundles: [{ slug: 'one', name: 'one' }] });
    expect(free).toMatchObject({ agents: null, bundles: [] });
    expect(libraryItems([skill('a')], [], null)[0]).toMatchObject({ agents: null, bundles: null });
  });
});
