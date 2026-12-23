'use client';

/** @tier 3 — environments-scoped. CRUD UI for the /environments list page. */

import { useCallback, useMemo, useState } from 'react';
import NextLink from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Button,
  DataTable,
  Icon,
  Stack,
  Text,
  ConfirmDialog,
  EmptyState,
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { DataTableColumn } from '@keelgate/hades';
import type {
  ConnectionCatalogEntry,
  EnvironmentSizeReport,
  SandboxImage,
  SoftwareCatalog,
} from '@keelgate/shared/api';
import { deleteEnvironment } from '../_services/environments-api';
import { EnvironmentWizard } from './environment-wizard';
import { imageProblem, sizeLabel } from '@keelgate/lib/environments';
import type { EnvironmentRow } from '../_types';
import { managedInGit } from '@keelgate/lib/declarative';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import {
  ManagedInGitBadge,
  ManagedInGitCallout,
  PageHeader,
  PermissionHint,
  RecordList,
  SoftwareChips,
  useFitsTable,
} from '@keelgate/components';
import { ImageWarning } from './image-warning';
import { EnvironmentMenu } from './environment-menu';
import { EnvironmentReach } from './environment-reach';
import { EnvironmentRecordCard } from './environment-record-card';
import { EnvironmentView } from './environment-view';
import { EnvironmentStatus } from './environment-status';
import type { PresetName } from './environment-size';

interface EnvironmentsPageProps {
  rows: EnvironmentRow[];
  connections: ConnectionCatalogEntry[];
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  /** The sizes, presets and server figures, or null when they did not load. */
  sizes: EnvironmentSizeReport | null;
  /** The software catalogue and templates, or null when they did not load. */
  software?: SoftwareCatalog | null;
  error: string | null;
}

// ── Helpers ───────────────────────────────────────────────────────────────────

/** A shorter list is read at a glance and needs no search. */
const SEARCH_FROM = 6;

