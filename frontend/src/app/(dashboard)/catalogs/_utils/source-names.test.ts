/** Unit tests for the names of the sources in the library. */
import { describe, expect, it } from 'vitest';
import { sourceSummary } from '../_components/source-story-fixtures';
import { namedSources, sourceNamed } from './source-names';

const labels = (sources: Parameters<typeof namedSources>[0]) =>
  namedSources(sources).map((s) => s.label);

describe('namedSources', () => {
  it('names a source by its repository, and uploads by what they are', () => {
    const uploads = sourceSummary({ slug: 'uploads', kind: 'upload', repository: undefined });
    expect(labels([sourceSummary(), uploads])).toEqual(['acme/market', 'Uploads']);
  });

  it('tells two sources of one repository apart by their names', () => {
    const docs = sourceSummary({ slug: 'docs', name: 'Docs', folder: 'docs' });
    expect(labels([sourceSummary(), docs])).toEqual([
      'acme/market (Acme tools)',
      'acme/market (Docs)',
    ]);
  });

  it('says "internal" only beside sources of others', () => {
    const own = sourceSummary({ slug: 'own', repository: 'acme/own', origin: 'internal' });
    expect(namedSources([own])[0]!.internal).toBe(false);
    expect(namedSources([own, sourceSummary()]).map((s) => s.internal)).toEqual([true, false]);
  });

  it('falls back to the slug of a source that is not listed', () => {
    expect(sourceNamed([], 'gone').label).toBe('gone');
  });
});
