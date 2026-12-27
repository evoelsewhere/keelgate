'use client';

/**
 * @tier 3 — agents-scoped. What a row of the agents list can do: start a run of the agent, and a
 * menu with the rest.
 */

import Link from 'next/link';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
} from '@keelgate/hades';
import { PermissionHint } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentListRow } from '../_types';

/** A run starts only for a person who may start it, of an agent that is healthy. */
export const canStartRun = (agent: AgentListRow) => agent.canRun && agent.state === 'active';

/** An agent moves here for a person who may change it. One of a repository moves there. */
export const canMove = (agent: Pick<AgentListRow, 'canEdit' | 'declared' | 'state'>) =>
  agent.canEdit && !agent.declared && agent.state === 'active';

/** Why the start control is off for an agent that is not healthy; a missing permission has its own hint. */
const notHealthy = (agent: AgentListRow) =>
  agent.state === 'provisioning'
    ? 'This agent is still being provisioned'
    : 'This agent is being deleted';

/**
 * The control that starts a run of `agent`: an icon in a tight place, a labelled outline button
 * elsewhere. Disabled, it says why.
 */
export function StartRunButton({
  agent,
  onRun,
  icon = false,
}: {
  agent: AgentListRow;
  onRun: (agent: AgentListRow) => void;
  icon?: boolean;
}) {
  const enabled = canStartRun(agent);
  return (
    <PermissionHint allowed={agent.canRun} action="start runs of this agent">
      <Button
        variant={icon ? 'ghost' : 'outline'}
        size={icon ? 'icon-sm' : 'sm'}
        disabled={!enabled}
        aria-label={`Start run for ${agent.name}`}
        {...(agent.canRun && { title: enabled ? 'Start run' : notHealthy(agent) })}
        onClick={() => onRun(agent)}
      >
        <Icon name="play" size={icon ? '2xs' : 'xs'} label="" />
        {!icon && 'Run'}
      </Button>
    </PermissionHint>
  );
}

/** The actions cell of the agents table. */
export function AgentRowActions({
  agent,
  onRun,
  onMove,
}: {
  agent: AgentListRow;
  onRun: (agent: AgentListRow) => void;
  /** Left out where the person cannot move it. */
  onMove?: ((agent: AgentListRow) => void) | undefined;
}) {
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack direction="horizontal" gap="tight" onClick={(e) => e.stopPropagation()}>
      <StartRunButton agent={agent} onRun={onRun} icon />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${agent.name}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem asChild>
            <Link href={APP_ROUTES.agents.detail(agent.slug)}>Open</Link>
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!canStartRun(agent)} onSelect={() => onRun(agent)}>
            Start run
          </DropdownMenuItem>
          {onMove && (
            <DropdownMenuItem onSelect={() => onMove(agent)}>Move to a factory</DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}
