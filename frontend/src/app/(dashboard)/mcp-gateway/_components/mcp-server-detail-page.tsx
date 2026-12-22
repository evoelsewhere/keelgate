'use client';

/** @tier 3 — mcp-gateway-scoped. One server: health and identity header, tools by domain, Connect and Trust sidebar. */

import { useState } from 'react';
import Link from 'next/link';
import type { McpCatalogTool } from '@keelgate/shared/api';
import {
  Anchor,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CopyField,
  EmptyState,
  Heading,
  Icon,
  IconTile,
  SegmentedControl,
  Separator,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { IntegrationMark, useIntegrationSummaries, useNow } from '@keelgate/components';
import { APP_ROUTES, CONNECTION_PARAM } from '@keelgate/lib/routing';
import { relativeTime } from '@keelgate/lib/relative-time';
import { useBrand } from '@keelgate/theme/brand-provider';
import {
  MCP_CLIENTS,
  PLATFORM_MCP_SERVER,
  buildMcpConfig,
  isCommandClient,
  mcpServerUrl,
  type McpClient,
} from '@keelgate/lib/mcp';
import type { DomainGroup, McpServer } from '../_types';
import { buildDomainGroups, serverRollupScope } from '../_types';
import { ServerAvatar } from './server-avatar';
import { ConfigBlock } from './config-block';

interface McpServerDetailPageProps {
  serverSlug: string;
  server: McpServer | null;
  tools: McpCatalogTool[];
  error: string | null;
}

/** Hades has no wrap prop on Text yet: a scope or tool name is one unbroken token, so it may break anywhere. */
const WRAP_ANYWHERE = { overflowWrap: 'anywhere' } as const;

/** Tools a domain shows before "Show all": enough to recognise it, short enough to scan the page. */
const TOOLS_SHOWN = 5;

const HEALTH: Record<string, { label: string; dot: 'healthy' | 'degraded' | 'idle' }> = {
  healthy: { label: 'Healthy', dot: 'healthy' },
  stale: { label: 'Stale', dot: 'degraded' },
};

function health(status: string): { label: string; dot: 'healthy' | 'degraded' | 'idle' } {
  return HEALTH[status] ?? { label: 'Unknown', dot: 'idle' };
}

export function McpServerDetailPage({
  serverSlug,
  server,
  tools,
  error,
}: McpServerDetailPageProps) {
  if (error || !server) {
    return (
      <EmptyState
        icon="server"
        title={error ? 'Could not load server' : 'Server not found'}
        description={
          error ??
          `No MCP server named "${serverSlug}" is visible for this tenant. It may not be registered, or you may lack access.`
        }
      />
    );
  }

  const groups = buildDomainGroups(tools, serverSlug);
  const accent = server.name === PLATFORM_MCP_SERVER;
  const state = health(server.status);

  return (
    <Stack gap="relaxed">
      {/* Identity header: what the server is and whether it is available. */}
      <Stack direction="horizontal" align="start" gap="comfortable" minWidth="none">
        <ServerAvatar name={server.display_name} accent={accent} size="lg" />
        <Stack grow gap="snug" minWidth="none">
          <Stack direction="horizontal" align="center" gap="cozy" wrap>
            <Heading variant="title">{server.display_name}</Heading>
            <Badge variant="outline" size="md">
              <StatusDot status={state.dot} size="sm" />
              {state.label}
            </Badge>
          </Stack>
          <Stack direction="horizontal" align="center" gap="comfortable" wrap minWidth="none">
            <Text mono size="caption" weight="emphasis" color="muted" truncate title={server.name}>
              {server.name}
            </Text>
            <Text as="span" size="caption" color="subtle">
              {server.global ? 'Global' : 'Tenant'} server
            </Text>
          </Stack>
          {server.description ? (
            <Stack maxWidth="prose">
              <Text size="supporting" color="muted">
                {server.description}
              </Text>
            </Stack>
          ) : null}
        </Stack>
      </Stack>

      {/* Tools on the left; below it on a narrow screen. The sidebar needs the room from xl. */}
      <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="relaxed" minWidth="none">
        <Stack grow gap="comfortable" minWidth="none">
          <Stack direction="horizontal" align="baseline" justify="between" gap="snug" wrap>
            <Heading variant="section">Tools</Heading>
            <Text size="caption" color="subtle" tabular>
              {tools.length} across {groups.length} domain{groups.length === 1 ? '' : 's'}
            </Text>
          </Stack>

          {/* Whole-server grant */}
          <Card subtle>
            <CardContent padded compact>
              <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
                <Icon name="shield-check" color="muted" size="sm" label="" />
                <Stack grow gap="tight" minWidth="none">
                  <Text
                    mono
                    size="caption"
                    weight="strong"
                    truncate
                    title={serverRollupScope(server.name)}
                  >
                    {serverRollupScope(server.name)}
                  </Text>
                  <Text size="caption" color="muted">
                    Whole-server grant: allows every tool below
                  </Text>
                </Stack>
              </Stack>
            </CardContent>
          </Card>

          {groups.length === 0 ? (
            <EmptyState
              icon="wrench"
              title="No tools yet"
              description="No tools have been introspected for this server yet."
            />
          ) : (
            groups.map((g) => <DomainCard key={g.domain} group={g} />)
          )}
        </Stack>

        <Stack
          gap="comfortable"
          shrink
          minWidth={{ xl: 'detail-panel' }}
          maxWidth={{ xl: 'detail-panel' }}
        >
          <ConnectCard slug={server.name} delegated={server.caller_identity === 'forward'} />
          <TrustCard server={server} />
        </Stack>
      </Stack>
    </Stack>
  );
}

function DomainCard({ group }: { group: DomainGroup }) {
  const [expanded, setExpanded] = useState(false);
  const hidden = group.tools.length - TOOLS_SHOWN;
  const visible = expanded || hidden <= 0 ? group.tools : group.tools.slice(0, TOOLS_SHOWN);
  return (
    <Card column>
      <CardHeader compact>
        <Stack gap="tight" minWidth="none">
          <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
            <Text size="supporting" weight="strong" truncate>
              {group.domain}
            </Text>
            <Text size="caption" color="subtle" tabular>
              {group.tools.length} {group.tools.length === 1 ? 'tool' : 'tools'}
            </Text>
          </Stack>
          <Text size="micro" mono color="subtle" truncate title={group.rollupScope}>
            {group.rollupScope}
          </Text>
        </Stack>
      </CardHeader>
      <Separator />
      <CardContent flush>
        {visible.map((t, i) => (
          <Stack key={t.toolName} gap="none">
            {i > 0 ? <Separator /> : null}
            <Stack
              direction={{ base: 'vertical', md: 'horizontal' }}
              gap="snug"
              paddingInline="comfortable"
              paddingBlock="cozy"
              minWidth="none"
            >
              <Stack gap="tight" minWidth="none" maxWidth={{ md: 'card' }} grow>
                <Text mono size="caption" weight="strong" style={WRAP_ANYWHERE}>
                  {t.toolName}
                </Text>
                <Text mono size="micro" color="subtle" style={WRAP_ANYWHERE}>
                  {t.scope}
                </Text>
              </Stack>
              <Stack grow minWidth="none">
                <Text size="caption" color="muted">
                  {t.description || '—'}
                </Text>
              </Stack>
            </Stack>
          </Stack>
        ))}
        {hidden > 0 ? (
          <>
            <Separator />
            <Stack paddingInline="snug" paddingBlock="tight" align="start">
              <Button
                variant="ghost"
                size="sm"
                responsiveSize="lg"
                aria-expanded={expanded}
                onClick={() => setExpanded((v) => !v)}
              >
                {expanded ? 'Show fewer tools' : `Show all ${group.tools.length} tools`}
                <Icon name={expanded ? 'chevron-up' : 'chevron-down'} size="2xs" />
              </Button>
            </Stack>
          </>
        ) : null}
      </CardContent>
    </Card>
  );
}

function ConnectCard({ slug, delegated }: { slug: string; delegated: boolean }) {
  const [client, setClient] = useState<McpClient>('desktop');
  const config = buildMcpConfig(client, [slug]);
  const clientDef = MCP_CLIENTS.find((c) => c.id === client) ?? MCP_CLIENTS[0];
  const authNote = delegated
    ? 'You authorise via OAuth on first connect. A browser window opens. Agents receive a just-in-time injected token; no secret is stored in this config.'
    : 'The gateway injects a scoped service credential at call time. No secret is stored in this config, and the upstream credential is never exposed to the client.';

  return (
    <Card column>
      <CardHeader
        compact
        leadingIcon="terminal"
        title="Connect"
        description="Add this server to an MCP client"
      />
      <CardContent>
        <Stack gap="cozy" minWidth="none">
          <SegmentedControl
            aria-label="MCP client"
            value={client}
            onChange={(v) => setClient(v as McpClient)}
            options={MCP_CLIENTS.map((c) => ({ value: c.id, label: c.short }))}
          />
          <Text mono size="micro" color="subtle" style={WRAP_ANYWHERE}>
            {clientDef.file}
          </Text>
          <ConfigBlock text={config} command={isCommandClient(client)} />
          <Stack direction="horizontal" gap="snug" align="start">
            <Icon name="info" color="subtle" size="xs" label="" />
            <Text size="caption" color="muted">
              {authNote}
            </Text>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

/** Where an integration's server gets its credential: that integration's connection. */
function MintedCredential({ integration }: { integration: string }) {
  const summary = useIntegrationSummaries().get(integration);
  const connection = summary?.connection;
  return (
    <Stack direction="horizontal" align="center" gap="tight" wrap>
      <Text as="span" size="caption" color="muted">
        Credential from
      </Text>
      <IntegrationMark
        integration={integration}
        provider={summary?.provider}
        displayName={summary?.displayName}
      />
      {connection && (
        <>
          <Text as="span" size="caption" color="muted">
            connection
          </Text>
          <Anchor asChild size="sm">
            <Link
              href={APP_ROUTES.integrations.tab('connections', { [CONNECTION_PARAM]: connection })}
              aria-label={`Open connection ${connection}`}
            >
              {connection}
            </Link>
          </Anchor>
        </>
      )}
    </Stack>
  );
}

function TrustCard({ server }: { server: McpServer }) {
  const { productName } = useBrand();
  const now = useNow();
  const delegated = server.caller_identity === 'forward';
  const meta: { k: string; v: string }[] = [
    { k: 'Transport', v: server.transport },
    { k: 'Scope', v: server.global ? 'All workspaces' : 'Tenant-scoped' },
    { k: 'Last synced', v: relativeTime(server.last_synced, now) },
  ];

  return (
    <Card column>
      <CardHeader compact leadingIcon="shield-check" title="Trust & connection" />
      <CardContent>
        <Stack gap="comfortable" minWidth="none">
          <Stack direction="horizontal" gap="cozy" minWidth="none">
            <IconTile tone={delegated ? 'accent' : 'muted'} size="md">
              <Icon name={delegated ? 'user' : 'box'} size="sm" label="" />
            </IconTile>
            <Stack grow gap="tight" minWidth="none">
              <Text size="caption" weight="strong">
                {delegated ? 'Delegated' : 'Service'} identity
              </Text>
              <Text size="caption" color="muted">
                {delegated
                  ? `Acts as you: it inherits your ${productName} identity and is bound by exactly your grants. It can never exceed what you can do.`
                  : 'Acts as itself: the gateway injects a dedicated service credential just-in-time. It never sees your identity or tokens.'}
              </Text>
            </Stack>
          </Stack>

          {server.integration && <MintedCredential integration={server.integration} />}

          <Separator />

          <CopyField label="Endpoint" value={mcpServerUrl(server.name)} mono />

          <Stack gap="snug">
            {meta.map((m) => (
              <Stack
                key={m.k}
                direction="horizontal"
                align="baseline"
                justify="between"
                gap="comfortable"
                minWidth="none"
              >
                <Text as="span" size="caption" color="subtle">
                  {m.k}
                </Text>
                <Text
                  as="span"
                  mono
                  size="caption"
                  weight="emphasis"
                  align="end"
                  truncate
                  title={m.v}
                >
                  {m.v}
                </Text>
              </Stack>
            ))}
          </Stack>

          <Stack direction="horizontal" align="center" gap="snug">
            <Icon name="info" color="subtle" size="2xs" label="" />
            <Text as="span" size="micro" color="subtle">
              Reachability and latency checks: coming soon
            </Text>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
