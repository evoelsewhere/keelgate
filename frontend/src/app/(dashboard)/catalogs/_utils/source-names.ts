/** What the library calls its sources. */

import type { SkillSourceSummary } from '@keelgate/shared/api';
import { marketplaceLabel, UPLOADS_SLUG } from '../_types';

export interface NamedSource {
  slug: string;
  label: string;
  /** Written by the viewer's own organization, said where others are listed beside it. */
  internal: boolean;
  updateAvailable: boolean;
}

/**
 * A source by its repository, as a person knows it. Two of one repository, such as two of its
 * folders, say their own names too.
 */
export function namedSources(sources: SkillSourceSummary[]): NamedSource[] {
  const mixed = sources.some((s) => s.origin !== 'internal');
  return sources.map((source) => {
    const { slug, name, repository, origin, updateAvailable } = source;
    const twice = sources.some(
      (s) => s.slug !== slug && !!repository && s.repository === repository,
    );
    const label = marketplaceLabel({ slug, repository: repository ?? '' });
    return {
      slug,
      label: twice ? `${label} (${name})` : label === slug ? name : label,
      internal: mixed && origin === 'internal' && slug !== UPLOADS_SLUG,
      updateAvailable,
    };
  });
}

/** A source that the list does not have, which happens while the list cannot be read, by its slug. */
export const sourceNamed = (sources: NamedSource[], slug: string): NamedSource =>
  sources.find((s) => s.slug === slug) ?? {
    slug,
    label: marketplaceLabel({ slug, repository: '' }),
    internal: false,
    updateAvailable: false,
  };
