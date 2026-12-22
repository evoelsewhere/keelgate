'use client';

/**
 * @tier 3 — triggers-scoped. Why a trigger needs attention and what to do about it, first in the
 * trigger's dialog. It shows for the triggers `needsAttention` counts.
 */

import { Alert, Button, Stack, Text } from '@keelgate/hades';
import { PermissionHint } from '@keelgate/components';
import { relativeTime } from '../_types';
import type { TriggerRow } from '../_types';

/** The newest failed delivery in hand. The trigger itself carries no reason. */
export interface LastFailure {
  reason: string;
  at: string;
}

interface TriggerAttentionProps {
  trigger: TriggerRow;
  /** Null when no failed delivery is loaded. */
  failure: LastFailure | null;
  /** Whether the caller may turn a paused trigger on again. */
  canTurnOn: boolean;
  onTurnOn: () => void;
  onSeeFailed: () => void;
}

const failures = (n: number) => `${n} failure${n === 1 ? '' : 's'} in a row`;

export function TriggerAttention({
  trigger,
  failure,
  canTurnOn,
  onTurnOn,
  onSeeFailed,
}: TriggerAttentionProps) {
  if (trigger.sourceMissing) {
    return (
      <Alert variant="error">
        The source of this trigger was deleted. It no longer fires and can only be turned off or
        deleted.
      </Alert>
    );
  }

  const paused = trigger.autoPausedAt !== null;
  if (!paused && !(trigger.enabled && trigger.consecutiveFailures > 0)) return null;

  return (
    <Alert variant={paused ? 'error' : 'warning'}>
      <Stack gap="snug" align="start">
        <Text size="supporting">
          {paused
            ? `The platform paused this trigger after ${failures(trigger.consecutiveFailures)}, ${relativeTime(trigger.autoPausedAt)}.`
            : `${failures(trigger.consecutiveFailures)}.`}
        </Text>
        {failure !== null && (
          <Text size="supporting" color="muted">
            Last failure {relativeTime(failure.at)}: {failure.reason}
          </Text>
        )}
        {paused ? (
          <PermissionHint allowed={canTurnOn} action="turn triggers on or off">
            <Button variant="outline" size="sm" disabled={!canTurnOn} onClick={onTurnOn}>
              Turn on
            </Button>
          </PermissionHint>
        ) : (
          <Button variant="outline" size="sm" onClick={onSeeFailed}>
            See failed deliveries
          </Button>
        )}
      </Stack>
    </Alert>
  );
}
