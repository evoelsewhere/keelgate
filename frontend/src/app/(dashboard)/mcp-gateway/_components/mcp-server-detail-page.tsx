'use client';

/**
 * @tier 3 — mcp-gateway-scoped. One server: whether it works, its tools, how to connect a client
 * and what it is.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import type { McpCatalogTool } from '@keelgate/shared/api';
import { Alert, Anchor, Button, EmptyState, FactList, Stack, Text } from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import {
  DeleteItemDialog,
  IntegrationMark,
  LocalTime,
  PageHeader,
  ProviderLogo,
  useIntegrationSummaries,
  useMinWidth,
  useNow,
  useRefreshWhileConnecting,
} from '@keelgate/components';
import type { PageFact } from '@keelgate/components';
import { APP_ROUTES, CONNECTION_PARAM } from '@keelgate/lib/routing';
import { mcpServerUrl, PLATFORM_MCP_SERVER } from '@keelgate/lib/mcp';
import { useApiHost } from '@keelgate/lib/api-host';
import { buildDomainGroups, serverRollupScope } from '../_types';
import type { McpServerRow } from '../_types';
import { isEditableItem, type McpServerItem } from '@keelgate/shared/console-items';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { ReplaceServerCredentialDialog } from './replace-server-credential-dialog';
import { ServerFormDialog } from './server-form-dialog';
import { ConnectSection } from './connect-section';
import { HealthWords } from './health-words';
import { ServerAvatar } from './server-avatar';
import { adviceFor } from './server-advice';
import { actsAs, healthOf } from './server-words';
import { ToolList } from './tool-list';

interface McpServerDetailPageProps {
  serverSlug: string;
  server: McpServerRow | null;
  tools: McpCatalogTool[];
  error: string | null;
  /** False when the tenant takes its changes from files. */
  apiAuthoring?: boolean;
}

/** Up to this many tools, Connect comes first and the page is one column. */
const CONNECT_FIRST_UP_TO = 8;

const LIST = APP_ROUTES.integrations.tab('mcp-servers');

