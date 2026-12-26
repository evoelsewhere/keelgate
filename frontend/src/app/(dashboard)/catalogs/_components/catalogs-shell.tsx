'use client';

/** @tier 3 — catalogs-scoped. Client boundary: holds the library and the bundles for the two pages that show them. */

import type { Marketplace, SkillSourceSummary } from '@keelgate/shared/api';
import { BundlesProvider } from '../_context/bundles-context';
import { LibraryProvider } from '../_context/library-context';
import type { InitialLibrary } from '../_hooks/use-library';
import type { BundleRow, SkillsLoadError } from '../_types';
import { CatalogsPage } from './catalogs-page';

export interface CatalogsShellProps {
  library: InitialLibrary;
  sources: SkillSourceSummary[];
  sourcesError: SkillsLoadError | null;
  marketplaces: Marketplace[];
  initialBundles: BundleRow[];
  initialBundlesError: SkillsLoadError | null;
}

export function CatalogsShell({
  library,
  sources,
  sourcesError,
  marketplaces,
  initialBundles,
  initialBundlesError,
}: CatalogsShellProps) {
  return (
    <LibraryProvider initial={library}>
      <BundlesProvider initialData={initialBundles} initialError={initialBundlesError}>
        <CatalogsPage sources={sources} sourcesError={sourcesError} marketplaces={marketplaces} />
      </BundlesProvider>
    </LibraryProvider>
  );
}
