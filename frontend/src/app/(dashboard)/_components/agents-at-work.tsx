'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The runs at work, listed under Runs in the sidebar, and as
 * avatars alone in the icon rail.
 */

import Link from 'next/link';
import {
  NavItem,
  Stack,
  StatusDot,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import { AgentAvatar, RUN_AVATAR_STATE, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { runTitle, shortElapsed } from '../agents/_types';
import { isWaiting, useLiveWork } from './live-work';

/** With two, every place still fits a laptop screen; the count on Runs says that there are more. */
const ROWS = 2;

/**
 * The runs to list: those that wait for a person first. While others are at work one row stays
 * theirs, so runs that wait for days do not hide what happens now.
 */
export function pickRuns(runs: readonly RunWithAttribution[], rows = ROWS): RunWithAttribution[] {
  const waiting = runs.filter(isWaiting);
  const working = runs.filter((run) => !isWaiting(run));
  const first = waiting.slice(0, Math.max(rows - Math.min(working.length, 1), 0));
  return [...first, ...working.slice(0, rows - first.length)];
}

function describe(run: RunWithAttribution, now: number) {
  const slug = run.agent_slug ?? run.agent_type_id;
  const agent = run.agent_name ?? slug;
  const waiting = isWaiting(run);
  // A run that waits has done so since it last changed.
  const since = waiting ? run.updated_at : run.started_at;
  return {
    slug,
    agent,
    waiting,
    title: runTitle({ summary: run.summary ?? null, state: run.state }).text,
    elapsed: since ? shortElapsed(now - Date.parse(since)) : null,
    href: APP_ROUTES.agents.run(slug, run.id),
  };
}

function WorkRow({ run, onNavigate }: { run: RunWithAttribution; onNavigate?: () => void }) {
  const { slug, agent, waiting, title, elapsed, href } = describe(run, useNow());
  return (
    <NavItem
      icon={<AgentAvatar slug={slug} size={20} state={RUN_AVATAR_STATE[run.state]} />}
      asChild
    >
      <Link href={href} prefetch={false} onClick={onNavigate} title={`${title}, ${agent}`}>
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Stack gap="tight" grow minWidth="none">
            <Text as="span" size="caption" weight="emphasis" truncate>
              {title}
            </Text>
            <Text as="span" size="micro" color="subtle" truncate>
              {waiting ? 'Waits for you' : agent}
            </Text>
          </Stack>
          {waiting && <StatusDot status="degraded" size="sm" />}
          {elapsed && (
            <Text as="span" size="micro" color="subtle" tabular>
              {elapsed}
            </Text>
          )}
        </Stack>
      </Link>
    </NavItem>
  );
}

function WorkMark({ run, onNavigate }: { run: RunWithAttribution; onNavigate?: () => void }) {
  const { slug, agent, waiting, title, elapsed, href } = describe(run, useNow());
  const said = [title, waiting ? `${agent} waits for you` : agent, elapsed].filter(Boolean);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Stack>
          <NavItem
            collapsed
            icon={<AgentAvatar slug={slug} size={20} state={RUN_AVATAR_STATE[run.state]} />}
            {...(waiting && { badge: '1', badgeLabel: 'Waits for you' })}
            asChild
          >
            <Link href={href} prefetch={false} onClick={onNavigate}>
              {`${title}, ${agent}`}
            </Link>
          </NavItem>
        </Stack>
      </TooltipTrigger>
      <TooltipContent side="right">{said.join(', ')}</TooltipContent>
    </Tooltip>
  );
}

/** How many runs are at work or wait, when the rows do not show them all. */
export function useOpenRunCount(): number | null {
  const { runs, counts } = useLiveWork();
  const open = counts ? counts.running + counts.waiting : (runs?.length ?? 0);
  return open > ROWS ? open : null;
}

export function AgentsAtWork({ rail, onNavigate }: { rail: boolean; onNavigate?: () => void }) {
  const { runs } = useLiveWork();
  if (runs === null) return null;
  if (runs.length === 0) {
    return rail ? null : (
      // In line with the labels of the places above and below.
      <Stack paddingBlock="tight" style={{ paddingInlineStart: 38 }}>
        <Text size="micro" color="subtle">
          No agent is working
        </Text>
      </Stack>
    );
  }

  const shown = pickRuns(runs);
  const Row = rail ? WorkMark : WorkRow;
  return (
    <Stack gap="none" role="group" aria-label="Agents at work">
      {shown.map((run) => (
        <Row key={run.id} run={run} onNavigate={onNavigate} />
      ))}
    </Stack>
  );
}
