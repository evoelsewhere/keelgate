'use client';

/** @tier 3 — agents-scoped. One agent in the card view: identity, status, description and facts. */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Card, CardContent, CardFooter, Stack, Text } from '@keelgate/hades';
import { AgentAvatar, StatusBadge, Branded } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS, type AgentListRow } from '../_types';
import { StartRunButton } from './agent-actions';
import { OriginBadge } from '../../factories/_components/factory-badge';
import type { FactoryRef } from '../../factories/_hooks/use-factories';

export interface AgentCardProps {
  agent: AgentListRow;
  /** Runs live now, or null when the counts could not be read. */
  liveRuns: number | null;
  /** Spend in the period, or null when it could not be read. */
  spend: number | null;
  /** Where a declared agent comes from, when that is known. */
  factory: FactoryRef | undefined;
  /** Says where a declared agent comes from. */
  origin: boolean;
  onRun: (agent: AgentListRow) => void;
}

/** Ends the description at its second line with an ellipsis. */
const CLAMP_2 = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

export function AgentCard({ agent, liveRuns, spend, factory, origin, onRun }: AgentCardProps) {
  const router = useRouter();
  const href = APP_ROUTES.agents.detail(agent.slug);
  const facts = [
    agent.framework,
    liveRuns === null ? 'running –' : `${liveRuns} running`,
    spend === null ? 'spend –' : fmtUsd(spend),
  ];

  return (
    // The whole card is a mouse target; the name is the keyboard route to the same page, so the
    // card takes no button role that would nest the run button inside it.
    <Card column onClick={() => router.push(href)} style={{ cursor: 'pointer' }}>
      <CardContent padded grow>
        <Stack gap="cozy">
          <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
            {/* It works while a run of the agent does. */}
            <AgentAvatar slug={agent.slug} size={40} state={liveRuns ? 'working' : 'idle'} />
            <Stack gap="none" grow minWidth="none">
              <Text size="supporting" weight="emphasis" truncate title={agent.name}>
                {/* The name reads as a title; it underlines to show that it opens the agent. */}
                <Link
                  href={href}
                  onClick={(e) => e.stopPropagation()}
                  className="rounded-sm hover:underline focus-visible:outline-2 focus-visible:outline-accent"
                >
                  {agent.name}
                </Link>
              </Text>
              <Text mono size="caption" color="muted" truncate title={agent.slug}>
                {agent.slug}
              </Text>
            </Stack>
            <Stack shrink>
              <StatusBadge
                status={AGENT_STATE_STATUS[agent.state] ?? 'unknown'}
                label={AGENT_STATE_LABEL[agent.state]}
              />
            </Stack>
          </Stack>
          {(agent.identityMode === 'delegated' || (origin && (agent.declared || factory))) && (
            <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
              {agent.identityMode === 'delegated' && (
                <Text size="caption" color="subtle">
                  Delegated
                </Text>
              )}
              {origin && (agent.declared || factory) && (
                <OriginBadge factory={factory} repository={agent.repository} />
              )}
            </Stack>
          )}
          <Text size="supporting" color="muted" style={CLAMP_2}>
            {agent.description || 'No description.'}
          </Text>
        </Stack>
      </CardContent>

      <CardFooter compact justify="between" onClick={(e) => e.stopPropagation()}>
        <Stack grow minWidth="none">
          <Branded name={agent.frameworkKey}>
            <Text size="caption" color="muted" tabular truncate title={facts.join(', ')}>
              {facts.join(', ')}
            </Text>
          </Branded>
        </Stack>
        <StartRunButton agent={agent} onRun={onRun} />
      </CardFooter>
    </Card>
  );
}
