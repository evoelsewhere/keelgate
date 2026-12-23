/** @tier 2 — keelgate-domain-aware: the software of an environment. Used by: environments, agents. */

import { Badge, Stack } from '@keelgate/hades';
import type { SoftwareCatalog, SoftwareSelection } from '@keelgate/shared/api';

export interface SoftwareChipsProps {
  software: SoftwareSelection[];
  /** Gives each chip the entry's own name. Without it the chip shows the key. */
  catalog?: SoftwareCatalog | null | undefined;
  /** How many chips show before "+N". */
  limit?: number;
}

/** "PostgreSQL 18", or the key and version where the catalogue is not at hand. */
export function softwareName(selection: SoftwareSelection, catalog?: SoftwareCatalog | null) {
  const label = catalog?.software.find((e) => e.name === selection.name)?.label ?? selection.name;
  return selection.version ? `${label} ${selection.version}` : label;
}

export function SoftwareChips({ software, catalog, limit }: SoftwareChipsProps) {
  if (software.length === 0) return null;
  const shown = limit ? software.slice(0, limit) : software;
  const rest = software.slice(shown.length);
  return (
    <Stack direction="horizontal" gap="tight" wrap>
      {shown.map((s) => (
        <Badge key={s.name} variant="secondary" size="sm">
          {softwareName(s, catalog)}
        </Badge>
      ))}
      {rest.length > 0 && (
        <Badge
          variant="dim"
          size="sm"
          title={rest.map((s) => softwareName(s, catalog)).join(', ')}
        >
          +{rest.length}
        </Badge>
      )}
    </Stack>
  );
}
