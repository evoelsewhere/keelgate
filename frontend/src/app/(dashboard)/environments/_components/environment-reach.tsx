'use client';

/**
 * @tier 3 — environments-scoped. What agents can reach from an environment: its hosts first, or
 * "Any host", then its connections. Shared by the table and the phone rows.
 */

import {
  Button,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Stack,
  Text,
} from '@keelgate/hades';
import type { EnvironmentRow } from '../_types';
import { connectionWords, opensAnyHost } from '../_lib/environment-words';

/** The hosts past the first, one press away. */
function MoreHosts({ name, hosts }: { name: string; hosts: string[] }) {
  return (
    // A press here or in the list it opens must not also open the row.
    <Stack shrink={false} onClick={(e) => e.stopPropagation()}>
      <Popover>
        <PopoverTrigger asChild>
          <Button variant="ghost" size="xs" aria-label={`All ${hosts.length} hosts of ${name}`}>
            +{hosts.length - 1}
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start">
          <Stack gap="tight">
            {hosts.map((host) => (
              <Text key={host} size="caption" mono style={{ overflowWrap: 'anywhere' }}>
                {host}
              </Text>
            ))}
          </Stack>
        </PopoverContent>
      </Popover>
    </Stack>
  );
}

export function EnvironmentReach({
  environment,
  inWords = false,
}: {
  environment: EnvironmentRow;
  /** In a row that opens the full list anyway: "and 7 more" as text, not a button. */
  inWords?: boolean;
}) {
  const { egressHosts: hosts, connectors, name } = environment;
  const connections = connectors.map(connectionWords).join(', ');
  return (
    <Stack gap="tight" minWidth="none">
      {opensAnyHost(hosts) ? (
        <Stack direction="horizontal" align="center" gap="tight">
          <Icon name="triangle-alert" size="2xs" color="status-degraded" label="" />
          <Text as="span" size="supporting">
            Any host
          </Text>
        </Stack>
      ) : (
        hosts.length > 0 &&
        (inWords ? (
          <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
            {hosts.length === 1 ? hosts[0] : `${hosts[0]} and ${hosts.length - 1} more`}
          </Text>
        ) : (
          <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
            <Text as="span" size="supporting" truncate title={hosts[0]}>
              {hosts[0]}
            </Text>
            {hosts.length > 1 && <MoreHosts name={name} hosts={hosts} />}
          </Stack>
        ))
      )}
      {connections && (
        <Text size="caption" color="muted" truncate title={connections}>
          {connections}
        </Text>
      )}
      {hosts.length === 0 && !connections && (
        <Text size="caption" color="muted">
          Nothing outside the sandbox
        </Text>
      )}
    </Stack>
  );
}
