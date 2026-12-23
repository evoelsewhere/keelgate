'use client';

/**
 * @tier 3 — integrations-scoped. The Integrations page: the integrations, connections and MCP
 * servers lists as tabs.
 */

import { Suspense, use } from 'react';
import { useSearchParams } from 'next/navigation';
import { Skeleton, Stack, Tabs, TabsContent, TabsList, TabsTrigger } from '@keelgate/hades';
import { PageHeader, useIntegrationSummaries } from '@keelgate/components';
import type { IntegrationSummary } from '@keelgate/components';
import { hasScopeCovering } from '@keelgate/lib/permissions';
import {
  APP_ROUTES,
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

const TABS: Record<IntegrationsTab, { label: string; scope?: string }> = {
  integrations: { label: 'Integrations', scope: 'platform:integrations:read' },
  connections: { label: 'Connections', scope: 'platform:connections:read' },
  'mcp-servers': { label: 'MCP servers' },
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
  // The page's own tab writes reach useSearchParams through Next's history.replaceState patch.
  const urlTab = useSearchParams().get(INTEGRATIONS_TAB_PARAM) ?? 'integrations';

  // A tab whose list the reader cannot read is not shown. Until the session loads, none is:
  // a tab shown and then taken away would have read a list the reader may not see.
  const visible = INTEGRATIONS_TABS.filter((tab) => {
    const scope = TABS[tab].scope;
    return !scope || hasScopeCovering(scopes, scope);
  });
  // MCP servers needs no scope and is always visible.
  const selected = isTab(urlTab) && visible.includes(urlTab) ? urlTab : visible[0];

  const select = (value: string) => {
    if (!isTab(value)) return;
    // Replace keeps tab changes out of the history and skips a server render of the page.
    const href = APP_ROUTES.integrations.tab(value, new URLSearchParams(window.location.search));
    window.history.replaceState(null, '', href);
  };

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Integrations"
        about="An integration brings events in as triggers, gives agents a connection to act with, and offers tools through an MCP server."
        description="GitHub, Slack and the other systems your agents work with."
      />
      {loaded ? (
        <Tabs value={selected} onValueChange={select}>
          <TabsList>
            {visible.map((tab) => (
              <TabsTrigger key={tab} value={tab}>
                {TABS[tab].label}
              </TabsTrigger>
            ))}
          </TabsList>
          {/* Every visible tab stays mounted and only the selected one shows, so a search
              or a selection on one tab survives a visit to another. */}
          {visible.map((tab) => (
            <TabsContent key={tab} value={tab} forceMount hidden={selected !== tab}>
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
            </TabsContent>
          ))}
        </Tabs>
      ) : (
        LOADING
      )}
    </Stack>
  );
}
