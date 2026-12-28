'use client';

/**
 * @tier 3 — environments-scoped. What is wrong with a saved environment: it does not fit the server,
 * or it names a version the catalogue no longer has. Shared by the table, the cards and the view.
 */

import { Button, Stack, StatusDot, Text } from '@keelgate/hades';
import { softwareName } from '@keelgate/components';
import type { SoftwareCatalog } from '@keelgate/shared/api';
import type { EnvironmentRow } from '../_types';

function Warning({ children, title }: { children: React.ReactNode; title?: string }) {
  return (
    <Stack direction="horizontal" align="baseline" gap="tight" minWidth="none" title={title}>
      <StatusDot status="degraded" size="sm" />
      <Text as="span" size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
        {children}
      </Text>
    </Stack>
  );
}

export function EnvironmentStatus({
  environment,
  catalog,
  onUpdate,
  short = false,
}: {
  environment: EnvironmentRow;
  catalog: SoftwareCatalog | null | undefined;
  /** Opens the environment to move it off old versions. Left out for one that cannot change. */
  onUpdate?: ((environment: EnvironmentRow) => void) | undefined;
  /** A few words for a table row. The sentence shows on hover, and in the view of the environment. */
  short?: boolean;
}) {
  const { fit, outdatedSoftware: outdated = [] } = environment;
  if ((!fit || fit.ok) && outdated.length === 0) return null;
  const misfit = fit && !fit.ok ? `Does not fit. ${fit.reason}` : null;
  const retired = outdated
    .map(
      (o) =>
        `${softwareName({ name: o.name, version: o.version }, catalog)} is no longer offered and runs as ${o.runs_version}.`,
    )
    .join(' ');
  const update = retired && onUpdate && (
    // A press here must not also open the row.
    <Stack direction="horizontal" onClick={(e) => e.stopPropagation()}>
      <Button
        variant="outline"
        size="xs"
        aria-label={`Update software of ${environment.name}`}
        onClick={() => onUpdate(environment)}
      >
        Update
      </Button>
    </Stack>
  );
  if (short)
    return (
      <Stack
        direction="horizontal"
        align="center"
        gap="none"
        wrap
        minWidth="none"
        style={{ columnGap: 12, rowGap: 4 }}
      >
        {misfit && <Warning title={misfit}>Does not fit</Warning>}
        {retired && <Warning title={retired}>Old software</Warning>}
        {update}
      </Stack>
    );
  return (
    <Stack gap="tight" minWidth="none">
      {misfit && <Warning>{misfit}</Warning>}
      {retired && <Warning>{retired}</Warning>}
      {update}
    </Stack>
  );
}
