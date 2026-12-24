'use client';

/**
 * @tier 3 — integrations-scoped. The Integrations page: the integrations, connections and MCP
 * servers lists, which share one address. The top bar goes between them.
 */

import { Suspense, use } from 'react';
import { useSearchParams } from 'next/navigation';
import { Skeleton, Stack } from '@keelgate/hades';
import { PageHeader, useIntegrationSummaries } from '@keelgate/components';
import type { IntegrationSummary } from '@keelgate/components';
import { hasScopeCovering } from '@keelgate/lib/permissions';
import {
  INTEGRATIONS_TAB_PARAM,
  INTEGRATIONS_TABS,
  type IntegrationsTab,
} from '@keelgate/lib/routing';
import { usePermissions } from '../../_components/permissions-provider';
import { ConnectionsPage } from '../../connections/_components/connections-page';
import type { ConnectionRow } from '../../connections/_types';
import { McpServersPage } from '../../mcp-gateway/_components/mcp-servers-page';
import type { McpServerRow } from '../../mcp-gateway/_types';
import { ServerFormFromPlugin } from '../../mcp-gateway/_components/server-form-from-plugin';
import { IntegrationsPage } from './integrations-page';

const TABS: Record<IntegrationsTab, { title: string; description: string; scope?: string }> = {
  integrations: {
    title: 'Integrations',
    description: 'GitHub, Slack and the other systems your agents work with.',
    scope: 'platform:integrations:read',
  },
  connections: {
    title: 'Connections',
    description: 'The accounts your agents act with in other systems.',
    scope: 'platform:connections:read',
  },
  'mcp-servers': { title: 'MCP servers', description: 'The servers that give your agents tools.' },
};

export interface ConnectionsData {
  rows: ConnectionRow[];
  error: string | null;
  usedByError: string | null;
  apiAuthoring?: boolean;
}

export interface McpServersData {
  servers: McpServerRow[];
  error: string | null;
  apiAuthoring?: boolean;
}

/** The server reads both lists without waiting on them, so the page renders at once. */
export interface IntegrationsTabsProps {
  connections: Promise<ConnectionsData>;
  mcpServers: Promise<McpServersData>;
}

function isTab(value: string | null): value is IntegrationsTab {
  return INTEGRATIONS_TABS.some((tab) => tab === value);
}

function ConnectionsTab({
  data,
  integrations,
}: {
  data: Promise<ConnectionsData>;
  integrations: ReadonlyMap<string, IntegrationSummary>;
}) {
  const { rows, error, usedByError, apiAuthoring } = use(data);
  return (
    <ConnectionsPage
      rows={rows}
      error={error}
      usedByError={usedByError}
      apiAuthoring={apiAuthoring}
      integrations={integrations}
    />
  );
}

function McpServersTab({
  data,
  integrations,
}: {
  data: Promise<McpServersData>;
  integrations: ReadonlyMap<string, IntegrationSummary>;
}) {
  const { servers, error, apiAuthoring } = use(data);
  // Set by a plugin's "Connect".
  const add = useSearchParams().get('add');
  return (
    <>
      <McpServersPage
        servers={servers}
        error={error}
        apiAuthoring={apiAuthoring}
        integrations={integrations}
      />
      {add && !error && (
        <ServerFormFromPlugin key={add} add={add} servers={servers} apiAuthoring={apiAuthoring} />
      )}
    </>
  );
}

/** Rows, as the lists of the tabs draw them. */
const LOADING = (
  <Stack gap="snug" aria-busy="true">
    {[1, 2, 3, 4].map((row) => (
      <Skeleton key={row} shape="block" width="full" size="md" />
    ))}
  </Stack>
);

export function IntegrationsTabs({ connections, mcpServers }: IntegrationsTabsProps) {
  const { scopes, loaded } = usePermissions();
  // Read on mount alongside the Integrations tab's own list, sharing its request.
  const integrations = useIntegrationSummaries();
  // The top bar's changes of the address reach useSearchParams through Next's history patch.
  const urlTab = useSearchParams().get(INTEGRATIONS_TAB_PARAM) ?? 'integrations';

  // A tab whose list the reader cannot read is not shown. Until the session loads, none is:
  // a tab shown and then taken away would have read a list the reader may not see.
  const visible = INTEGRATIONS_TABS.filter((tab) => {
    const scope = TABS[tab].scope;
    return !scope || hasScopeCovering(scopes, scope);
  });
  // MCP servers needs no scope and is always visible.
  const selected =
    isTab(urlTab) && visible.includes(urlTab) ? urlTab : (visible[0] ?? 'mcp-servers');

  return (
    <Stack gap="comfortable">
      <PageHeader
        title={TABS[selected].title}
        about="An integration brings events in as triggers, gives agents a connection to act with, and offers tools through an MCP server."
        description={TABS[selected].description}
      />
      {loaded ? (
        <>
          {/* Every visible tab stays mounted and only the selected one shows, so a search
              or a selection on one tab survives a visit to another. */}
          {visible.map((tab) => (
            <Stack key={tab} style={selected === tab ? undefined : { display: 'none' }}>
              {tab === 'integrations' ? (
                <IntegrationsPage />
              ) : (
                <Suspense fallback={LOADING}>
                  {tab === 'connections' ? (
                    <ConnectionsTab data={connections} integrations={integrations} />
                  ) : (
                    <McpServersTab data={mcpServers} integrations={integrations} />
                  )}
                </Suspense>
              )}
            </Stack>
          ))}
        </>
      ) : (
        LOADING
      )}
    </Stack>
  );
}
