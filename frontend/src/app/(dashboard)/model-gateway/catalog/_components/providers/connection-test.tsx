'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useCallback, useRef, useState } from 'react';
import { Stack, StatusDot, Text } from '@keelgate/hades';
import { testResultMessage, type TestResult } from '../../_utils/providers';
import type { RequestResult } from '../../_utils/providers-api';

type TestState =
  { kind: 'idle' } | { kind: 'running' } | { kind: 'done'; ok: boolean; text: string };

/**
 * The state of a connection test. `reset` drops the answer, and also an answer
 * still on its way, when what was tested has changed.
 */
export function useConnectionTest() {
  const [state, setState] = useState<TestState>({ kind: 'idle' });
  const latest = useRef(0);

  const reset = useCallback(() => {
    latest.current += 1;
    setState({ kind: 'idle' });
  }, []);

  const run = useCallback(async (test: () => Promise<RequestResult<{ data: TestResult }>>) => {
    latest.current += 1;
    const id = latest.current;
    setState({ kind: 'running' });
    const res = await test();
    if (latest.current !== id) return;
    setState(
      res.ok
        ? {
            kind: 'done',
            ok: res.data.data.result === 'ok',
            text: testResultMessage(res.data.data),
          }
        : { kind: 'done', ok: false, text: `The test did not run. ${res.message}` },
    );
  }, []);

  return { state, running: state.kind === 'running', run, reset };
}

/** The answer of a test as a dot and a sentence, announced when it arrives. */
export function TestResultLine({ state }: { state: TestState }) {
  return (
    <Stack role="status" minWidth="none">
      {state.kind === 'running' && (
        <Text size="supporting" color="muted">
          Testing the connection…
        </Text>
      )}
      {state.kind === 'done' && (
        <Stack direction="horizontal" align="baseline" gap="snug">
          <StatusDot status={state.ok ? 'healthy' : 'error'} size="sm" aria-hidden />
          <Text size="supporting">{state.text}</Text>
        </Stack>
      )}
    </Stack>
  );
}
