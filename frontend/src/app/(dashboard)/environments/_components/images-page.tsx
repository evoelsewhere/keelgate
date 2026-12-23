'use client';

/** @tier 3 — environments-scoped. The sandbox images at /environments/images. */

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
  StatusDot,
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
import type { SandboxImage } from '@keelgate/shared/api';
import { useHasScope } from '../../_components/permissions-provider';
import { checkImageAgain, imageFailure, removeImage } from '../_services/images-api';
import { imageState, ORIGIN_LABEL, readOnlyReason, shortDigest } from '../_lib/image-words';
import { ImageAddDialog } from './image-add-dialog';
import { ImageEditDialog } from './image-edit-dialog';
import { ImagesNav } from './images-nav';

const WRAP = { overflowWrap: 'anywhere' } as const;

function Identity({ image }: { image: SandboxImage }) {
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" weight="emphasis" style={WRAP}>
        {image.name}
      </Text>
      {image.description && (
        <Text size="caption" color="muted">
          {image.description}
        </Text>
      )}
      <Text size="micro" mono color="subtle" style={WRAP}>
        {image.image}
      </Text>
      {image.digest && (
        <Text size="micro" mono color="subtle" title={image.digest}>
          {shortDigest(image.digest)}
        </Text>
      )}
    </Stack>
  );
}

function State({ image }: { image: SandboxImage }) {
  const state = imageState(image);
  return (
    <Stack gap="tight" minWidth="none">
      <Stack direction="horizontal" align="center" gap="tight">
        <StatusDot status={state.status} size="sm" />
        <Text size="supporting">{state.label}</Text>
      </Stack>
      {state.detail && (
        <Text size="caption" color="muted" style={WRAP}>
          {state.detail}
        </Text>
      )}
    </Stack>
  );
}

function Source({ image }: { image: SandboxImage }) {
  const reason = readOnlyReason(image);
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting">{ORIGIN_LABEL[image.origin ?? 'file']}</Text>
      {reason && (
        <Text size="caption" color="subtle">
          {reason}
        </Text>
      )}
    </Stack>
  );
}

function UsedBy({ image }: { image: SandboxImage }) {
  const names = image.environments ?? [];
  return (
    <Text size="supporting" color={names.length ? 'foreground' : 'subtle'} style={WRAP}>
      {names.length ? names.join(', ') : 'No environment'}
    </Text>
  );
}

/** What a new check of a saved image found. */
interface Notice {
  variant: 'success' | 'warning' | 'error';
  message: string;
}

