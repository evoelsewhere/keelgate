'use client';

/**
 * @tier 3 — environments-scoped. One environment as a card, the narrow-screen form of a row in the
 * environments table: the name and its image problem first, then the facts the columns carry.
 */

import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { ManagedInGitBadge, PermissionHint, RecordCard } from '@keelgate/components';
import { imageProblem, sizeLabel } from '@keelgate/lib/environments';
import type { SandboxImage } from '@keelgate/shared/api';
import type { EnvironmentRow } from '../_types';
import { EnvironmentConnectors } from './environment-connectors';

export interface EnvironmentRecordCardProps {
  environment: EnvironmentRow;
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  /** Whether the viewer may edit and delete; false hides nothing but disables the buttons. */
  canWrite: boolean;
  /** The row is managed in Git, so it has no edit or delete. */
  readOnly: boolean;
  onEdit: (environment: EnvironmentRow) => void;
  onDelete: (environment: EnvironmentRow) => void;
}

export function EnvironmentRecordCard({
  environment: env,
  images,
  canWrite,
  readOnly,
  onEdit,
  onDelete,
}: EnvironmentRecordCardProps) {
  const problem = imageProblem(env.sandboxImage, images);
  const hosts = env.egressHosts.length;
  return (
    <RecordCard
      title={env.name}
      subtitle={
        <Stack gap="tight" minWidth="none">
          <Text mono size="caption" color="muted" truncate title={env.slug}>
            {env.slug}
          </Text>
          {env.declared && <ManagedInGitBadge repository={env.repository} />}
          {env.description && (
            <Text size="caption" color="muted">
              {env.description}
            </Text>
          )}
        </Stack>
      }
      fields={[
        {
          label: 'Image',
          value: (
            <Stack gap="none" minWidth="none">
              <Text mono size="caption" truncate title={env.sandboxImage}>
                {env.sandboxImage}
              </Text>
              {problem && (
                <Text size="caption" color="status-error">
                  {problem}
                </Text>
              )}
            </Stack>
          ),
        },
        { label: 'Size', value: sizeLabel(env.size) },
        { label: 'Egress hosts', value: hosts === 0 ? '—' : String(hosts) },
        ...(env.connectors.length === 0 ? [{ label: 'Connectors', value: '—' }] : []),
      ]}
      footer={
        <Stack gap="cozy" minWidth="none">
          {env.connectors.length > 0 && <EnvironmentConnectors connectors={env.connectors} />}
          {!readOnly && (
            <Stack direction="horizontal" gap="snug">
              <PermissionHint allowed={canWrite} action="edit environments">
                <Button
                  variant="outline"
                  size="lg"
                  disabled={!canWrite}
                  onClick={() => onEdit(env)}
                  aria-label={`Edit ${env.name}`}
                >
                  <Icon name="edit" size="xs" label="" />
                  Edit
                </Button>
              </PermissionHint>
              <PermissionHint allowed={canWrite} action="delete environments">
                <Button
                  variant="ghost"
                  size="lg"
                  disabled={!canWrite}
                  onClick={() => onDelete(env)}
                  aria-label={`Delete ${env.name}`}
                >
                  <Icon name="trash" size="xs" label="" />
                  Delete
                </Button>
              </PermissionHint>
            </Stack>
          )}
        </Stack>
      }
    />
  );
}
