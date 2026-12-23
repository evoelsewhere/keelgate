'use client';

/** @tier 3 — skills-scoped. The Skills page's Sources tab: where the skills come from. */

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import { Anchor, Badge, Card, EmptyState, Skeleton, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { SkillSourceSummary } from '@keelgate/shared/api';
import { fetchSources } from '../_services/sources-api';
import type { SkillsLoadError } from '../_types';
import { KIND_LABEL } from '../_types/sources';
import { LoadErrorAlert } from './load-error-alert';
import { plural } from './skill-format';

function factLine(source: SkillSourceSummary): string {
  return [
    KIND_LABEL[source.kind],
    ...(source.repository ? [source.repository] : []),
    ...(source.skillCount === null ? [] : [plural(source.skillCount, 'skill')]),
    ...(source.follow ? ['follows its branch'] : []),
  ].join(', ');
}

export function SourcesTab({ addSkills }: { addSkills?: React.ReactNode }) {
  const [sources, setSources] = useState<SkillSourceSummary[] | null>(null);
  const [error, setError] = useState<SkillsLoadError | null>(null);

  const load = useCallback(
    () =>
      fetchSources().then((res) => {
        setError(res.error);
        if (!res.error) setSources(res.data);
      }),
    [],
  );
  useEffect(() => {
    void load();
  }, [load]);

  if (error) return <LoadErrorAlert error={error} onRetry={() => void load()} />;
  if (!sources) {
    return (
      <Stack gap="snug" role="status" aria-label="Loading sources">
        <Skeleton shape="block" size="xl" />
        <Skeleton shape="block" size="xl" />
      </Stack>
    );
  }
  if (sources.length === 0) {
    return (
      <EmptyState
        icon="box"
        title="No sources yet"
        description="Skills that are imported or uploaded show where they came from here."
        action={addSkills}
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
              <Badge variant="secondary" size="sm">
                {source.declared ? 'Managed in files' : 'Update available'}
              </Badge>
            </Stack>
          )}
        </Stack>
      ))}
    </Card>
  );
}
