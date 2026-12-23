'use client';

/**
 * @tier 3 — environments-scoped. What agents can reach from an environment, said in full as plain
 * lists. The last step of the wizard and the read-only view share it.
 */

import { Alert, SectionLabel, Stack, Text } from '@keelgate/hades';
import type { Connector } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { connectionWords, opensAnyHost } from '../_lib/environment-words';

export const ANY_HOST_WARNING =
  'Any host is allowed. Agents can send data anywhere on the internet.';

/** "Agents can reach 3 hosts and 2 connections." */
export function reachSentence(hosts: number, connections: number): string {
  if (hosts === 0 && connections === 0) return 'Agents cannot reach anything outside the sandbox.';
  const parts = [
    hosts > 0 && plural(hosts, 'host', 'hosts'),
    connections > 0 && plural(connections, 'connection', 'connections'),
  ].filter(Boolean);
  return `Agents can reach ${parts.join(' and ')}.`;
}

function Lines({ items, mono }: { items: string[]; mono?: boolean }) {
  return (
    <Stack gap="tight">
      {items.map((item) => (
        <Text key={item} size="supporting" mono={mono} style={{ overflowWrap: 'anywhere' }}>
          {item}
        </Text>
      ))}
    </Stack>
  );
}

export function ReachList({ hosts, connectors }: { hosts: string[]; connectors: Connector[] }) {
  return (
    <Stack gap="cozy">
      {opensAnyHost(hosts) && <Alert variant="warning">{ANY_HOST_WARNING}</Alert>}
      {hosts.length === 0 && connectors.length === 0 && (
        <Text size="supporting">{reachSentence(0, 0)}</Text>
      )}
      {hosts.length > 0 && (
        <Stack gap="snug">
          <SectionLabel>Hosts agents can reach</SectionLabel>
          <Lines items={hosts} mono />
        </Stack>
      )}
      {connectors.length > 0 && (
        <Stack gap="snug">
          <SectionLabel>Connections agents can use</SectionLabel>
          <Lines items={connectors.map(connectionWords)} />
        </Stack>
      )}
    </Stack>
  );
}