function environmentMatchesSearch(row: EnvironmentRow, q: string): boolean {
  const lower = q.toLowerCase();
  return (
    row.name.toLowerCase().includes(lower) ||
    row.slug.toLowerCase().includes(lower) ||
    row.description.toLowerCase().includes(lower) ||
    row.sandboxImage.toLowerCase().includes(lower) ||
    row.egressHosts.some((h) => h.toLowerCase().includes(lower)) ||
    row.connectors.some((c) => c.connection.toLowerCase().includes(lower))
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

export function EnvironmentsPage({
  rows,
  connections,
  images,
  sizes,
  software = null,
  error,
}: EnvironmentsPageProps) {
  const router = useRouter();
  const wide = useFitsTable();
  const { productName } = useBrand();

  // null = closed; { environment: null } = create; { environment: row } = edit.
  const [formState, setFormState] = useState<{
    environment: EnvironmentRow | null;
    step?: 'software' | 'size';
    preset?: PresetName | undefined;
  } | null>(null);
  const mayChangeSettings = useHasScope('platform:settings:write');
  const canWrite = useHasScope('agents:environments:write');
  // A locked tenant takes its environments from the configuration repository.
  const locked = useTenantLocked();
  const [deleteCandidate, setDeleteCandidate] = useState<EnvironmentRow | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [viewed, setViewed] = useState<EnvironmentRow | null>(null);

  const edit = useCallback((environment: EnvironmentRow) => setFormState({ environment }), []);
  const updateSoftware = useCallback(
    (environment: EnvironmentRow) => setFormState({ environment, step: 'software' }),
    [],
  );
  // From the view, a suggested size opens the form on it, and saving stays the person's step.
  const applySize = useCallback((environment: EnvironmentRow, preset: PresetName) => {
    setViewed(null);
    setFormState({ environment, step: 'size', preset });
  }, []);
  // A row opens the form, or the environment as text where the person may not change it.
  const open = useCallback(
    (row: EnvironmentRow) => {
      if (canWrite && !managedInGit(row.declared, locked)) edit(row);
      else setViewed(row);
    },
    [canWrite, locked, edit],
  );

  const handleDeleteConfirm = useCallback(async () => {
    if (!deleteCandidate) return;
    setDeleting(true);
    setDeleteError(null);
    const result = await deleteEnvironment(deleteCandidate.id);
    setDeleting(false);
    if (result.error) {
      setDeleteError(result.error);
      return;
    }
    setDeleteCandidate(null);
    router.refresh();
  }, [deleteCandidate, router]);

  const columns = useMemo<DataTableColumn<EnvironmentRow>[]>(
    () => [
      {
        id: 'name',
        header: 'Name',
        gridWidth: 'minmax(0, 1.3fr)',
        minWidth: '12rem',
        locked: true,
        wrap: true,
        sortable: true,
        sortAccessor: (row) => row.name,
        cell: (row) => (
          <Stack gap="tight" minWidth="none">
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Text size="supporting" weight="emphasis">
                {row.name}
              </Text>
              {row.declared && <ManagedInGitBadge repository={row.repository} />}
            </Stack>
            {row.description && (
              <Text size="caption" color="muted" truncate title={row.description}>
                {row.description}
              </Text>
            )}
            <SoftwareChips software={row.software ?? []} catalog={software} limit={3} />
          </Stack>
        ),
      },
      {
        id: 'reach',
        header: 'Can reach',
        gridWidth: 'minmax(0, 1.5fr)',
        minWidth: '12rem',
        locked: true,
        wrap: true,
        filter: {
          mode: 'client',
          searchable: true,
          options: [...new Set(rows.flatMap((row) => row.connectors.map((c) => c.connection)))]
            .sort()
            .map((name) => ({ value: name, label: name })),
          filterFn: (row, selected) => row.connectors.some((c) => selected.has(c.connection)),
        },
        cell: (row) => <EnvironmentReach environment={row} />,
      },
      {
        id: 'image',
        header: 'Image',
        gridWidth: '12rem',
        minWidth: '10rem',
        locked: true,
        sortable: true,
        sortAccessor: (row) => row.sandboxImage,
        cell: (row) => {
          const problem = imageProblem(row.sandboxImage, images);
          return (
            <Stack gap="tight" minWidth="none">
              <Text size="supporting" mono truncate title={row.sandboxImage}>
                {row.sandboxImage}
              </Text>
              {problem && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <ImageWarning problem={problem} />
                  </TooltipTrigger>
                  <TooltipContent>{problem}</TooltipContent>
                </Tooltip>
              )}
            </Stack>
          );
        },
      },
      {
        id: 'size',
        header: 'Size',
        gridWidth: '15rem',
        minWidth: '11rem',
        locked: true,
        wrap: true,
        cell: (row) => (
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" color="muted">
              {sizeLabel(row.size)}
            </Text>
            <EnvironmentStatus
              environment={row}
              catalog={software}
              onUpdate={
                canWrite && !managedInGit(row.declared, locked) ? updateSoftware : undefined
              }
            />
          </Stack>
        ),
      },
      {
        id: 'actions',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '3.5rem',
        cell: (row) => (
          <EnvironmentMenu
            environment={row}
            canWrite={canWrite}
            readOnly={managedInGit(row.declared, locked)}
            onView={setViewed}
            onEdit={edit}
            onDelete={setDeleteCandidate}
          />
        ),
      },
    ],
    [rows, images, software, canWrite, locked, edit, updateSoftware],
  );

  const createButton = locked ? undefined : (
    <PermissionHint allowed={canWrite} action="create environments">
      <Button
        size={wide ? 'sm' : 'lg'}
        disabled={!canWrite}
        onClick={() => setFormState({ environment: null })}
      >
        <Icon name="plus" size="xs" />
        New environment
      </Button>
    </PermissionHint>
  );

  const searchFn = rows.length >= SEARCH_FROM ? environmentMatchesSearch : undefined;
  const empty = !error && rows.length === 0;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Environments"
        description="The sandbox an agent runs in: its image, size and what it can reach."
        about={`Attach environments to an agent on its configuration page. An agent without one runs on the ${productName} base image.`}
        // With no environment the empty state offers it, so it shows once.
        {...(createButton && !empty && { primaryAction: createButton })}
        actions={
          <Button variant="ghost" size={wide ? 'sm' : 'lg'} asChild>
            <NextLink href={APP_ROUTES.sandboxImages}>Sandbox images</NextLink>
          </Button>
        }
      />

      {locked && <ManagedInGitCallout subject="Environments in this tenant" />}

      {error ? (
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Environments did not load"
            description={error}
            action={
              <Button variant="outline" size="sm" onClick={() => router.refresh()}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : empty ? (
        <EmptyState
          icon="layers"
          title="No environments yet"
          description="Agents run in the default sandbox until you add one."
          action={createButton}
        />
      ) : !wide ? (
        <RecordList
          data={rows}
          getRowKey={(row) => row.id}
          sortBy={(row) => row.name}
          noun="environments"
          searchPlaceholder="Search environments…"
          {...(searchFn && { searchFn })}
          emptyMessage="No environments."
          filteredEmptyMessage="No environments match your search."
          renderItem={(row) => (
            <EnvironmentRecordCard
              environment={row}
              images={images}
              catalog={software}
              onUpdate={updateSoftware}
              canWrite={canWrite}
              readOnly={managedInGit(row.declared, locked)}
              onOpen={open}
              onView={setViewed}
              onEdit={edit}
              onDelete={setDeleteCandidate}
            />
          )}
        />
      ) : (
        <TooltipProvider>
          <DataTable
            data={rows}
            columns={columns}
            getRowKey={(row) => row.id}
            noun="environments"
            searchPlaceholder="Search environments…"
            {...(searchFn && { searchFn })}
            onRowClick={open}
            rowLabel={(row) => `Open ${row.name}`}
            defaultSortId="name"
            defaultSortDir="asc"
            emptyMessage="No environments."
            filteredEmptyMessage="No environments match your search."
          />
        </TooltipProvider>
      )}

      {viewed && (
        <EnvironmentView
          environment={viewed}
          images={images}
          catalog={software}
          canWrite={canWrite}
          onApplySize={
            canWrite && !managedInGit(viewed.declared, locked)
              ? (preset) => applySize(viewed, preset)
              : undefined
          }
          onClose={() => setViewed(null)}
        />
      )}

      {/* Create / edit wizard, keyed so its internal state resets per open. */}
      {formState && (
        <EnvironmentWizard
          key={formState.environment?.id ?? 'create'}
          environment={formState.environment}
          environments={rows}
          connections={connections}
          images={images}
          sizes={sizes}
          catalog={software}
          {...(formState.step && { initialStep: formState.step })}
          initialPreset={formState.preset}
          mayChangeSettings={mayChangeSettings}
          onClose={() => setFormState(null)}
          onSaved={() => {
            setFormState(null);
            router.refresh();
          }}
        />
      )}

      {/* Delete confirmation */}
      <ConfirmDialog
        open={!!deleteCandidate}
        title={`Delete ${deleteCandidate?.name ?? 'environment'}?`}
        description="This cannot be undone. An environment that an agent uses cannot be deleted."
        confirmLabel="Delete environment"
        confirming={deleting}
        error={deleteError}
        onConfirm={() => void handleDeleteConfirm()}
        onClose={() => {
          setDeleteCandidate(null);
          setDeleteError(null);
        }}
      />
    </Stack>
  );
}
