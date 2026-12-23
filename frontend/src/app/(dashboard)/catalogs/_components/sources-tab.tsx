'use client';

/** @tier 3 — skills-scoped. The Skills page's Sources tab: where the skills come from. */

import Link from 'next/link';
import { Anchor, Card, EmptyState, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { SkillSourceSummary } from '@keelgate/shared/api';
import type { Loaded } from '../_hooks/use-loaded';
import { KIND_LABEL } from '../_types/sources';
import { LoadErrorAlert } from './load-error-alert';
import { ListSkeleton } from './plugins-tab';
import { plural } from './skill-format';
import { StateLine } from './state-line';

function factLine(source: SkillSourceSummary): string {
  return [
    KIND_LABEL[source.kind],
    ...(source.repository ? [source.repository] : []),
    ...(source.skillCount === null ? [] : [plural(source.skillCount, 'skill')]),
    ...(source.follow ? ['follows its branch'] : []),
  ].join(', ');
}

export function SourcesTab({
  sources: { data: sources, error, reload },
  add,
}: {
  sources: Loaded<SkillSourceSummary[]>;
  add?: React.ReactNode;
}) {
  if (error) return <LoadErrorAlert error={error} onRetry={reload} />;
  if (!sources) return <ListSkeleton label="Loading sources" />;
  if (sources.length === 0) {
    return (
      <EmptyState
        icon="box"
        title="No sources yet"
        description="What is imported or uploaded shows where it came from here."
        action={add}
      />
    );
  }
  return (
    <Card column divide>
      {sources.map((source) => (
        <Stack
          key={source.slug}
          direction="horizontal"
          align="center"
          justify="between"
          gap="cozy"
          paddingInline="comfortable"
          paddingBlock="cozy"
          data-slot="source-row"
        >
          <Stack gap="tight" grow minWidth="none">
            <Text size="supporting" weight="emphasis" truncate>
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.source(source.slug)}>{source.name}</Link>
              </Anchor>
            </Text>
            <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
              {factLine(source)}
            </Text>
            {source.checkError && (
              <Text size="caption" color="status-error">
                The last check failed.
              </Text>
            )}
          </Stack>
          {(source.updateAvailable || source.declared) && (
            <Stack shrink={false}>
              {source.declared ? (
                <Text size="caption" color="subtle">
                  Managed in files
                </Text>
              ) : (
                <StateLine status="pending">Update available</StateLine>
              )}
            </Stack>
          )}
        </Stack>
      ))}
    </Card>
  );
}
