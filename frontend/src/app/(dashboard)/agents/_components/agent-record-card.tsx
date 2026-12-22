'use client';

/**
 * @tier 3 — agents-scoped. One agent as a card, the narrow-screen form of a row in the agents
 * table: status first, then the facts the table's columns carry, and the Run control.
 */

import { Badge, Button, Icon, Stack, Text } from '@keelgate/hades';
import {
  AgentAvatar,
  ManagedInGitBadge,
  PermissionHint,
  RecordCard,
  StatusBadge,
} from '@keelgate/components';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS, formatRelativeTime } from '../_types';
import type { AgentListRow } from '../_types';

export interface AgentRecordCardProps {
  agent: AgentListRow;
  /** Runs live now, or null when the counts could not be read. */
  liveRuns: number | null;
  onOpen: (agent: AgentListRow) => void;
  onRun: (agent: AgentListRow) => void;
}

export function AgentRecordCard({ agent, liveRuns, onOpen, onRun }: AgentRecordCardProps) {
  const runnable = agent.canRun && agent.state === 'active';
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
        <StatusBadge
          status={AGENT_STATE_STATUS[agent.state] ?? 'unknown'}
          label={AGENT_STATE_LABEL[agent.state]}
        />
      }
      fields={[
        { label: 'Framework', value: agent.framework },
        { label: 'Active runs', value: liveRuns === null ? '–' : String(liveRuns) },
        { label: 'Created', value: formatRelativeTime(agent.createdAt) },
      ]}
      footer={
        <Stack
          direction="horizontal"
          align="center"
          justify="between"
          gap="snug"
          wrap
          onClick={(e) => e.stopPropagation()}
        >
          <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
            {agent.identityMode === 'delegated' && (
              <Badge variant="default" size="sm">
                Delegated
              </Badge>
            )}
            {agent.declared && <ManagedInGitBadge repository={agent.repository} />}
          </Stack>
          <PermissionHint allowed={agent.canRun} action="start runs of this agent">
            <Button
              variant="outline"
              size="lg"
              disabled={!runnable}
              aria-label={`Start run for ${agent.name}`}
              onClick={() => onRun(agent)}
            >
              <Icon name="play" size="xs" label="" />
              Run
            </Button>
          </PermissionHint>
        </Stack>
      }
      onClick={() => onOpen(agent)}
      label={`Open ${agent.name}`}
    />
  );
}
