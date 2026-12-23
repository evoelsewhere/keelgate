'use client';

/** @tier 3 — mcp-gateway-scoped. "Test connection" and what it found. */

import { useCallback, useRef, useState } from 'react';
import { Button, Stack, StatusDot, Text } from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { testMcpServer } from '@keelgate/lib/console-items-api';
import type { McpTestResult } from '@keelgate/shared/console-items';
import { toolCount } from './server-words';

const REASONS: Record<string, string> = {
  address_refused:
    'This address is private, or does not use https. The operator must allow private addresses before it can be used.',
  unreachable: 'The server was not reached. Check the address.',
  tls: 'The secure connection failed. Check the certificate of the server.',
  unauthorized: 'The server refused the credential.',
  not_mcp: 'The address answered, but not as an MCP server.',
  timeout: 'The server did not answer within 10 seconds.',
  redirected:
    'The server answered with a redirect, which is not followed. Enter the final address.',
};

type State =
  | { kind: 'idle' }
  | { kind: 'running' }
  | { kind: 'failed'; text: string }
  | { kind: 'ok'; tools: { name: string; description?: string }[]; truncated: boolean };

function stateOf(result: McpTestResult): State {
  if (result.ok) return { kind: 'ok', tools: result.tools, truncated: result.truncated === true };
  return { kind: 'failed', text: REASONS[result.reason] ?? 'The test failed.' };
}

/** `reset` drops the answer, and one still on its way, when what was tested has changed. */
export function useServerTest() {
  const [state, setState] = useState<State>({ kind: 'idle' });
  const latest = useRef(0);

  const reset = useCallback(() => {
    latest.current += 1;
    setState({ kind: 'idle' });
  }, []);

  const run = useCallback(async (body: Record<string, unknown>) => {
    latest.current += 1;
    const id = latest.current;
    setState({ kind: 'running' });
    const res = await testMcpServer(body);
    if (latest.current !== id) return;
    if (res.ok) return setState(stateOf(res.data));
    setState({
      kind: 'failed',
      // A server saved a moment ago is not yet known to the gateway.
      text:
        res.status === 404 && 'server' in body
          ? 'Still connecting. The gateway has not picked this server up yet. Try again in a moment.'
          : res.code === 'credential_unavailable'
            ? 'The saved credential cannot be read. Ask the operator to check the encryption key.'
            : `The test did not run. ${res.message}`,
    });
  }, []);

  return { state, run, reset };
}

export function ServerTest({
  test,
  onTest,
  label = 'Test connection',
  disabled = false,
  note,
}: {
  test: ReturnType<typeof useServerTest>;
  onTest: () => void;
  label?: string;
  disabled?: boolean;
  /** What the test leaves out. */
  note?: string;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const { state } = test;
  return (
    <Stack gap="snug" minWidth="none">
      <Stack direction="horizontal">
        <Button
          type="button"
          variant="outline"
          size={size}
          disabled={disabled || state.kind === 'running'}
          onClick={onTest}
        >
          {label}
        </Button>
      </Stack>
      {note && (
        <Text size="caption" color="muted">
          {note}
        </Text>
      )}
      <Stack role="status" gap="snug" minWidth="none">
        {state.kind === 'running' && (
          <Text size="supporting" color="muted">
            Connecting…
          </Text>
        )}
        {state.kind === 'failed' && (
          <Stack direction="horizontal" align="baseline" gap="snug">
            <StatusDot status="error" size="sm" aria-hidden />
            <Text size="supporting">{state.text}</Text>
          </Stack>
        )}
        {state.kind === 'ok' && (
          <>
            <Stack direction="horizontal" align="baseline" gap="snug">
              <StatusDot status="healthy" size="sm" aria-hidden />
              <Text size="supporting">
                Connected. {state.truncated ? 'The first ' : ''}
                {toolCount(state.tools.length)}.
              </Text>
            </Stack>
            {state.tools.map((tool) => (
              <Stack key={tool.name} gap="none" minWidth="none">
                <Text size="caption" mono style={{ overflowWrap: 'anywhere' }}>
                  {tool.name}
                </Text>
                {tool.description && (
                  <Text size="caption" color="muted" truncate title={tool.description}>
                    {tool.description}
                  </Text>
                )}
              </Stack>
            ))}
          </>
        )}
      </Stack>
    </Stack>
  );
}
