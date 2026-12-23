// RSC: loads one plugin, the bundles it can go into, and the MCP servers its remote servers may be.

import Link from 'next/link';
import { Button, Icon, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { consoleEditable } from '../../../../mcp-gateway/_components/server-form';
import { fetchMcpServers } from '../../../../mcp-gateway/_services/mcp-server';
import { loadBundles, loadMarketplaces, loadPlugin } from '../../../_services/skills-server';
import { decodeParam } from '../../../_types';
import { PluginDetailView } from './_components/plugin-detail';
import { PluginLoadState } from './_components/plugin-load-state';

interface PluginPageProps {
  params: Promise<{ source: string; plugin: string }>;
}

export default async function PluginPage({ params }: PluginPageProps) {
  const route = await params;
  const session = await getSession();
  const [result, bundles, servers, marketplaces] = isSessionValid(session)
    ? await Promise.all([
        loadPlugin(session.accessToken, decodeParam(route.source), decodeParam(route.plugin)),
        loadBundles(session.accessToken),
        fetchMcpServers(session.accessToken),
        loadMarketplaces(session.accessToken),
      ])
    : [
        { ok: false as const, status: 401, message: loadErrorMessage(401, 'this plugin') },
        null,
        null,
        null,
      ];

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
        <PluginDetailView
          key={`${result.data.source}/${result.data.name}`}
          plugin={result.data}
          bundles={bundles?.ok ? bundles.data : []}
          bundlesError={bundles && !bundles.ok ? bundles.message : undefined}
          servers={servers?.ok ? servers.servers.map((s) => s.name) : undefined}
          fileServers={
            servers?.ok
              ? servers.servers.filter((s) => !consoleEditable(s)).map((s) => s.name)
              : undefined
          }
          marketplaces={marketplaces?.ok ? marketplaces.data : []}
        />
      ) : (
        <PluginLoadState status={result.status} message={result.message} />
      )}
    </Stack>
  );
}
