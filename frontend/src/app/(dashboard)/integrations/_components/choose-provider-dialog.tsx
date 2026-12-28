'use client';

/** @tier 3 — integrations-scoped. Which system to connect. */

import { Grid, Modal, ModalBody, ModalHeader, Text } from '@keelgate/hades';
import { PROVIDER_LABEL, ProviderLogo, RecordCard, RecordCardList } from '@keelgate/components';
import type { IntegrationProvider } from '@keelgate/shared/api';
import { PROVIDER_GUIDES } from '../_providers';

const CHOICES: { provider: IntegrationProvider; summary: string }[] = [
  {
    provider: 'github',
    summary: 'Pushes, issues and pull requests start agents, which work on your repositories.',
  },
  ...Object.values(PROVIDER_GUIDES),
];

interface ChooseProviderDialogProps {
  onChoose: (provider: IntegrationProvider) => void;
  onClose: () => void;
}

export function ChooseProviderDialog({ onChoose, onClose }: ChooseProviderDialogProps) {
  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader title="Connect" description="Choose the system your agents work with." />
      <ModalBody>
        {/* Two columns from `md`: one column of them all stood taller than it was wide. */}
        <Grid cols={{ base: 1, md: 2 }} gap="snug">
          {CHOICES.map(({ provider, summary }) => (
            <RecordCardList key={provider}>
              <RecordCard
                title={PROVIDER_LABEL[provider]}
                leading={<ProviderLogo provider={provider} />}
                subtitle={
                  <Text size="caption" color="muted">
                    {summary}
                  </Text>
                }
                onClick={() => onChoose(provider)}
                label={`Connect ${PROVIDER_LABEL[provider]}`}
              />
            </RecordCardList>
          ))}
        </Grid>
      </ModalBody>
    </Modal>
  );
}
