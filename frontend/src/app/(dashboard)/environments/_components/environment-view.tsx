'use client';

/**
 * @tier 3 — environments-scoped. An environment as text, for a person who may not change it or one
 * that is managed in git.
 */

import {
  FactList,
  Modal,
  ModalBody,
  ModalColumns,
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
import { SizeUsageNote } from './size-usage-note';
import { SetupResults } from './setup-results';
import { toAmount, type PresetName } from './environment-size';

export function EnvironmentView({
  environment,
  images,
  catalog,
  canWrite = false,
  onApplySize,
  onClose,
}: {
  environment: EnvironmentRow;
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  catalog?: SoftwareCatalog | null;
  /** Whether the person may clear the setup results. */
  canWrite?: boolean;
  /** Opens the form on a suggested size. Left out where the environment cannot change. */
  onApplySize?: ((preset: PresetName) => void) | undefined;
  onClose: () => void;
}) {
  const problem = imageProblem(environment.sandboxImage, images);
  const { software = [], variables = [], setupScript, agentGuide } = environment;
  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader title={environment.name} />
      <ModalBody>
        <ModalColumns>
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
            <SizeUsageNote
              usage={environment.usage}
              limitBytes={toAmount('memory', environment.size.memory) * 2 ** 30 || 0}
              catalog={catalog}
              onApply={onApplySize && ((suggestion) => onApplySize(suggestion.size))}
            />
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
          </Stack>
          <Stack gap="relaxed">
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
            <SetupResults environment={environment} canClear={canWrite} />
            <ReachList hosts={environment.egressHosts} connectors={environment.connectors} />
          </Stack>
        </ModalColumns>
      </ModalBody>
    </Modal>
  );
}
