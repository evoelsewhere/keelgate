// RSC: loads one skill by its folder path, the Marketplaces, and the bundles for its Bundles card.

import Link from 'next/link';
import { Button, Icon, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import {
  loadBundles,
  loadMarketplaces,
  loadSkill,
  loadSource,
} from '../../../_services/skills-server';
import { browseQuery, decodeParam, toBrowse } from '../../../_types';
import { SkillDetail } from './_components/skill-detail';
import { SkillLoadState } from './_components/skill-load-state';

interface SkillPageProps {
  params: Promise<{ marketplace: string; path: string[] }>;
  /** The overview's browse values, carried so the Skills link returns to the same results. */
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}

export default async function SkillPage({ params, searchParams }: SkillPageProps) {
  const [route, query] = await Promise.all([params, searchParams]);
  const marketplace = decodeParam(route.marketplace);
  const path = route.path.map(decodeParam).join('/');
  const session = await getSession();
  const [result, marketplaces, bundles, source] = isSessionValid(session)
    ? await Promise.all([
        loadSkill(session.accessToken, marketplace, path),
        loadMarketplaces(session.accessToken),
        loadBundles(session.accessToken),
        loadSource(session.accessToken, marketplace),
      ])
    : [
        { ok: false as const, status: 401, message: loadErrorMessage(401, 'this skill') },
        null,
        null,
        null,
      ];
  // A declared Marketplace is read from GitHub; an imported or uploaded source is not.
  const stored = !source
    ? undefined
    : !source.ok
      ? ('unknown' as const)
      : source.data.declared
        ? undefined
        : { slug: source.data.slug, name: source.data.name };
  const overview = `${APP_ROUTES.catalogs.root}${browseQuery(toBrowse(query))}`;

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" asChild>
          <Link href={overview}>
            <Icon name="arrow-left" size="xs" />
            Skills
          </Link>
        </Button>
      </Stack>

      {result.ok ? (
        <SkillDetail
          skill={result.data}
          marketplace={
            marketplaces?.ok ? marketplaces.data.find((m) => m.slug === marketplace) : undefined
          }
          marketplaces={marketplaces?.ok ? marketplaces.data : []}
          bundles={bundles?.ok ? bundles.data : []}
          bundlesError={bundles && !bundles.ok ? bundles.message : undefined}
          {...(stored && { stored })}
        />
      ) : (
        <SkillLoadState status={result.status} message={result.message} overview={overview} />
      )}
    </Stack>
  );
}