function Missing({ error }: { error: string | null }) {
  const router = useRouter();
  if (error) {
    return (
      <Stack role="alert">
        <EmptyState
          page
          icon="triangle-alert"
          title="This server did not load"
          description={error}
          action={
            <Button variant="outline" onClick={() => router.refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  }
  return (
    <EmptyState
      page
      icon="server"
      title="Server not found"
      description="It may have been removed, or you may not have access."
      action={
        <Anchor asChild>
          <Link href={LIST}>All MCP servers</Link>
        </Anchor>
      }
    />
  );
}

export function McpServerDetailPage({
  serverSlug,
  server,
  tools,
  error,
  apiAuthoring = true,
}: McpServerDetailPageProps) {
  if (error || !server) return <Missing error={error} />;
  return <Server key={serverSlug} server={server} tools={tools} apiAuthoring={apiAuthoring} />;
}

/** The facts only the management list has. */
function managedFacts(item: McpServerItem): Fact[] {
  return [
    { label: 'Server address', value: item.endpoint, mono: true },
    {
      label: 'Managed',
      value: item.managed_by === 'file' ? 'Managed in files' : 'In the console',
    },
    ...(item.auth_headers?.length
      ? [
          {
            label: 'Credential headers',
            value: item.auth_headers.map((h) => h.name).join(', '),
            mono: true,
          },
        ]
      : []),
    ...(item.credential_updated_at
      ? [{ label: 'Credential changed', value: <LocalTime at={item.credential_updated_at} /> }]
      : []),
  ];
}

type Change = 'edit' | 'credential' | 'delete';

function Server({
  server,
  tools,
  apiAuthoring,
}: {
  server: McpServerRow;
  tools: McpCatalogTool[];
  apiAuthoring: boolean;
}) {
  const router = useRouter();
  const holdsWrite = useHasScope('platform:mcp-servers:write');
  const locked = useTenantLocked();
  const item = server.item;
  const changeable = holdsWrite && apiAuthoring && !locked && isEditableItem(item);
  const [change, setChange] = useState<Change | null>(null);
  const connecting = item?.state === 'connecting';
  useRefreshWhileConnecting(connecting);
  const close = () => setChange(null);
  const saved = () => {
    close();
    router.refresh();
  };
  const now = useNow();
  const wide = useMinWidth(1280);
  const summary = useIntegrationSummaries().get(server.integration ?? '');
  const apiHost = useApiHost();
  const endpoint = mcpServerUrl(apiHost, server.name);

  const groups = buildDomainGroups(tools, server.name);
  const health = healthOf(server, now);
  const advice = adviceFor(server, health);
  const fewTools = server.tool_count <= CONNECT_FIRST_UP_TO;

  const facts: PageFact[] = [
    { label: 'Slug', value: server.name, mono: true, copy: server.name },
    { label: 'Type', value: server.global ? 'Global server' : 'Tenant server' },
    { label: 'Last read', value: health.detail || 'Never read' },
    ...(server.integration
      ? [
          {
            label: 'Integration',
            value: (
              <IntegrationMark
                integration={server.integration}
                provider={summary?.provider}
                displayName={summary?.displayName}
              />
            ),
          },
        ]
      : []),
  ];

  const about: Fact[] = [
    {
      label: 'Acts as',
      value: actsAs(server) === 'You' ? 'You, with your access' : 'Itself, with its own credential',
    },
    ...(summary?.connection
      ? [
          {
            label: 'Credential',
            value: (
              <Anchor asChild>
                <Link
                  href={APP_ROUTES.integrations.tab('connections', {
                    [CONNECTION_PARAM]: summary.connection,
                  })}
                >
                  Connection {summary.connection}
                </Link>
              </Anchor>
            ),
          },
        ]
      : []),
    { label: 'Endpoint', value: endpoint, mono: true, copy: endpoint },
    {
      label: 'Scope for all tools',
      value: serverRollupScope(server.name),
      mono: true,
      copy: serverRollupScope(server.name),
    },
    ...(item && !server.integration && !server.global ? managedFacts(item) : []),
  ];

  const connect = <ConnectSection slug={server.name} />;
  const toolList = (
    <ToolList
      groups={groups}
      emptyDetail={health.detail || 'The gateway has never read this server.'}
    />
  );
  const aboutSection = (
    <Stack gap="snug" minWidth="none">
      <Text as="span" size="body" weight="strong" role="heading" aria-level={2}>
        About this server
      </Text>
      <FactList stacked facts={about} />
    </Stack>
  );

  return (
    <Stack gap="relaxed">
      <PageHeader
        title={server.display_name}
        leading={
          summary?.provider ? (
            <ProviderLogo provider={summary.provider} size="lg" />
          ) : (
            <ServerAvatar
              name={server.display_name}
              accent={server.name === PLATFORM_MCP_SERVER}
              size="lg"
            />
          )
        }
        status={<HealthWords health={health} />}
        description={server.description || undefined}
        facts={facts}
        {...(changeable && {
          actions: (
            <>
              <Button variant="outline" size="sm" onClick={() => setChange('edit')}>
                Edit
              </Button>
              {Boolean(item.auth_headers?.length) && (
                <Button variant="outline" size="sm" onClick={() => setChange('credential')}>
                  Replace credential
                </Button>
              )}
              <Button variant="ghost" size="sm" onClick={() => setChange('delete')}>
                Delete
              </Button>
            </>
          ),
        })}
      />

      {connecting && (
        <Alert variant="info">
          <Text size="supporting">
            Still connecting. Its tools appear here once they have been read.
          </Text>
        </Alert>
      )}

      {advice && !connecting && (
        <Alert variant="warning">
          <Text size="supporting">{advice}</Text>
        </Alert>
      )}

      {wide && !fewTools ? (
        <Stack direction="horizontal" align="start" gap="relaxed" minWidth="none">
          <Stack grow minWidth="none">
            {toolList}
          </Stack>
          <Stack shrink gap="relaxed" style={{ width: '26rem' }}>
            {connect}
            {aboutSection}
          </Stack>
        </Stack>
      ) : (
        <Stack gap="relaxed" minWidth="none">
          {connect}
          {toolList}
          {aboutSection}
        </Stack>
      )}

      {changeable && change === 'edit' && (
        <ServerFormDialog server={item} onClose={close} onSaved={saved} />
      )}
      {changeable && change === 'credential' && (
        <ReplaceServerCredentialDialog server={item} onClose={close} onSaved={saved} />
      )}
      {changeable && change === 'delete' && (
        <DeleteItemDialog
          kind="mcp-servers"
          name={item.name}
          title={`Delete ${server.display_name}`}
          description="Agents lose its tools, and its stored credential is removed. This cannot be undone."
          onClose={close}
          onDeleted={() => router.push(LIST)}
        />
      )}
    </Stack>
  );
}
