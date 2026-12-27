'use client';

/**
 * @tier 3 — agents-scoped. One agent as a row of the narrow list: status first, then running
 * runs, spend and runtime, and the control that starts a run.
 */

import { Badge, Stack, Text } from '@keelgate/hades';
import { AgentAvatar, RecordCard, StatusBadge, useIsWide } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS } from '../_types';
import type { AgentListRow } from '../_types';
import { StartRunButton } from './agent-actions';
import { OriginBadge } from '../../factories/_components/factory-badge';
import type { FactoryRef } from '../../factories/_hooks/use-factories';

export interface AgentRecordCardProps {
  agent: AgentListRow;
  /** Runs live now, or null when the counts could not be read. */
  liveRuns: number | null;
  /** Spend in the period, or null when it could not be read. */
  spend: number | null;
  /** Where a declared agent comes from, when that is known. */
  factory: FactoryRef | undefined;
  /** Says where a declared agent comes from. */
  origin: boolean;
  onOpen: (agent: AgentListRow) => void;
  onRun: (agent: AgentListRow) => void;
}

export function AgentRecordCard({
  agent,
  liveRuns,
  spend,
  factory,
  origin,
  onOpen,
  onRun,
}: AgentRecordCardProps) {
  // A phone has room for the icon alone, under the status; wider, the button stands beside it.
  const wide = useIsWide();
  const marked =
    agent.identityMode === 'delegated' || (origin && (agent.declared || factory !== undefined));
  return (
    <RecordCard
      leading={<AgentAvatar slug={agent.slug} size={32} />}
      title={agent.name}
      subtitle={
        <Text mono size="caption" color="muted" truncate title={agent.slug}>
          {agent.slug}
        </Text>
      }
      trailing={
        <Stack
          direction={wide ? 'horizontal' : 'vertical'}
          align={wide ? 'center' : 'end'}
          gap={wide ? 'cozy' : 'tight'}
        >
          <StatusBadge
            status={AGENT_STATE_STATUS[agent.state] ?? 'unknown'}
            label={AGENT_STATE_LABEL[agent.state]}
          />
          <Stack onClick={(e) => e.stopPropagation()}>
            <StartRunButton agent={agent} onRun={onRun} icon={!wide} />
          </Stack>
        </Stack>
      }
      fields={[
        { label: 'Running', value: liveRuns === null ? '–' : String(liveRuns) },
        { label: 'Spend', value: spend === null ? '–' : fmtUsd(spend) },
        { label: 'Runtime', value: agent.framework },
      ]}
      {...(marked && {
        footer: (
          <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
            {agent.identityMode === 'delegated' && (
              <Badge variant="default" size="sm">
                Delegated
              </Badge>
            )}
            {origin && (agent.declared || factory) && (
              <OriginBadge factory={factory} repository={agent.repository} />
            )}
          </Stack>
        ),
      })}
      onClick={() => onOpen(agent)}
      label={`Open ${agent.name}`}
    />
  );
}
