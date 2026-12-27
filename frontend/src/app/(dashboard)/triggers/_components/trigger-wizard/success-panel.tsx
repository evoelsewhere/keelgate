'use client';

/** @tier 3 — triggers-scoped. Shown in place of the wizard body once the
 * trigger exists: the shared confirmation, then whatever the kind needs the
 * operator to take away before closing. */

import { Button, Heading, Icon, Stack, Text } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { SigningKey } from '../message-target';
import { isRouted } from './wizard-state';
import type { DoneContentProps, TriggerKindDefinition, WizardContext, WizardState } from './types';

export interface SuccessPanelProps {
  definition: TriggerKindDefinition;
  state: WizardState;
  context: WizardContext;
  triggerId: string;
  sourceId?: string;
  endpoint?: string;
  secret?: string;
  /** The key that signs a message to a web address, told once. */
  signingKey?: string;
  onClose: () => void;
  onCreateAnother: () => void;
}

export function SuccessPanel({
  definition,
  state,
  context,
  triggerId,
  sourceId,
  endpoint,
  secret,
  signingKey,
  onClose,
  onCreateAnother,
}: SuccessPanelProps) {
  const { productName } = useBrand();
  const agent = context.agents.find((a) => a.id === state.agentTypeId);
  const agentLabel = isRouted(state, context)
    ? `the agent ${productName} picks for each delivery`
    : agent?.name?.trim() || agent?.slug || 'the agent';
  const KindDone: React.ComponentType<DoneContentProps> = definition.doneContent;

  return (
    <Stack
      grow
      align="center"
      // Centred, the top of the long steps of a template could not be scrolled to.
      justify={state.newSourceTemplate === null ? 'center' : 'start'}
      gap="comfortable"
      padding="relaxed"
      overflowY="auto"
    >
      <Stack align="center" gap="snug">
        <Icon
          name="check-circle"
          size="xl"
          color="accent"
          container
          containerVariant="accent"
          circle
          label=""
        />
        <Heading variant="subsection">Trigger created</Heading>
        <Text size="supporting" color="muted" align="center">
          <Text as="span" size="supporting" mono weight="emphasis">
            {state.name}
          </Text>{' '}
          is live and will {state.sendsMessage ? 'send its message' : `run ${agentLabel}`}.
        </Text>
      </Stack>

      <KindDone
        state={state}
        context={context}
        triggerId={triggerId}
        sourceId={sourceId}
        endpoint={endpoint}
        secret={secret}
      />

      {signingKey !== undefined && (
        <Stack minWidth={{ base: 'full', sm: 'prose' }} maxWidth={{ base: 'full', sm: 'prose' }}>
          <SigningKey value={signingKey} />
        </Stack>
      )}

      <Stack direction="horizontal" wrap justify="center" gap="cozy">
        <Button variant="secondary" size="lg" onClick={onClose}>
          Done
        </Button>
        <Button size="lg" onClick={onCreateAnother}>
          Create another
          <Icon name="plus" />
        </Button>
      </Stack>
    </Stack>
  );
}
