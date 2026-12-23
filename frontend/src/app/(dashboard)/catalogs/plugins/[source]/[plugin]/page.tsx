// RSC: loads one plugin.

import Link from 'next/link';
import { Button, Icon, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { loadPlugin } from '../../../_services/skills-server';
import { decodeParam } from '../../../_types';
import { PluginDetailView } from './_components/plugin-detail';
import { PluginLoadState } from './_components/plugin-load-state';

interface PluginPageProps {
  params: Promise<{ source: string; plugin: string }>;
}

export default async function PluginPage({ params }: PluginPageProps) {
  const route = await params;
  const session = await getSession();
  const result = isSessionValid(session)
    ? await loadPlugin(session.accessToken, decodeParam(route.source), decodeParam(route.plugin))
    : { ok: false as const, status: 401, message: loadErrorMessage(401, 'this plugin') };

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" asChild>
          <Link href={APP_ROUTES.catalogs.plugins}>
            <Icon name="arrow-left" size="xs" />
            Plugins
          </Link>
        </Button>
      </Stack>

      {result.ok ? (
        <PluginDetailView plugin={result.data} />
      ) : (
        <PluginLoadState status={result.status} message={result.message} />
      )}
    </Stack>
  );
}
