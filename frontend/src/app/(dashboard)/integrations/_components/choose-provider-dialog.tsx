'use client';

/** @tier 3 — integrations-scoped. Which system to connect. */

import { Modal, ModalBody, ModalHeader, Text } from '@keelgate/hades';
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
    <Modal open onClose={onClose} size="lg">
      <ModalHeader title="Connect" description="Choose the system your agents work with." />
      <ModalBody>
        <RecordCardList>
          {CHOICES.map(({ provider, summary }) => (
            <RecordCard
              key={provider}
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
          ))}
        </RecordCardList>
      </ModalBody>
    </Modal>
  );
}