export function ImagesPage({
  images,
  apiAuthoring,
  error,
}: {
  images: SandboxImage[];
  apiAuthoring: boolean;
  error: string | null;
}) {
  const router = useRouter();
  const wide = useFitsTable();
  const canWrite = useHasScope('platform:sandbox-images:write');
  const [adding, setAdding] = useState(false);
  const [edited, setEdited] = useState<SandboxImage | null>(null);
  const [doomed, setDoomed] = useState<SandboxImage | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [checking, setChecking] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);

  async function recheck(image: SandboxImage) {
    setChecking(image.name);
    setNotice(null);
    const res = await checkImageAgain(image.name);
    setChecking(null);
    if (!res.ok)
      return setNotice({ variant: 'error', message: `${image.name}: ${imageFailure(res)}` });
    const { read_problem, valid, problem, digest = '' } = res.data;
    if (read_problem)
      setNotice({
        variant: 'warning',
        message: `${image.name}: the registry could not be read, so the image stays as it was. ${read_problem}`,
      });
    else if (!valid)
      setNotice({ variant: 'error', message: `${image.name} cannot be used: ${problem}` });
    else
      setNotice({
        variant: 'success',
        message: `${image.name} was checked and is pinned to ${shortDigest(digest)}.`,
      });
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
    const res = await removeImage(doomed.name);
    setDeleting(false);
    if (!res.ok) {
      const holders = res.details.environments;
      setDeleteError(
        res.code === 'image_in_use' && Array.isArray(holders)
          ? `Environments use this image: ${holders.join(', ')}. Choose another image for them first.`
          : imageFailure(res),
      );
      return;
    }
    closeDelete();
    router.refresh();
  }

  const actions = (image: SandboxImage) =>
    canWrite && apiAuthoring && image.origin === 'console' ? (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={`Actions for ${image.name}`}
            disabled={checking === image.name}
          >
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => setEdited(image)}>Edit</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void recheck(image)}>Check again</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setDoomed(image)}>Delete</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    ) : null;

  const menuColumn: DataTableColumn<SandboxImage> = {
    id: 'actions',
    header: '',
    gridWidth: '3.5rem',
    cell: actions,
  };
  const columns: DataTableColumn<SandboxImage>[] = wide
    ? [
        {
          id: 'image',
          header: 'Image',
          gridWidth: 'minmax(0, 1.6fr)',
          wrap: true,
          cell: (image) => <Identity image={image} />,
        },
        {
          id: 'state',
          header: 'State',
          gridWidth: 'minmax(0, 1fr)',
          wrap: true,
          cell: (image) => <State image={image} />,
        },
        {
          id: 'source',
          header: 'Source',
          gridWidth: '11rem',
          wrap: true,
          cell: (image) => <Source image={image} />,
        },
        {
          id: 'used',
          header: 'Used by',
          gridWidth: 'minmax(0, 0.8fr)',
          wrap: true,
          cell: (image) => <UsedBy image={image} />,
        },
        menuColumn,
      ]
    : [
        {
          id: 'image',
          header: 'Image',
          gridWidth: 'minmax(0, 1fr)',
          wrap: true,
          cell: (image) => (
            <Stack gap="snug" minWidth="none">
              <Identity image={image} />
              <State image={image} />
              <Source image={image} />
              <UsedBy image={image} />
            </Stack>
          ),
        },
        menuColumn,
      ];

  const addButton = apiAuthoring ? (
    <PermissionHint allowed={canWrite} action="add sandbox images">
      <Button size={wide ? 'sm' : 'lg'} disabled={!canWrite} onClick={() => setAdding(true)}>
        <Icon name="plus" size="xs" />
        Add image
      </Button>
    </PermissionHint>
  ) : undefined;

  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal">
        <Anchor asChild size="sm">
          <NextLink href={APP_ROUTES.environments}>← Environments</NextLink>
        </Anchor>
      </Stack>
      <ImagesNav current={APP_ROUTES.sandboxImages} />
      <PageHeader
        title="Sandbox images"
        description="The tools a sandbox starts with. An environment chooses one of these."
        {...(addButton && { primaryAction: addButton })}
      />
      {!apiAuthoring && <ManagedInGitCallout subject="Sandbox images in this organization" />}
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
            title="Sandbox images did not load"
            description={error}
            action={
              <Button variant="outline" size="sm" onClick={() => router.refresh()}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : images.length === 0 ? (
        <EmptyState
          icon="layers"
          title="No sandbox images"
          description="Add an image built on the sandbox base image."
        />
      ) : (
        <DataTable
          data={images}
          columns={columns}
          getRowKey={(image) => image.name}
          hideHeader={!wide}
          columnToggle={false}
          noun="images"
          searchPlaceholder="Search images…"
          searchFn={(image, q) =>
            [image.name, image.description, image.image].some((v) => v.toLowerCase().includes(q))
          }
          emptyMessage="No images match your search."
        />
      )}
      {adding && (
        <ImageAddDialog
          onClose={() => setAdding(false)}
          onAdded={() => {
            setAdding(false);
            router.refresh();
          }}
        />
      )}
      {edited && (
        <ImageEditDialog
          image={edited}
          onClose={() => {
            setEdited(null);
            // A closed stale form leaves a stale list behind it.
            router.refresh();
          }}
          onSaved={() => {
            setEdited(null);
            router.refresh();
          }}
        />
      )}
      {doomed && (
        <ConfirmDialog
          open
          title={`Delete ${doomed.name}?`}
          description={
            doomed.environments?.length
              ? `Environments use this image: ${doomed.environments.join(', ')}. It can be deleted once they use another.`
              : 'This cannot be undone. Its saved registry sign-in is removed with it.'
          }
          confirmLabel="Delete image"
          confirming={deleting}
          error={deleteError}
          onConfirm={() => void confirmDelete()}
          onClose={closeDelete}
        />
      )}
    </Stack>
  );
}
