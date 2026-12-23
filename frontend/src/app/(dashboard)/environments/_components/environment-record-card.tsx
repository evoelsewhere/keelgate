'use client';

/**
 * @tier 3 — environments-scoped. One environment as a row on a narrow screen: its name, what it can
 * reach, then its image and size. A press opens it.
 */

import { Stack, Text } from '@keelgate/hades';
import { ManagedInGitBadge, RecordCard } from '@keelgate/components';
import { imageProblem, sizeLabel } from '@keelgate/lib/environments';
import type { SandboxImage } from '@keelgate/shared/api';
import type { EnvironmentRow } from '../_types';
import { ImageWarning } from './image-warning';
import { EnvironmentReach } from './environment-reach';
import { EnvironmentMenu, type EnvironmentMenuProps } from './environment-menu';

export interface EnvironmentRecordCardProps extends EnvironmentMenuProps {
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  onOpen: (environment: EnvironmentRow) => void;
}

export function EnvironmentRecordCard({ images, onOpen, ...menu }: EnvironmentRecordCardProps) {
  const env = menu.environment;
  const problem = imageProblem(env.sandboxImage, images);
  return (
    <RecordCard
      title={env.name}
      label={`Open ${env.name}`}
      onClick={() => onOpen(env)}
      trailing={<EnvironmentMenu {...menu} />}
      subtitle={
        <Stack gap="tight" minWidth="none">
          {env.declared && (
            <Stack direction="horizontal">
              <ManagedInGitBadge />
            </Stack>
          )}
          <EnvironmentReach environment={env} inWords />
          <Text size="caption" color="subtle" style={{ overflowWrap: 'anywhere' }}>
            {[env.sandboxImage, sizeLabel(env.size)].filter(Boolean).join(', ')}
          </Text>
          {problem && <ImageWarning problem={problem} />}
        </Stack>
      }
    />
  );
}
