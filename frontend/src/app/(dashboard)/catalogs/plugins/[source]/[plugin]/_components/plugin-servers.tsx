'use client';

/**
 * @tier 3 — catalogs/plugins-scoped. The plugin's remote MCP servers: what each wants, and whether an
 * MCP server of the tool gateway stands for it.
 */

import { useState } from 'react';
import Link from 'next/link';
import { Alert, Anchor, Button, Stack, Text, type StatusDotProps } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  PluginConnection,
  PluginDetail,
  PluginDetailComponent,
  PluginServerAddress,
} from '@keelgate/shared/api';
import { FILE_MANAGED } from '../../../../../mcp-gateway/_components/server-form';
import { disconnectPluginServer } from '../../../../_services/plugins-api';
import { Row, Rows, State, WRAP } from './parts';
import { connectionOf } from './plugin-words';

const STATES: Record<PluginConnection['state'], [StatusDotProps['status'], string]> = {
  connected: ['healthy', 'Connected'],
  not_connected: ['muted', 'Not connected'],
  changed: ['degraded', 'Changed since it was connected'],
  impossible: ['error', 'Cannot be connected'],
};

/** A header by name. A credential's value is never shown, only that it is a secret. */
function headerLine({ name, value, credential, prefix, label }: Header) {
  if (!credential) return `${name}: ${value ?? ''}`;
  const secret = label ? `secret, ${label}` : 'secret';
  return `${name}: ${prefix ?? ''}<${secret}>`;
}
type Header = NonNullable<PluginServerAddress['headers']>[number];

function Address({ address, label }: { address: PluginServerAddress; label?: string }) {
  return (
    <Stack gap="tight" minWidth="none">
      {label && (
        <Text size="caption" color="subtle">
          {label}
        </Text>
      )}
      <Text size="supporting" mono style={WRAP}>
        {address.url}
      </Text>
      {address.headers?.map((header) => (
        <Text key={header.name} size="caption" mono color="muted" style={WRAP}>
          {headerLine(header)}
        </Text>
      ))}
    </Stack>
  );
}

interface Props {
  plugin: PluginDetail;
  parts: PluginDetailComponent[];
  /** The tenant's MCP servers by name; undefined while they cannot be read. */
  servers: string[] | undefined;
  /** Those of them that the console cannot edit. */
  fileServers: string[] | undefined;
  canWrite: boolean;
  onSaved: (plugin: PluginDetail) => void;
}

function Server({
  part,
  plugin,
  servers,
  fileServers,
  canWrite,
  onSaved,
}: Props & { part: PluginDetailComponent }) {
  const connection = connectionOf(part, servers);
  const address: PluginServerAddress = part.filled ?? {
    url: part.server?.url ?? '',
    headers: part.server?.headers,
  };
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const state = connection?.state ?? 'not_connected';
  const [dot, word] = STATES[state];
  const recorded = state === 'connected' || state === 'changed';
  // Its new address is typed where the server is declared; the add form would make a second one.
  const fromFile = state === 'changed' && !!fileServers?.includes(connection?.server ?? '');

  async function forget() {
    setBusy(true);
    setError(undefined);
    const res = await disconnectPluginServer(plugin.source, plugin.name, part.name);
    setBusy(false);
    if (res.error) setError(res.error.message);
    else onSaved(res.data);
  }

  return (
    <Row label={part.name}>
      <Stack direction="horizontal" justify="between" align="start" gap="cozy" wrap>
        <Stack gap="tight" minWidth="none">
          <Text size="supporting" weight="strong">
            {part.name}
          </Text>
          <State dot={dot}>{word}</State>
        </Stack>
        {canWrite && (
          <Stack direction="horizontal" align="center" gap="snug">
            {recorded && (
              <Button variant="outline" size="sm" disabled={busy} onClick={() => void forget()}>
                Remove link
              </Button>
            )}
            {(state === 'not_connected' || state === 'changed') && !fromFile && (
              <Button asChild variant="outline" size="sm">
                <Link
                  href={APP_ROUTES.integrations.addMcpServer(plugin.source, plugin.name, part.name)}
                >
                  {state === 'changed' ? 'Review and connect again' : 'Connect'}
                </Link>
              </Button>
            )}
          </Stack>
        )}
      </Stack>
      {(connection?.reason || part.blocked) && (
        <Text size="supporting" color="muted">
          {connection?.reason || part.blocked}
        </Text>
      )}
      {part.problem && (
        <Text size="supporting" color="muted">
          {part.problem}
        </Text>
      )}
      {fromFile && <Text size="supporting">{FILE_MANAGED}</Text>}
      {state === 'changed' && connection?.previous ? (
        <Stack gap="snug">
          <Address label="Connected as" address={connection.previous} />
          <Address label="The plugin now says" address={address} />
          {!fromFile && (
            <Text size="caption" color="muted">
              The MCP server keeps what was saved until someone connects it again.
            </Text>
          )}
        </Stack>
      ) : (
        <Address address={address} />
      )}
      {recorded && connection?.server && (
        <Stack direction="horizontal" gap="cozy" wrap align="baseline">
          <Text size="caption" color="subtle">
            As{' '}
            <Anchor asChild>
              <Link href={APP_ROUTES.mcpGateway.server(connection.server)}>
                {connection.server}
              </Link>
            </Anchor>
            {connection.connectedBy && ` by ${connection.connectedBy.name}`}
            {connection.connectedAt && (
              <>
                {', '}
                <TimeAgo at={connection.connectedAt} />
              </>
            )}
          </Text>
        </Stack>
      )}
      {state === 'connected' && (
        <Text size="supporting">
          <Anchor asChild>
            <Link href={APP_ROUTES.agents.list}>Grant its tools to an agent</Link>
          </Anchor>
          <Text as="span" size="supporting" color="muted">
            {' '}
            in the agent&apos;s configuration, under Tools. The plugin alone gives no tool.
          </Text>
        </Text>
      )}
      {error && <Alert variant="error">{error}</Alert>}
    </Row>
  );
}

export function PluginServers(props: Props) {
  return (
    <Rows>
      {props.parts.map((part) => (
        <Server key={part.id} {...props} part={part} />
      ))}
    </Rows>
  );
}
