'use client';

/**
 * @tier 3 — catalogs-scoped. The sources: where the skills and plugins of the library come from. The
 * library's source filter leads here, and the way back leads to the library.
 */

import Link from 'next/link';
import { Anchor, Button, Card, EmptyState, Icon, Stack, Text } from '@keelgate/hades';
import { PageHeader, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { SkillSourceSummary } from '@keelgate/shared/api';
import { useAddSkills } from '../_hooks/use-add-skills';
import type { SkillsLoadError } from '../_types';
import { KIND_LABEL } from '../_types/sources';
import { LoadErrorAlert } from './load-error-alert';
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

interface Props {
  sources: SkillSourceSummary[];
  error: SkillsLoadError | null;
}

export function SourcesPage({ sources, error }: Props) {
  const add = useAddSkills();
  const wide = useIsWide();
  const addButton = add.allowed && (
    <Button size={wide ? 'sm' : 'lg'} onClick={add.open}>
      <Icon name="plus" size="xs" />
      Add
    </Button>
  );
  const none = !error && sources.length === 0;
  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" asChild>
          <Link href={APP_ROUTES.catalogs.root}>
            <Icon name="arrow-left" size="xs" />
            Library
          </Link>
        </Button>
      </Stack>
      <PageHeader
        title="Sources"
        description="The repositories and uploads that the skills and plugins of the library come from."
        {...(addButton && !none && { primaryAction: addButton })}
      />
      {error ? (
        <LoadErrorAlert title="Sources did not load" error={error} />
      ) : none ? (
        <EmptyState
          icon="box"
          title="No sources yet"
          description="What is imported or uploaded shows where it came from here."
          action={addButton || undefined}
        />
      ) : (
        <SourceRows sources={sources} />
      )}
      {add.dialog}
    </Stack>
  );
}

function SourceRows({ sources }: { sources: SkillSourceSummary[] }) {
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
