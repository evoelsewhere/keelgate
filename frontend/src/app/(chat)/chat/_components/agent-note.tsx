'use client';

/**
 * @tier 3 — chat-scoped. The lines under the new chat's composer: what the chosen agent does, how
 * it acts and the way to its page, or what to do about an agent the viewer cannot start.
 */

import Link from 'next/link';
import { Anchor, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentTypeRow as Agent } from '@keelgate/app/(dashboard)/agents/_types';

const clamp = (lines: number) =>
  ({
    display: '-webkit-box',
    WebkitLineClamp: lines,
    WebkitBoxOrient: 'vertical',
    overflow: 'hidden',
    overflowWrap: 'anywhere',
  }) as const;

export function AgentNote({ agent, phone }: { agent: Agent | null; phone: boolean }) {
  // The room for every line is kept, so a change of agent does not move the composer.
  const lines = phone ? 2 : 1;
  // On a phone the line on how it acts may wrap too.
  const room = phone ? 72 : 34;
  return (
    <Stack gap="snug" style={{ padding: '0 14px', minHeight: room }}>
      {agent && (
        <>
          {agent.description && (
            <Text size="caption" color="muted" title={agent.description} style={clamp(lines)}>
              {agent.description}
            </Text>
          )}
          <Stack direction="horizontal" gap="snug" wrap>
            <Text size="caption" color="muted">
              {!agent.canRun
                ? 'Ask an admin for access, or choose another agent.'
                : agent.identityMode === 'delegated'
                  ? 'Acts for you, with your access.'
                  : 'Acts as itself, with its own access.'}
            </Text>
            <Text size="caption">
              <Anchor asChild>
                <Link href={APP_ROUTES.agents.detail(agent.slug)}>About {agent.name}</Link>
              </Anchor>
            </Text>
          </Stack>
        </>
      )}
    </Stack>
  );
}
