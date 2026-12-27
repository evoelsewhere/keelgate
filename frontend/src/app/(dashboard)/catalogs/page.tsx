// RSC: loads the page of the library that the address names, its sources and the tenant's bundles.

import { redirect } from 'next/navigation';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { Loaded } from '@keelgate/server/load-failure';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { readPreferences } from '../_preferences/preferences-server';
import { CatalogsShell } from './_components/catalogs-shell';
import { loadLibrary } from './_services/library-server';
import { loadBundles, loadMarketplaces, loadSources } from './_services/skills-server';
import { EMPTY_LIBRARY, movedTab, toBrowse } from './_types';

interface CatalogsRouteProps {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}

const errorOf = (result: Loaded<unknown>) =>
  result.ok ? null : { status: result.status, message: result.message };

export default async function CatalogsRoute({ searchParams }: CatalogsRouteProps) {
  const query = await searchParams;
  const moved = movedTab(query);
  if (moved) redirect(moved);
  const browse = toBrowse(query);
  const session = await getSession();

  if (!isSessionValid(session)) {
    const expired = { status: 401, message: loadErrorMessage(401, 'Skills') };
    return (
      <CatalogsShell
        library={{ browse, page: EMPTY_LIBRARY, error: expired }}
        sources={[]}
        sourcesError={null}
        marketplaces={[]}
        initialBundles={[]}
        initialBundlesError={expired}
      />
    );
  }

  const { accessToken } = session;
  // The library reads who has what from the bundles that the Bundles page shows.
  const reading = loadBundles(accessToken);
  const [library, sources, marketplaces, bundles] = await Promise.all([
    readPreferences(accessToken).then((stored) =>
      loadLibrary(accessToken, browse, stored?.skills.favouriteSkills ?? null, reading),
    ),
    loadSources(accessToken),
    loadMarketplaces(accessToken),
    reading,
  ]);

  return (
    <CatalogsShell
      library={{
        browse,
        page: library.ok ? library.data : EMPTY_LIBRARY,
        error: errorOf(library),
      }}
      sources={sources.ok ? sources.data : []}
      sourcesError={errorOf(sources)}
      marketplaces={marketplaces.ok ? marketplaces.data : []}
      initialBundles={bundles.ok ? bundles.data : []}
      initialBundlesError={errorOf(bundles)}
    />
  );
}
