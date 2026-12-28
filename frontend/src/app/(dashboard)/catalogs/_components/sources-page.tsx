'use client';

/**
 * @tier 3 — catalogs-scoped. The sources: where the skills and plugins of the library come from. The
 * library's source filter leads here, and the way back leads to the library.
 */

import Link from 'next/link';
import {
  Anchor,
  Button,
  Card,
  DataTable,
  EmptyState,
  Icon,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { PageHeader, useFitsTable, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { SkillSourceSummary } from '@keelgate/shared/api';
import { useAddSkills } from '../_hooks/use-add-skills';
import type { SkillsLoadError } from '../_types';
import { KIND_LABEL } from '../_types/sources';
import { LoadErrorAlert } from './load-error-alert';
import { plural } from './skill-format';
import { StateLine } from './state-line';

/** "Marketplace, acme/market, follows its branch" */
function fromLine(source: SkillSourceSummary): string {
  return [
    KIND_LABEL[source.kind],
    ...(source.repository ? [source.repository] : []),
    ...(source.follow ? ['follows its branch'] : []),
  ].join(', ');
}

const skillsWords = (source: SkillSourceSummary) =>
  source.skillCount === null ? null : plural(source.skillCount, 'skill');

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

function Name({ source }: { source: SkillSourceSummary }) {
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" weight="emphasis" truncate>
        <Anchor asChild>
          <Link href={APP_ROUTES.catalogs.source(source.slug)}>{source.name}</Link>
        </Anchor>
      </Text>
      {source.checkError && (
        <Text size="caption" color="status-error">
          The last check failed.
        </Text>
      )}
    </Stack>
  );
}

function State({ source }: { source: SkillSourceSummary }) {
  if (source.declared)
    return (
      <Text size="caption" color="subtle">
        Managed in files
      </Text>
    );
  return source.updateAvailable ? <StateLine status="pending">Update available</StateLine> : null;
}

const COLUMNS: DataTableColumn<SkillSourceSummary>[] = [
  {
    id: 'name',
    header: 'Source',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '12rem',
    locked: true,
    cell: (source) => <Name source={source} />,
  },
  {
    id: 'from',
    header: 'From',
    gridWidth: 'minmax(0, 1.4fr)',
    minWidth: '14rem',
    cell: (source) => (
      <Text size="supporting" color="muted" truncate title={fromLine(source)}>
        {fromLine(source)}
      </Text>
    ),
  },
  {
    id: 'skills',
    header: 'Holds',
    gridWidth: '8rem',
    cell: (source) => (
      <Text size="supporting" tabular>
        {skillsWords(source)}
      </Text>
    ),
  },
  {
    id: 'state',
    header: '',
    gridWidth: '11rem',
    align: 'right',
    cell: (source) => <State source={source} />,
  },
];

function SourceRows({ sources }: { sources: SkillSourceSummary[] }) {
  const columns = useFitsTable();
  if (columns)
    return (
      <DataTable
        data={sources}
        columns={COLUMNS}
        getRowKey={(source) => source.slug}
        noun="sources"
        columnToggle={false}
      />
    );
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
        >
          <Stack gap="tight" grow minWidth="none">
            <Name source={source} />
            <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
              {[fromLine(source), skillsWords(source)].filter(Boolean).join(', ')}
            </Text>
          </Stack>
          {(source.updateAvailable || source.declared) && (
            <Stack shrink={false}>
              <State source={source} />
            </Stack>
          )}
        </Stack>
      ))}
    </Card>
  );
}
