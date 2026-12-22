'use client';

/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import { Button, Stack, Text } from '@keelgate/hades';
import type { McpCatalogTool } from '@keelgate/shared/api';
import { grantedWords } from '../../_lib/config-words';
import { grantedCounts, readGrants } from '../../_lib/granted-tools';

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
  const { servers, tools, missing } = loaded
    ? readGrants(catalog, granted)
    : grantedCounts(granted);
  const one = missing.length === 1;

  return (
    <Stack gap="snug" align="start">
      {/* Grants the count leaves out must not read as "No tools granted yet". */}
      {(tools > 0 || granted.length === 0) && (
        <Text size="supporting" color="muted" tabular>
          {grantedWords(servers, tools)}
        </Text>
      )}
      {missing.length > 0 && (
        <>
          <Text size="supporting" color="muted">
            {one
              ? '1 granted tool is no longer offered by its server.'
              : `${missing.length} granted tools are no longer offered by their servers.`}
          </Text>
          <Stack gap="tight">
            {missing.map((scope) => (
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
            onClick={() => onChange(granted.filter((scope) => !missing.includes(scope)))}
          >
            {one ? 'Remove it' : 'Remove them'}
          </Button>
        </>
      )}
    </Stack>
  );
}
