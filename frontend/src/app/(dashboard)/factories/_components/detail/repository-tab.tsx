'use client';

/** @tier 3: factories-scoped. Where a factory comes from, what it brings, how it is kept in step, and the way to let it go. */

import { useState } from 'react';
import {
  Alert,
  Anchor,
  Button,
  Card,
  CardContent,
  ConfirmDialog,
  FactList,
  Heading,
  Stack,
  Text,
  Toggle,
  type Fact,
} from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import type { RepositoryImport } from '@keelgate/shared/api';
import type { FactoryActions } from '../../_hooks/use-factory-actions';
import type { FactoryParts } from '../../_lib/flow-model';
import { kindCounts, refusedItems, shortCommit } from '../../_lib/repository-import';
import { PartsList } from './parts-list';

export interface RepositoryTabProps {
  factory: RepositoryImport;
  parts: FactoryParts;
  actions: FactoryActions;
  /** The person may write agents and the tenant takes writes from the console. */
  canWrite: boolean;
  onDisconnected: () => void;
}

export function RepositoryTab({
  factory,
  parts,
  actions,
  canWrite,
  onDisconnected,
}: RepositoryTabProps) {
  const [leaving, setLeaving] = useState(false);
  const github = `https://github.com/${factory.repository}`;
  const facts: Fact[] = [
    {
      label: 'Repository',
      value: (
        <Anchor href={github} target="_blank" rel="noopener noreferrer">
          {factory.repository}
        </Anchor>
      ),
      mono: true,
    },
    { label: 'Branch', value: factory.branch || 'the default branch', mono: factory.branch !== '' },
    ...(factory.commit
      ? [
          {
            label: 'Last commit applied',
            value: (
              <Anchor
                href={`${github}/commit/${factory.commit}`}
                target="_blank"
                rel="noopener noreferrer"
              >
                {shortCommit(factory.commit)}
              </Anchor>
            ),
            mono: true,
          },
        ]
      : []),
    { label: 'Applied', value: <TimeAgo at={factory.applied_at ?? null} /> },
    { label: 'Checked', value: <TimeAgo at={factory.checked_at ?? null} /> },
    { label: 'GitHub connection', value: factory.connection, mono: true },
    { label: 'With the rights of', value: factory.approved_by.name || factory.approved_by.id },
  ];
  const failed = (action: string) =>
    actions.problem?.action === action ? actions.problem.message : null;

  // What was refused is why a person comes here, so it stands first.
  const refused = refusedItems(factory).length > 0;
  const brings = (
    <Stack gap="cozy">
      <Stack gap="tight">
        <Heading variant="label">What it brings</Heading>
        <Text size="caption" color="muted">
          {kindCounts(factory.items) || 'Nothing yet'}, and what the last sync did with each.
        </Text>
      </Stack>
      <PartsList factory={factory} parts={parts} actions={actions} canWrite={canWrite} />
    </Stack>
  );

  return (
    <Stack gap="comfortable" maxWidth="document">
      {refused && brings}
      <Card>
        <CardContent padded>
          <FactList facts={facts} />
        </CardContent>
      </Card>

      <Card>
        <CardContent padded>
          <Stack gap="cozy">
            <Stack direction="horizontal" justify="between" align="start" gap="comfortable">
              <Stack gap="tight" minWidth="none">
                <Text size="supporting" weight="emphasis">
                  Sync automatically
                </Text>
                <Text size="caption" color="muted">
                  Each change on {factory.branch || 'the default branch'} is applied within about a
                  minute, also when it removes something. Whoever can merge into it can change these
                  agents, up to the rights of the person who turned this on.
                </Text>
              </Stack>
              <Toggle
                checked={factory.follow}
                disabled={!canWrite || actions.busy !== null}
                aria-label={`Sync ${factory.repository} automatically`}
                onChange={(on) => void actions.follow(on)}
              />
            </Stack>
            {failed('follow') && <Alert variant="error">{failed('follow')}</Alert>}
          </Stack>
        </CardContent>
      </Card>

      {refused ? null : brings}

      {canWrite && (
        <Card>
          <CardContent padded>
            <Stack
              direction={{ base: 'vertical', md: 'horizontal' }}
              justify="between"
              align="start"
              gap="cozy"
            >
              <Stack gap="tight" minWidth="none">
                <Text size="supporting" weight="emphasis">
                  Disconnect the repository
                </Text>
                <Text size="caption" color="muted">
                  The agents, environments and triggers stay and no longer change with the
                  repository. The factory stays, and you change it here.
                </Text>
              </Stack>
              <Stack shrink>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={actions.busy !== null}
                  onClick={() => setLeaving(true)}
                >
                  Disconnect
                </Button>
              </Stack>
            </Stack>
          </CardContent>
        </Card>
      )}
      <ConfirmDialog
        open={leaving}
        onClose={() => {
          setLeaving(false);
          actions.forget();
        }}
        title="Disconnect the repository"
        description={`${kindCounts(factory.items) || 'Nothing'} from ${factory.repository} will stay and work as before. They no longer change with the repository, and you can edit them here.`}
        confirmLabel="Disconnect"
        confirming={actions.busy === 'disconnect'}
        error={failed('disconnect')}
        onConfirm={() =>
          void actions.disconnect().then((gone) => {
            if (gone) onDisconnected();
          })
        }
      />
    </Stack>
  );
}
