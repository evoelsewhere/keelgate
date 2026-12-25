'use client';

/**
 * @tier 3 — run-page-scoped. The button that moves a queued run to the front of the organization's
 * queue, for a person who may stop every run in it.
 */

import { useRef, useState } from 'react';
import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { useHasScope } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import { ApiRoute } from '@keelgate/lib/routing';
import type { QueuedRun } from '@keelgate/shared/api';

const sentence = (text: string) => `${text.charAt(0).toUpperCase()}${text.slice(1)}.`;

/** Moves the run. Returns what the reader has to know when it did not move, else null. */
async function move(runId: string): Promise<string | null> {
  let res: Response;
  try {
    res = await fetch(ApiRoute.runs.front(runId), { method: 'POST' });
  } catch {
    return 'Could not reach the server. Try again.';
  }
  const body = (await res.json().catch(() => ({}))) as { moved?: boolean; message?: string };
  if (!res.ok) return body.message ? sentence(body.message) : 'The run did not move. Try again.';
  return body.moved
    ? null
    : 'It stays where it is. The runs before it have been passed three times.';
}

/** `onMoved` reads the queue again. Nothing is drawn for a run that has no other before it. */
export function MoveToFront({ wait, onMoved }: { wait: QueuedRun; onMoved: () => void }) {
  const mayMove = useHasScope('agents:runs:write');
  const [moving, setMoving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  // Set in the same tick as the press, so that a double click moves once.
  const pressed = useRef(false);
  if (!mayMove || !wait.place || wait.place < 2) return null;

  const press = async () => {
    if (pressed.current) return;
    pressed.current = true;
    setMoving(true);
    setProblem(await move(wait.run_id));
    pressed.current = false;
    setMoving(false);
    onMoved();
  };

  return (
    <Stack direction="horizontal" align="center" gap="snug" wrap>
      <Button size="xs" variant="outline" onClick={() => void press()} disabled={moving}>
        <Icon name="arrow-up" size="2xs" label="" />
        Move to the front
      </Button>
      {problem && (
        <Text size="caption" color="muted" role="status">
          {problem}
        </Text>
      )}
    </Stack>
  );
}
