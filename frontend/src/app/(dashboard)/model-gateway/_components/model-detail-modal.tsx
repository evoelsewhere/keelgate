'use client';

/** @tier 3 — model-gateway-scoped. One model's facts, with its id to copy. */
import Link from 'next/link';
import {
  Button,
  FactList,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { ModelRow } from '../_types';
import { priceLines } from './price-format';
import { StatusLabel } from './status-label';

const listed = (values: string[]) => (values.length > 0 ? values.join(', ') : 'None');

export function ModelDetailModal({
  model,
  onClose,
}: {
  model: ModelRow | null;
  onClose: () => void;
}) {
  return (
    <Modal open={!!model} onClose={onClose} size="lg">
      {model && (
        <>
          <ModalHeader title={model.name} />
          <ModalBody>
            <FactList
              facts={[
                { label: 'Model ID', value: model.id, mono: true, copy: model.id },
                {
                  label: 'Status',
                  value: (
                    <StatusLabel status={model.status === 'available' ? 'healthy' : 'error'}>
                      {model.status === 'available' ? 'Available' : 'Unavailable'}
                    </StatusLabel>
                  ),
                },
                { label: 'Provider', value: model.owned_by },
                {
                  label: 'Price',
                  value: (
                    <Stack gap="none">
                      {priceLines(model.pricing).map((line) => (
                        <Text key={line} as="span" size="supporting" tabular>
                          {line}
                        </Text>
                      ))}
                    </Stack>
                  ),
                },
                { label: 'Capabilities', value: listed(model.capabilities) },
                { label: 'Input', value: listed(model.input_modalities) },
                { label: 'Output', value: listed(model.output_modalities) },
                { label: 'API formats', value: listed(model.dialects) },
                ...(model.aliases.length > 0
                  ? [{ label: 'Aliases', value: model.aliases.join(', '), mono: true }]
                  : []),
              ]}
            />
          </ModalBody>
          <ModalFooter>
            <Button asChild variant="outline">
              <Link href={APP_ROUTES.modelGateway.setup}>Set up a tool</Link>
            </Button>
          </ModalFooter>
        </>
      )}
    </Modal>
  );
}
