'use client';

/** @tier 3 — skills-scoped. Where a skill comes from, in a list row or a card. */

import { Badge, Stack, Text } from '@keelgate/hades';
import type { Marketplace } from '@keelgate/shared/api';
import { marketplaceLabel } from '../_types';

export function SkillSource({
  marketplaces,
  slug,
}: {
  marketplaces: Marketplace[];
  /** The skill's Marketplace. */
  slug: string;
}) {
  const source = marketplaces.find((m) => m.slug === slug);
  const repository = source ? marketplaceLabel(source) : slug;
  // "Internal" tells skills apart only where third-party ones are listed beside them.
  const internal =
    source?.origin === 'internal' && marketplaces.some((m) => m.origin !== 'internal');
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <Text size="caption" color="muted" truncate title={repository}>
        {repository}
      </Text>
      {internal && (
        <Badge variant="secondary" size="sm">
          Internal
        </Badge>
      )}
    </Stack>
  );
}
