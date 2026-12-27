'use client';

/** @tier 3 — skills/[marketplace]/[...path]-scoped. The bundles that bring the skill, each a row that opens it. */

import Link from 'next/link';
import { Card, CardContent, CardHeader, Icon, Stack, Text } from '@keelgate/hades';
import { ManagedInGitBadge } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Skill } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { useShowMore } from '../../../../_hooks/use-show-more';
import { pluginOf } from '../../../../_utils/library';
import { isDeclared, type BundleRow } from '../../../../_types';

const throughLine = (bundle: BundleRow, skill: Props['skill']) => {
  const plugin = pluginOf(bundle, skill);
  return plugin ? `through the plugin ${plugin.title || plugin.name}` : '';
};

const agentsLine = (count: number | null) =>
  count === null ? '' : count ? plural(count, 'agent', 'agents') : 'No agents';

interface Props {
  skill: Pick<Skill, 'marketplace' | 'path'>;
  bundles: BundleRow[];
  /** Why the bundles could not be loaded. */
  error?: string;
}

export function SkillBundlesCard({ skill, bundles, error }: Props) {
  const { shown, more } = useShowMore(bundles);
  const note = error ?? (bundles.length === 0 ? 'Not in a bundle.' : undefined);
  return (
    <Card column divide>
      <CardHeader compact title={`In bundles (${bundles.length})`} />
      {note !== undefined && (
        <CardContent padded>
          <Text size="supporting" color="muted">
            {note}
          </Text>
        </CardContent>
      )}
      {shown.map((b) => (
        <Stack key={b.slug} asChild direction="horizontal" align="center" gap="cozy">
          {/* The row's padding is the header's, so the names line up under the title. */}
          <Link
            href={APP_ROUTES.catalogs.bundle(b.slug)}
            aria-label={`Open ${b.name}`}
            style={{ padding: '10px 24px', color: 'inherit', textDecoration: 'none' }}
          >
            <Stack gap="tight" grow minWidth="none">
              <Text size="supporting" weight="emphasis" truncate title={b.name}>
                {b.name}
              </Text>
              <Text as="span" size="caption" color="muted" tabular truncate>
                {[agentsLine(b.agentCount), throughLine(b, skill)].filter(Boolean).join(', ')}
              </Text>
            </Stack>
            {isDeclared(b) && <ManagedInGitBadge />}
            <Icon name="chevron-right" size="2xs" color="subtle" label="" />
          </Link>
        </Stack>
      ))}
      {more && (
        <Stack paddingInline="relaxed" paddingBlock="snug">
          {more}
        </Stack>
      )}
    </Card>
  );
}
