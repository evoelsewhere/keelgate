'use client';

/**
 * @tier 3 — catalogs-scoped. The two pages of "Skills & plugins", which share an address: the library
 * and the bundles. The top bar goes between them.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { Button, EmptyState, Icon, Stack } from '@keelgate/hades';
import { PageHeader, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Marketplace, SkillSourceSummary } from '@keelgate/shared/api';
import { useHasScope } from '../../_components/permissions-provider';
import { useBundlesContext } from '../_context/bundles-context';
import { useLibraryContext } from '../_context/library-context';
import { useAddSkills } from '../_hooks/use-add-skills';
import {
  BUNDLES_WRITE_SCOPE,
  isFiltered,
  toTab,
  type CatalogTab,
  type SkillsLoadError,
} from '../_types';
import { namedSources } from '../_utils/source-names';
import { BundleTable } from './bundle-table';
import { BundleWizard } from './bundle-wizard';
import { EmptyLibrary, Library } from './library';
import { LoadErrorAlert } from './load-error-alert';

/** What the page that the address names is called, and is for. */
const HEADINGS: Record<CatalogTab, { title: string; description: string }> = {
  library: { title: 'Library', description: 'Everything you can give an agent.' },
  bundles: {
    title: 'Bundles',
    description:
      'A bundle is a set of skills and plugins you give to agents, so a change of the set reaches them all.',
  },
};

interface Props {
  sources: SkillSourceSummary[];
  /** Why the sources could not be loaded. The library still shows. */
  sourcesError: SkillsLoadError | null;
  /** What the bundle wizard picks from. */
  marketplaces: Marketplace[];
}

export function CatalogsPage({ sources, sourcesError, marketplaces }: Props) {
  const { browse, page, error } = useLibraryContext();
  const { bundles, error: bundlesError } = useBundlesContext();
  const router = useRouter();
  const wide = useIsWide();
  // The address holds the page; Next passes replaceState on to useSearchParams.
  const tab = toTab(useSearchParams()?.get('tab'));
  const canBundle = useHasScope(BUNDLES_WRITE_SCOPE);
  const [creating, setCreating] = useState(false);
  const add = useAddSkills();

  const size = wide ? 'sm' : 'lg';
  const addButton = add.allowed && (
    <Button size={size} onClick={add.open}>
      <Icon name="plus" size="xs" />
      Add
    </Button>
  );
  const newBundle = canBundle && (
    <Button size={size} onClick={() => setCreating(true)}>
      <Icon name="plus" size="xs" />
      New bundle
    </Button>
  );
  // No source at all, as far as the sources and the list itself can say.
  const nothingYet =
    sources.length === 0 &&
    !sourcesError &&
    !error &&
    !isFiltered(browse) &&
    page.total === 0 &&
    page.failures.length === 0;
  // An empty page offers its one step in the middle, so the header does not say it again.
  const primaryAction =
    tab === 'library' ? !nothingYet && addButton : bundles.length > 0 && !bundlesError && newBundle;

  return (
    <Stack gap="comfortable">
      <PageHeader {...HEADINGS[tab]} {...(primaryAction && { primaryAction })} />
      {tab === 'library' && sourcesError && (
        <LoadErrorAlert title="Sources did not load" error={sourcesError} />
      )}
      {tab === 'library' ? (
        nothingYet ? (
          <EmptyLibrary add={addButton || undefined} />
        ) : (
          <Library sources={namedSources(sources)} />
        )
      ) : nothingYet && bundles.length === 0 && !bundlesError ? (
        <NothingToBundle />
      ) : (
        <BundleTable newBundle={newBundle || undefined} />
      )}
      {add.dialog}
      {creating && (
        <BundleWizard
          marketplaces={marketplaces}
          onClose={() => setCreating(false)}
          onSaved={(b) => router.push(APP_ROUTES.catalogs.bundle(b.slug))}
        />
      )}
    </Stack>
  );
}

/** With an empty library there is nothing to put in a bundle, so the first step is there. */
function NothingToBundle() {
  return (
    <EmptyState
      icon="library"
      title="No bundles yet"
      description="The library is empty. Add a skill or a plugin there first, then make a bundle of it."
      action={
        <Button asChild variant="outline" size="sm">
          <Link href={APP_ROUTES.catalogs.root}>Go to the library</Link>
        </Button>
      }
    />
  );
}
