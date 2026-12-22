'use client';

/**
 * @tier 3 — environments-scoped. An environment as text, for a person who may not change it or one
 * that is managed in git.
 */

import { FactList, Modal, ModalBody, ModalHeader, Stack } from '@keelgate/hades';
import type { SandboxImage } from '@keelgate/shared/api';
import { imageProblem } from '@keelgate/lib/environments';
import type { EnvironmentRow } from '../_types';
import { sizeWords } from '../_lib/environment-words';
import { ReachList } from './environment-reach-list';

export function EnvironmentView({
  environment,
  images,
  onClose,
}: {
  environment: EnvironmentRow;
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  onClose: () => void;
}) {
  const problem = imageProblem(environment.sandboxImage, images);
  return (
    <Modal open onClose={onClose} size="lg">
      <ModalHeader title={environment.name} />
      <ModalBody>
        <Stack gap="relaxed">
          <FactList
            facts={[
              { label: 'Slug', value: environment.slug, mono: true, copy: environment.slug },
              { label: 'Description', value: environment.description || 'None' },
              { label: 'Sandbox image', value: environment.sandboxImage, mono: true },
              ...(problem ? [{ label: 'Image problem', value: problem }] : []),
              { label: 'Size', value: sizeWords(environment.size) || 'Platform default' },
            ]}
          />
          <ReachList hosts={environment.egressHosts} connectors={environment.connectors} />
        </Stack>
      </ModalBody>
    </Modal>
  );
}
