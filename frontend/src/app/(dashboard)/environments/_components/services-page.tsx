'use client';

/** @tier 3 — environments-scoped. The team's own services at /environments/services. */

import { useState } from 'react';
import NextLink from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Anchor,
  Button,
  Callout,
  ConfirmDialog,
  DataTable,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import {
  ManagedInGitCallout,
  PageHeader,
  PermissionHint,
  useFitsTable,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { TeamService } from '@keelgate/shared/api';
import { useHasScope } from '../../_components/permissions-provider';
import { checkServiceAgain, removeService, serviceFailure } from '../_services/services-api';
import { shortDigest } from '../_lib/image-words';
import { ImagesNav } from './images-nav';
import { ServiceDialog } from './service-dialog';

const WRAP = { overflowWrap: 'anywhere' } as const;

function Identity({ service }: { service: TeamService }) {
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" weight="emphasis" style={WRAP}>
        {service.name}
      </Text>
      <Text size="caption" color="muted">
        {service.description}
      </Text>
      <Text size="micro" mono color="subtle" style={WRAP}>
        {service.image}
      </Text>
      <Text size="micro" mono color="subtle" title={service.digest}>
        {shortDigest(service.digest)}
      </Text>
    </Stack>
  );
}

function Runs({ service }: { service: TeamService }) {
  const ports = [service.port, ...(service.also_ports ?? [])];
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" mono style={WRAP}>
        localhost:{ports.join(', ')}
      </Text>
      <Text size="caption" color="muted">
        {service.memory}, as user {service.user}
      </Text>
      {service.download_error && (
        <Text size="caption" color="muted" style={WRAP}>
          Download failed: {service.download_error}
        </Text>
      )}
    </Stack>
  );
}

function UsedBy({ service }: { service: TeamService }) {
  const names = service.environments ?? [];
  return (
    <Text size="supporting" color={names.length ? 'foreground' : 'subtle'} style={WRAP}>
      {names.length ? names.join(', ') : 'No environment'}
    </Text>
  );
}

interface Notice {
  variant: 'success' | 'warning' | 'error';
  message: string;
}

