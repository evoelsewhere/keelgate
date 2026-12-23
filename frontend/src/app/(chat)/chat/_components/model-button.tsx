'use client';

/**
 * @tier 3 — chat-scoped. The model of the run about to start, in the composer's footer: a button that
 * opens the models with their prices and the effort of the chosen one. An agent that takes no other
 * model has its model's name there instead.
 */

import { useState } from 'react';
import {
  BottomSheet,
  Button,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Stack,
  Text,
} from '@keelgate/hades';
import { ModelMark, ModelPicker } from '@keelgate/components';
import type { AgentTypeRow as Agent } from '@keelgate/app/(dashboard)/agents/_types';
import type { ModelObject } from '@keelgate/shared/api';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import { effortOf, runFields, takesRunChoice, type RunChoice } from '../_lib/run-model';

const family = (id: string) => (id.includes('/') ? id.split('/')[0]! : '');
const shortName = (id: string) => id.slice(id.indexOf('/') + 1);

export function ModelButton({
  agent,
  models,
  choice,
  onChoice,
  phone,
}: {
  agent: Agent;
  /** The models to offer, the agent's own first; null while they load or when they did not. */
  models: ModelObject[] | null;
  choice: RunChoice | null;
  onChoice: (next: (current: RunChoice | null) => RunChoice | null) => void;
  phone: boolean;
}) {
  const [open, setOpen] = useState(false);
  if (!agent.modelId) return null;

  const selected = choice?.model ?? agent.modelId;
  const model = models?.find((m) => m.id === selected);
  const name = model?.display_name || shortName(selected);
  const changed = Object.keys(runFields(choice, agent)).length > 0;
  const effort = choice?.effort;

  const face = (
    <>
      <ModelMark family={model?.family || family(selected)} />
      <Text as="span" size="supporting" color={changed ? 'foreground' : 'muted'} truncate>
        {name}
        {effort ? `, ${EFFORT_LABELS[effort]}` : ''}
      </Text>
    </>
  );

  if (!takesRunChoice(agent)) {
    return (
      <Stack
        direction="horizontal"
        align="center"
        gap="tight"
        minWidth="none"
        paddingInline="snug"
        title="Every run of this agent uses this model"
      >
        {face}
      </Stack>
    );
  }

  const trigger = (
    <Button
      variant="ghost"
      size="sm"
      aria-label={`Model: ${name}${changed ? ', for this run' : ''}`}
      disabled={!models}
      {...(phone && { onClick: () => setOpen(true) })}
      style={{ minWidth: 0, flexShrink: 1 }}
    >
      {face}
      <Icon name="chevron-down" size="2xs" color="subtle" label="" />
    </Button>
  );

  const list = models && (
    <Stack gap="cozy" paddingInline="snug" paddingBlock="snug">
      <ModelPicker
        models={models}
        first={{ id: agent.modelId, label: 'Agent’s default' }}
        value={selected}
        onChange={(id) => onChoice((current) => ({ model: id, effort: current?.effort }))}
        effort={{
          value: effortOf(choice ?? { model: selected }, agent),
          onChange: (next) => onChoice(() => ({ model: selected, effort: next })),
          // The agent's own model runs at the agent's effort unless another level is named.
          noDefaultFor: agent.reasoningEffort ? agent.modelId : undefined,
        }}
      />
      {changed && (
        <Button variant="ghost" size="sm" onClick={() => onChoice(() => null)}>
          Use the agent’s default
        </Button>
      )}
    </Stack>
  );

  return (
    <Stack direction="horizontal" align="center" gap="none" minWidth="none">
      {phone ? (
        <>
          {trigger}
          <BottomSheet open={open} onOpenChange={setOpen} title="Model for this run">
            <Stack style={{ paddingTop: 36, paddingInline: 8 }}>{list}</Stack>
          </BottomSheet>
        </>
      ) : (
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>{trigger}</PopoverTrigger>
          <PopoverContent wide align="start" collisionPadding={8}>
            <Stack
              style={{
                maxHeight: 'min(26rem, var(--radix-popover-content-available-height))',
                overflowY: 'auto',
              }}
            >
              {list}
            </Stack>
          </PopoverContent>
        </Popover>
      )}
      {changed && !phone && (
        <Button
          variant="ghost"
          size="icon-sm"
          shape="pill"
          aria-label="Use the agent’s default model"
          title="Use the agent’s default"
          onClick={() => onChoice(() => null)}
        >
          <Icon name="close" size="2xs" label="" />
        </Button>
      )}
    </Stack>
  );
}
