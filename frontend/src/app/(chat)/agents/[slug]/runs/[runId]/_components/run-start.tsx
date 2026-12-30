'use client';

/**
 * @tier 3 — run-page-scoped. How far a run is on its way from the queue to its work. It stands where the
 * Activity tab's filters come once the agent has done something, so what is under it stays in place.
 */

import { Icon, Stack, Text } from '@keelgate/hades';
import { useRunLayout } from '../_lib/run-layout';
import { NOWRAP } from '../_lib/run-styles';
import { STARTING, type RunView } from '../_lib/run-view';

type At = 'done' | 'now' | 'ahead';

/** A step's words before it, while it goes on and after it. */
const stepsOf = (agent: string): Record<At, string>[] => [
  { ahead: 'Wait for a place', now: 'Waiting for a place', done: 'Got a place' },
  { ahead: 'Start the run', now: 'Starting the run', done: 'Run started' },
  { ahead: `${agent} gets to work`, now: `${agent} is getting to work`, done: '' },
];

function Mark({ at, waits }: { at: At; waits: boolean }) {
  return (
    <Stack align="center" justify="center" shrink style={{ width: 16, height: 16 }}>
      {at === 'done' ? (
        <Icon name="check" size="2xs" color="status-healthy" label="Done" />
      ) : at === 'now' ? (
        <Icon name={waits ? 'clock' : 'loader'} size="2xs" color="accent" label="" spin={!waits} />
      ) : (
        <Stack
          aria-hidden
          style={{ width: 6, height: 6, borderRadius: 999, background: 'var(--color-border)' }}
        />
      )}
    </Stack>
  );
}

export function RunStart({ run }: { run: RunView }) {
  const phone = useRunLayout() === 'phone';
  const current = run.state ? STARTING.indexOf(run.state) : -1;
  return (
    <Stack
      role="list"
      aria-label="Start of the run"
      direction={phone ? 'vertical' : 'horizontal'}
      align={phone ? 'stretch' : 'center'}
      gap={phone ? 'none' : 'cozy'}
      minWidth="none"
      // As high as the filters.
      style={
        phone
          ? { minHeight: 80, justifyContent: 'space-between' }
          : { minHeight: 56, paddingBlock: '16px 8px' }
      }
    >
      {stepsOf(run.agent.name).map((step, i) => {
        const at = i < current ? 'done' : i === current ? 'now' : 'ahead';
        return (
          <Stack
            key={step.ahead}
            role="listitem"
            aria-current={at === 'now' ? 'step' : undefined}
            direction="horizontal"
            align="center"
            gap="cozy"
            minWidth="none"
            style={phone || i === 0 ? undefined : { flex: '1 1 auto' }}
          >
            {!phone && i > 0 && (
              <Stack
                aria-hidden
                style={{
                  flex: '1 1 16px',
                  height: 1,
                  background: 'var(--color-border)',
                }}
              />
            )}
            <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
              <Mark at={at} waits={run.state === 'pending'} />
              <Text
                size="supporting"
                weight={at === 'now' ? 'emphasis' : undefined}
                color={at === 'now' ? undefined : at === 'done' ? 'muted' : 'subtle'}
                style={phone ? undefined : NOWRAP}
              >
                {step[at]}
              </Text>
            </Stack>
          </Stack>
        );
      })}
    </Stack>
  );
}