export function ServicesPage({
  services,
  apiAuthoring,
  error,
}: {
  services: TeamService[];
  apiAuthoring: boolean;
  error: string | null;
}) {
  const router = useRouter();
  const wide = useFitsTable();
  const canWrite = useHasScope('platform:sandbox-images:write');
  const [adding, setAdding] = useState(false);
  const [edited, setEdited] = useState<TeamService | null>(null);
  const [doomed, setDoomed] = useState<TeamService | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [checking, setChecking] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);

  async function recheck(service: TeamService) {
    setChecking(service.name);
    setNotice(null);
    const res = await checkServiceAgain(service.name);
    setChecking(null);
    if (!res.ok)
      return setNotice({ variant: 'error', message: `${service.name}: ${serviceFailure(res)}` });
    const { read_problem, digest } = res.data;
    setNotice(
      read_problem
        ? {
            variant: 'warning',
            message: `${service.name}: the registry could not be read, so the image stays as it was. ${read_problem}`,
          }
        : {
            variant: 'success',
            message: `${service.name} was checked and is pinned to ${shortDigest(digest)}.`,
          },
    );
    router.refresh();
  }

  function closeDelete() {
    setDoomed(null);
    setDeleteError(null);
  }

  async function confirmDelete() {
    if (!doomed) return;
    setDeleting(true);
    setDeleteError(null);
    const res = await removeService(doomed.name);
    setDeleting(false);
    if (!res.ok) {
      const holders = res.details.environments;
      setDeleteError(
        res.code === 'service_in_use' && Array.isArray(holders)
          ? `Environments use this service: ${holders.join(', ')}. Take it out of them first.`
          : serviceFailure(res),
      );
      return;
    }
    closeDelete();
    router.refresh();
  }

  const writable = canWrite && apiAuthoring;
  const menuColumn: DataTableColumn<TeamService> = {
    id: 'actions',
    header: '',
    gridWidth: '3.5rem',
    cell: (service) =>
      writable ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`Actions for ${service.name}`}
              disabled={checking === service.name}
            >
              <Icon name="more-horizontal" size="2xs" label="" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => setEdited(service)}>Edit</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => void recheck(service)}>Check again</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => setDoomed(service)}>Delete</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null,
  };
  const columns: DataTableColumn<TeamService>[] = wide
    ? [
        {
          id: 'service',
          header: 'Service',
          gridWidth: 'minmax(0, 1.6fr)',
          wrap: true,
          cell: (service) => <Identity service={service} />,
        },
        {
          id: 'runs',
          header: 'Runs on',
          gridWidth: 'minmax(0, 1fr)',
          wrap: true,
          cell: (service) => <Runs service={service} />,
        },
        {
          id: 'used',
          header: 'Used by',
          gridWidth: 'minmax(0, 0.8fr)',
          wrap: true,
          cell: (service) => <UsedBy service={service} />,
        },
        menuColumn,
      ]
    : [
        {
          id: 'service',
          header: 'Service',
          gridWidth: 'minmax(0, 1fr)',
          wrap: true,
          cell: (service) => (
            <Stack gap="snug" minWidth="none">
              <Identity service={service} />
              <Runs service={service} />
              <UsedBy service={service} />
            </Stack>
          ),
        },
        menuColumn,
      ];

  const addButton = apiAuthoring ? (
    <PermissionHint allowed={canWrite} action="add services">
      <Button size={wide ? 'sm' : 'lg'} disabled={!canWrite} onClick={() => setAdding(true)}>
        <Icon name="plus" size="xs" />
        Add service
      </Button>
    </PermissionHint>
  ) : undefined;

  const saved = () => {
    setAdding(false);
    setEdited(null);
    router.refresh();
  };

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Anchor asChild size="sm">
          <NextLink href={APP_ROUTES.environments}>← Environments</NextLink>
        </Anchor>
      </Stack>
      <ImagesNav current={APP_ROUTES.teamServices} />
      <PageHeader
        title="Your services"
        description="Servers of your own that run beside a sandbox, like the databases of the catalogue."
        {...(addButton && { primaryAction: addButton })}
      />
      {!apiAuthoring && <ManagedInGitCallout subject="Services in this organization" />}
      {notice && (
        <Callout variant={notice.variant}>
          <Stack role="status">
            <Text size="supporting" style={WRAP}>
              {notice.message}
            </Text>
          </Stack>
        </Callout>
      )}
      {error ? (
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Your services did not load"
            description={error}
            action={
              <Button variant="outline" size="sm" onClick={() => router.refresh()}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : services.length === 0 ? (
        <EmptyState
          icon="box"
          title="No services of your own"
          description="Add a server the catalogue does not have. It listens on 127.0.0.1 only."
        />
      ) : (
        <DataTable
          data={services}
          columns={columns}
          getRowKey={(service) => service.name}
          hideHeader={!wide}
          columnToggle={false}
          noun="services"
          searchPlaceholder="Search services…"
          searchFn={(service, q) =>
            [service.name, service.description, service.image].some((v) =>
              v.toLowerCase().includes(q),
            )
          }
          emptyMessage="No services match your search."
        />
      )}
      {adding && <ServiceDialog onClose={() => setAdding(false)} onSaved={saved} />}
      {edited && (
        <ServiceDialog
          service={edited}
          onClose={() => {
            setEdited(null);
            router.refresh();
          }}
          onSaved={saved}
        />
      )}
      {doomed && (
        <ConfirmDialog
          open
          title={`Delete ${doomed.name}?`}
          description={
            doomed.environments?.length
              ? `Environments use this service: ${doomed.environments.join(', ')}. It can be deleted once they no longer name it.`
              : 'This cannot be undone. Its saved registry sign-in is removed with it.'
          }
          confirmLabel="Delete service"
          confirming={deleting}
          error={deleteError}
          onConfirm={() => void confirmDelete()}
          onClose={closeDelete}
        />
      )}
    </Stack>
  );
}
