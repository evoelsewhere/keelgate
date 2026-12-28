'use client';

/** @tier 3: factories-scoped. The triggers of a step: when each last fired, and its switch for who may use it. */

import { useState } from 'react';
import Link from 'next/link';
import { Badge, Stack, Text, Toggle } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentType } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { toggleState } from '../../../triggers/_components/trigger-list';
import { updateTrigger } from '../../../triggers/_services/triggers-api';
import type { TriggerRow } from '../../../triggers/_types';
import type { FlowTrigger } from '../../_lib/flow-model';

/** What a person can do from the panel of a step. */
export interface StepActions {
  /** The agents the viewer sees, which say which of them they may run. */
  agents: AgentType[] | null;
  /** A trigger was turned on or off. */
  onSwitched: () => void;
  /** Opens the deliveries of the step. */
  onDeliveries: (step: string) => void;
}

function Switch({ trigger, actions }: { trigger: TriggerRow; actions: StepActions }) {
  /** What was asked for, until the next read of the trigger says it. */
  const [asked, setAsked] = useState<{ of: TriggerRow; enabled: boolean } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const enabled = asked?.of === trigger ? asked.enabled : trigger.enabled;

  async function turn(on: boolean) {
    setAsked({ of: trigger, enabled: on });
    setProblem(null);
    const { error } = await updateTrigger(trigger.id, { enabled: on });
    if (error === null) return actions.onSwitched();
    setAsked(null);
    setProblem(error);
  }

  return (
    <Stack direction="horizontal" align="center" gap="snug" shrink={false}>
      {problem && (
        <Text as="span" size="caption" color="status-error" role="alert">
          {problem}
        </Text>
      )}
      <Toggle
        checked={enabled}
        onChange={(on) => void turn(on)}
        aria-label={`${trigger.enabled ? 'Disable' : 'Enable'} ${trigger.name}`}
      />
    </Stack>
  );
}

/** One trigger. Without a row the viewer may not see it, or it was not applied, so only its name is known. */
export function StepTrigger({
  of,
  sheet,
  actions,
}: {
  of: FlowTrigger;
  /** On a phone the switches stand under each other at the edge. */
  sheet: boolean;
  actions: StepActions;
}) {
  const { name, trigger } = of;
  const canWrite = useHasScope('triggers:write');
  const tenantLocked = useTenantLocked();
  if (!trigger) {
    return (
      <Text as="span" size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
        {name}
      </Text>
    );
  }
  const last = trigger.stats.lastFiredAt;
  const state = toggleState(trigger, {
    canWrite,
    tenantLocked,
    canRunAgent: (id) => actions.agents?.some((a) => a.id === id && a.can_run) ?? false,
  });
  // The panel shows what the person may do and nothing else.
  const switches = state.allowed && !state.disabled;
  // A switch says itself that the trigger is off.
  const badge = !trigger.enabled && (trigger.autoPausedAt || !switches) && (
    <Badge variant="dim" size="sm">
      {trigger.autoPausedAt ? 'Paused after failures' : 'Off'}
    </Badge>
  );
  const link = (
    <Text as="span" size="caption" color="accent" style={{ overflowWrap: 'anywhere' }}>
      <Link href={APP_ROUTES.trigger(trigger.id)}>{name}</Link>
    </Text>
  );
  const fired = (
    <Text as="span" size="caption" color="subtle">
      {last === null ? (
        'Never fired'
      ) : (
        <>
          Fired <TimeAgo at={last} />
        </>
      )}
    </Text>
  );
  if (sheet) {
    return (
      <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
        <Stack gap="none" minWidth="none" align="start" grow>
          {link}
          {fired}
        </Stack>
        {badge}
        {switches && <Switch trigger={trigger} actions={actions} />}
      </Stack>
    );
  }
  // One line, in columns that line up from trigger to trigger.
  return (
    <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
      <Stack grow minWidth="none">
        {link}
      </Stack>
      {badge}
      <Stack shrink={false} style={{ width: 96 }}>
        {fired}
      </Stack>
      <Stack shrink={false} align="end" style={{ minWidth: 40 }}>
        {switches && <Switch trigger={trigger} actions={actions} />}
      </Stack>
    </Stack>
  );
}
