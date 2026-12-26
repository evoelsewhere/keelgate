/** Unit tests for the search minimum and the bundle slug rules, which follow skills-service's. */
import { describe, expect, it } from 'vitest';
import {
  WHOLE_LIBRARY,
  browseQuery,
  isBundleSlug,
  movedTab,
  slugFromName,
  slugText,
  toBrowse,
  toSearch,
  toTab,
} from './index';

describe('toSearch', () => {
  it.each([
    ['👍👍', ''],
    ['👍👍👍', '👍👍👍'],
    ['  pd ', ''],
    [' pdf ', 'pdf'],
  ])('reads %j as %j', (text, search) => {
    expect(toSearch(text)).toBe(search);
  });
});

describe('bundle slugs', () => {
  it.each([
    ['Code review kit', 'code-review-kit'],
    ['  PDF & Word!  ', 'pdf-word'],
    ['Équipe 2', 'quipe-2'],
    ['x'.repeat(70), 'x'.repeat(63)],
    ['a'.repeat(62) + ' b', 'a'.repeat(62)],
  ])('suggests %j as %j', (name, slug) => {
    expect(slugFromName(name)).toBe(slug);
    expect(isBundleSlug(slug)).toBe(true);
  });

  it('keeps a typed trailing hyphen so the next word can follow, and refuses it as a slug', () => {
    expect(slugText('Code-')).toBe('code-');
    expect(isBundleSlug('code-')).toBe(false);
    expect(isBundleSlug('')).toBe(false);
  });

  it('opens the Bundles tab only for tab=bundles', () => {
    expect(toTab('bundles')).toBe('bundles');
    expect(toTab(['bundles'])).toBe('library');
    expect(toTab(undefined)).toBe('library');
  });
});

describe('the library’s address', () => {
  const read = (query: string) => toBrowse(Object.fromEntries(new URLSearchParams(query)));

  it.each([
    '',
    '?type=plugins',
    '?type=skills&source=team-skills&used=yes&search=pdf&page=3',
    '?used=no',
    '?favourites=1',
  ])('reads %j and writes it again', (query) => {
    expect(browseQuery(read(query))).toBe(query);
  });

  it('reads what a source was called before, and keeps to the first page for a wrong one', () => {
    expect(read('?marketplace=team-skills&page=-2')).toEqual({
      ...WHOLE_LIBRARY,
      source: 'team-skills',
    });
    expect(read('?type=other&used=maybe&search=ab')).toEqual(WHOLE_LIBRARY);
  });
});

describe('movedTab', () => {
  it.each([
    [{ tab: 'plugins' }, '/catalogs?type=plugins'],
    [{ tab: 'sources' }, '/catalogs/sources'],
    [{ tab: 'sources', add: 'acme/market' }, '/catalogs/sources?add=acme%2Fmarket'],
    [{ tab: 'bundles' }, null],
    [{ marketplace: 'team-skills' }, null],
  ])('sends %j to %s', (query, to) => {
    expect(movedTab(query)).toBe(to);
  });
});
