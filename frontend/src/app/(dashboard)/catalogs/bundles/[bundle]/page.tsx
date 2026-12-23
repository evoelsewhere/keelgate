// RSC: loads one bundle, the agents it is assigned to and the Marketplaces its wizard searches.

import Link from 'next/link';
import { Button, Icon, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { loadBundle, loadBundleAgents, loadMarketplaces } from '../../_services/skills-server';
import { decodeParam } from '../../_types';
import { BundleDetail } from './_components/bundle-detail';
import { BundleLoadState } from './_components/bundle-load-state';

interface BundlePageProps {
  params: Promise<{ bundle: string }>;
}

export default async function BundlePage({ params }: BundlePageProps) {
  const slug = decodeParam((await params).bundle);
  const session = await getSession();
  const [bundle, agents, marketplaces] = isSessionValid(session)
    ? await Promise.all([
        loadBundle(session.accessToken, slug),
        loadBundleAgents(session.accessToken, slug),
        loadMarketplaces(session.accessToken),
      ])
    : [{ ok: false as const, status: 401, message: loadErrorMessage(401, 'this bundle') }];

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" asChild>
          <Link href={APP_ROUTES.catalogs.bundles}>
            <Icon name="arrow-left" size="xs" />
            Bundles
          </Link>
        </Button>
      </Stack>

      {bundle.ok ? (
        <BundleDetail
          initialBundle={bundle.data}
          agents={agents?.ok ? agents.data : null}
          marketplaces={marketplaces?.ok ? marketplaces.data : []}
        />
      ) : (
        <BundleLoadState status={bundle.status} message={bundle.message} />
      )}
    </Stack>
  );
}
