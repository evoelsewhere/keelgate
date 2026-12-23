'use client';

/**
 * @tier 3 — environments-scoped. An environment as text, for a person who may not change it or one
 * that is managed in git.
 */

import {
  FactList,
  Modal,
  ModalBody,
  ModalHeader,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import type { SandboxImage, SoftwareCatalog } from '@keelgate/shared/api';
import { SoftwareChips } from '@keelgate/components';
import { imageProblem, sizeLabel } from '@keelgate/lib/environments';
import type { EnvironmentRow } from '../_types';
import { ReachList } from './environment-reach-list';
import { EnvironmentStatus } from './environment-status';
import { AgentGuide } from './agent-guide';

export function EnvironmentView({
  environment,
  images,
  catalog,
  onClose,
}: {
  environment: EnvironmentRow;
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  catalog?: SoftwareCatalog | null;
  onClose: () => void;
}) {
  const problem = imageProblem(environment.sandboxImage, images);
  const { software = [], variables = [], setupScript, agentGuide } = environment;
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
              { label: 'Size', value: sizeLabel(environment.size) || 'Platform default' },
            ]}
          />
          <EnvironmentStatus environment={environment} catalog={catalog} />
          {software.length > 0 && (
            <Stack gap="snug">
              <SectionLabel>Software</SectionLabel>
              <SoftwareChips software={software} catalog={catalog} />
            </Stack>
          )}
          {variables.length > 0 && (
            <Stack gap="snug">
              <SectionLabel>Variables</SectionLabel>
              <Stack gap="tight">
                {variables.map((v) => (
                  <Text key={v.name} size="caption" mono style={{ overflowWrap: 'anywhere' }}>
                    {v.name}={v.value}
                  </Text>
                ))}
              </Stack>
            </Stack>
          )}
          {setupScript && (
            <Stack gap="snug">
              <SectionLabel>Setup script</SectionLabel>
              <Text size="caption" mono color="muted" style={{ whiteSpace: 'pre-wrap' }}>
                {setupScript}
              </Text>
            </Stack>
          )}
          {agentGuide && (
            <Stack gap="snug">
              <SectionLabel>What the agent is told</SectionLabel>
              <AgentGuide text={agentGuide} />
            </Stack>
          )}
          <ReachList hosts={environment.egressHosts} connectors={environment.connectors} />
        </Stack>
      </ModalBody>
    </Modal>
  );
}
