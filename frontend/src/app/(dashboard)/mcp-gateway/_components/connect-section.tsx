'use client';

/** @tier 3 — mcp-gateway-scoped. The config that connects one client to one server. */
import { useState } from 'react';
import { SegmentedControl, Stack, Text } from '@keelgate/hades';
import { ScrollRow } from '@keelgate/components';
import { buildMcpConfig, isCommandClient, MCP_CLIENTS, type McpClient } from '@keelgate/lib/mcp';
import { useApiHost } from '@keelgate/lib/api-host';
import { ConfigBlock } from './config-block';

export function ConnectSection({ slug }: { slug: string }) {
  const apiHost = useApiHost();
  const [client, setClient] = useState<McpClient>('desktop');
  const chosen = MCP_CLIENTS.find((c) => c.id === client) ?? MCP_CLIENTS[0]!;

  return (
    <Stack gap="cozy" minWidth="none">
      <Text as="span" size="body" weight="strong" role="heading" aria-level={2}>
        Connect a client
      </Text>
      <ScrollRow>
        <SegmentedControl
          aria-label="MCP client"
          value={client}
          onChange={(v) => setClient(v as McpClient)}
          options={MCP_CLIENTS.map((c) => ({ value: c.id, label: c.label }))}
        />
      </ScrollRow>
      <ConfigBlock
        text={buildMcpConfig(apiHost, client, [slug])}
        filename={chosen.file}
        command={isCommandClient(client)}
      />
      <Text size="caption" color="muted">
        The file holds no secret. The gateway adds the credential to each call.
      </Text>
    </Stack>
  );
}
