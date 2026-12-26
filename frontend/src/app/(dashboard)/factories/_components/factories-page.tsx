'use client';

/** @tier 3: factories-scoped. The /factories page: every repository that brings agents, and the import of another one. */

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Button, Card, EmptyState, Icon, List, ListItem, Skeleton, Stack } from '@keelgate/hades';
import { ManagedInGitCallout, PageHeader, PermissionHint, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useTenantLocked } from '../../_components/permissions-provider';
import { useFactories } from '../_hooks/use-factories';
import { useFactoryTriggers } from '../_hooks/use-factory';
import { FactoryCard } from './factory-card';
import { ImportDialog } from './imports/import-dialog';
import { useCanImport } from './use-can-import';

const WHAT = 'Teams of agents that work through a job together, imported from a repository.';

export function FactoriesPage() {
  const router = useRouter();
  const wide = useIsWide();
  const { factories, error, refresh } = useFactories();
  const { triggers } = useFactoryTriggers();
  const canWrite = useCanImport();
  const locked = useTenantLocked();
  const [importing, setImporting] = useState(false);

  const importButton = (
    <PermissionHint allowed={canWrite} action="import factories">
      <Button fullWidth={!wide} disabled={!canWrite} onClick={() => setImporting(true)}>
        <Icon name="plus" size="xs" />
        Import factory
      </Button>
    </PermissionHint>
  );
  const empty = factories !== null && factories.length === 0;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Factories"
        description={WHAT}
        // Where there is none yet, the empty state offers it, so it shows once and does not move under the pointer.
        {...(!locked && (factories?.length || error) && { primaryAction: importButton })}
      />
      {locked && <ManagedInGitCallout subject="Agents in this tenant" />}

      {factories === null ? (
        error ? (
          <Stack role="alert">
            <EmptyState
              icon="triangle-alert"
              title="Factories did not load"
              description={error}
              action={
                <Button variant="outline" size="sm" onClick={refresh}>
                  Try again
                </Button>
              }
            />
          </Stack>
        ) : (
          <Stack gap="cozy" role="status" aria-label="Loading factories" aria-busy="true">
            {[0, 1, 2].map((i) => (
              <Card key={i}>
                <Stack padding="comfortable" gap="snug">
                  <Skeleton shape="line" width="quarter" size="md" />
                  <Skeleton shape="line" width="half" size="sm" />
                </Stack>
              </Card>
            ))}
          </Stack>
        )
      ) : empty ? (
        <EmptyState
          icon="place-factories"
          title="No factories yet"
          description="A factory is a GitHub repository with agents, the triggers that start them and the sandboxes they work in. Import one and they work through a job together: one writes, another checks, a person decides."
          {...(!locked && { action: importButton })}
        />
      ) : (
        <List gap="cozy" aria-label="Factories">
          {factories.map((factory) => (
            <ListItem key={factory.id}>
              <FactoryCard factory={factory} triggers={triggers} />
            </ListItem>
          ))}
        </List>
      )}

      {importing && (
        <ImportDialog
          onClose={() => setImporting(false)}
          onImported={(imported) => router.push(APP_ROUTES.factories.detail(imported.id))}
          onUnanswered={refresh}
        />
      )}
    </Stack>
  );
}
