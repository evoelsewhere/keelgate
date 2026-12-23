'use client';

/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import { Button, Stack, Text } from '@keelgate/hades';
import type { McpCatalogTool } from '@keelgate/shared/api';
import { grantedWords } from '../../_lib/config-words';
import { grantLevel, readGrants } from '../../_lib/granted-tools';
import { GrantNote } from './grant-note';

/** The line above the tool list, and the grants the list cannot show. */
export function GrantedSummary({
  catalog,
  loaded,
  granted,
  onChange,
}: {
  catalog: McpCatalogTool[];
  /** False while the catalogue is loading or after it failed. */
  loaded: boolean;
  granted: string[];
  onChange: (scopes: string[]) => void;
}) {
  // Until the catalogue is read, what the grants cover is not known.
  const { servers, tools, missing } = readGrants(loaded ? catalog : [], granted);
  const gone = loaded ? missing : [];
  const one = gone.length === 1;
  // A grant over every server belongs to no row below.
  const everywhere = loaded ? granted.filter((g) => grantLevel(g) === 0 && !gone.includes(g)) : [];

  return (
    <Stack gap="snug" align="start">
      {/* Grants the count leaves out must not read as "No tools granted yet". */}
      {(tools > 0 || granted.length === 0) && (loaded || granted.length === 0) && (
        <Text size="supporting" color="muted" tabular>
          {grantedWords(servers, tools)}
        </Text>
      )}
      {everywhere.map((grant) => (
        <GrantNote
          key={grant}
          grant={grant}
          onRemove={() => onChange(granted.filter((g) => g !== grant))}
        />
      ))}
      {gone.length > 0 && (
        <>
          <Text size="supporting" color="muted">
            {one
              ? '1 granted tool is no longer offered by its server.'
              : `${gone.length} granted tools are no longer offered by their servers.`}
          </Text>
          <Stack gap="tight">
            {gone.map((scope) => (
              <Text
                key={scope}
                size="caption"
                mono
                color="muted"
                style={{ overflowWrap: 'anywhere' }}
              >
                {scope}
              </Text>
            ))}
          </Stack>
          <Button
            variant="outline"
            size="sm"
            onClick={() => onChange(granted.filter((scope) => !gone.includes(scope)))}
          >
            {one ? 'Remove it' : 'Remove them'}
          </Button>
        </>
      )}
    </Stack>
  );
}
