'use client';

/** @tier 3 — runs-scoped. What a run looks like on the Runs page: as a card in progress and as a row. */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Badge,
  Button,
  Card,
  Grid,
  Heading,
  Icon,
  List,
  ListItem,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  AboveRowLink,
  AgentAvatar,
  RUN_AVATAR_STATE,
  RowLink,
  RunSourceChips,
  RunStateIcon,
  StarterMark,
  useIsWide,
  useNow,
  useTimeZone,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { waitWords } from '@keelgate/lib/run-wait';
import type { QueuedRun } from '@keelgate/shared/api';
import { fmtDate, fmtTime } from '@keelgate/utils';
import { runTitle, type RunRow } from '../../agents/_types';
import type { TrailStep } from '../_lib/handoffs';
import { clockTime, groupByDay, stateWords, usedWords } from '../_lib/run-days';

/** A run row, marked fresh when it was created while the page was open, with the agents that went on with its work. */
export type Row = RunRow & { fresh: boolean; trail: TrailStep[]; wait?: QueuedRun | undefined };

/** Joins what is known about a run on one line. */
function Facts({ children, color = 'muted' }: { children: string; color?: 'muted' | 'subtle' }) {
  return (
    <Text as="span" size="caption" color={color} truncate title={children}>
      {children}
    </Text>
  );
}

/** The state's icon and words. The words name the state, so assistive technology skips the icon. */
function State({ run }: { run: Row }) {
  const now = useNow();
  const handedOn = run.trail.length > 0;
  return (
    <Stack direction="horizontal" align="center" gap="tight" shrink>
      <Stack aria-hidden shrink>
        <RunStateIcon state={run.state === 'idle' && handedOn ? 'completed' : run.state} />
      </Stack>
      <Text as="span" size="caption">
        {stateWords(run, now, handedOn)}
      </Text>
    </Stack>
  );
}

/** What a queued run waits for. Nothing for any other run, and until it is known. */
function Wait({ run }: { run: Row }) {
  const timeZone = useTimeZone();
  if (run.state !== 'pending' || !run.wait) return null;
  return (
    <Text size="caption" color="muted">
      {waitWords(run.wait, (iso) => clockTime(iso, timeZone))}
    </Text>
  );
}

/** How many agents of a trail show by name. The first ones fold, since the last one is at work. */
const TRAIL = 3;

/** The run's agent, then each agent that went on with its work, with a link to its run. */
function Agents({ run, query }: { run: Row; query: string }) {
  const own = <Facts>{run.agentTypeName}</Facts>;
  if (run.trail.length === 0) return own;
  const shown = run.trail.slice(-TRAIL);
  const folded = run.trail.slice(0, -TRAIL);
  const arrow = <Icon name="arrow-right" size="2xs" color="subtle" label="then" />;
  return (
    <AboveRowLink>
      <Stack direction="horizontal" align="center" gap="tight" wrap minWidth="none">
        {own}
        {folded.length > 0 && (
          <>
            {arrow}
            <Text
              as="span"
              size="caption"
              color="subtle"
              title={folded.map((s) => s.name).join(', ')}
            >
              {`${folded.length} more`}
            </Text>
          </>
        )}
        {shown.map((step) => (
          <Stack key={step.runId} direction="horizontal" align="center" gap="tight" minWidth="none">
            {arrow}
            <AgentAvatar
              slug={step.slug}
              size={16}
              state={RUN_AVATAR_STATE[step.working ? 'active' : 'completed']}
            />
            <Text as="span" size="caption" truncate>
              <Link
                href={APP_ROUTES.agents.run(step.slug, step.runId, query)}
                style={{ color: 'inherit', textDecoration: 'none' }}
              >
                {step.name}
              </Link>
            </Text>
          </Stack>
        ))}
      </Stack>
    </AboveRowLink>
  );
}

function Title({ run, query, lines }: { run: Row; query: string; lines: 1 | 2 }) {
  const title = runTitle(run);
  return (
    <RowLink
      href={APP_ROUTES.agents.run(run.agentTypeSlug, run.id, query)}
      weight={title.known ? 'emphasis' : 'regular'}
      color={title.known ? 'foreground' : 'subtle'}
      lines={lines}
    >
      {title.text}
    </RowLink>
  );
}

function OpenRunCard({ run, query }: { run: Row; query: string }) {
  const wide = useIsWide();
  return (
    <Card style={{ position: 'relative' }}>
      <Stack
        direction="horizontal"
        align="center"
        gap="cozy"
        paddingBlock="cozy"
        paddingInline="comfortable"
        height="full"
        minWidth="none"
      >
        <AgentAvatar slug={run.agentTypeSlug} size={32} state={RUN_AVATAR_STATE[run.state]} />
        <Stack gap="tight" grow minWidth="none">
          <Title run={run} query={query} lines={wide ? 1 : 2} />
          <Stack direction="horizontal" align="center" gap="cozy" wrap minWidth="none">
            <State run={run} />
            <Agents run={run} query={query} />
          </Stack>
          <Wait run={run} />
        </Stack>
        <Stack shrink>
          <AboveRowLink>
            <RunSourceChips sources={run.sources} max={1} />
            <StarterMark row={run} />
          </AboveRowLink>
        </Stack>
      </Stack>
    </Card>
  );
}

/** How many cards show before the rest wait behind a button. On a phone they stand on each other. */
const CARDS = { wide: 6, narrow: 2 } as const;

/** The runs that wait or run, as cards. Nothing when there are none. */
export function OpenRuns({
  runs,
  query,
  expanded,
  onExpand,
}: {
  runs: Row[];
  query: string;
  expanded: boolean;
  onExpand: () => void;
}) {
  const wide = useIsWide();
  if (runs.length === 0) return null;
  const hidden = expanded ? 0 : Math.max(0, runs.length - (wide ? CARDS.wide : CARDS.narrow));
  return (
    <Stack gap="snug" role="region" aria-label="In progress">
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        <Stack direction="horizontal" align="baseline" gap="snug">
          <Heading variant="label" level={2}>
            In progress
          </Heading>
          <Text as="span" size="caption" color="subtle" tabular>
            {runs.length}
          </Text>
        </Stack>
        {hidden > 0 && (
          <Button size="xs" variant="ghost" onClick={onExpand}>
            {`Show ${hidden} more`}
          </Button>
        )}
      </Stack>
      <Grid cols={{ base: 1, lg: 2 }} gap="snug">
        {runs.slice(0, runs.length - hidden).map((run) => (
          <OpenRunCard key={run.id} run={run} query={query} />
        ))}
      </Grid>
    </Stack>
  );
}

function CreatedAt({ run }: { run: Row }) {
  const timeZone = useTimeZone();
  return (
    <Text
      as="span"
      size="caption"
      color="subtle"
      tabular
      title={`${fmtDate(run.createdAt, timeZone)}, ${fmtTime(run.createdAt, timeZone)}`}
    >
      {clockTime(run.createdAt, timeZone)}
    </Text>
  );
}

function TimelineRow({ run, query }: { run: Row; query: string }) {
  const wide = useIsWide();
  const used = usedWords(run).join(', ');
  const trailed = run.trail.length > 0;
  const about = (
    <AboveRowLink>
      <RunSourceChips sources={run.sources} max={1} />
      <StarterMark row={run} />
    </AboveRowLink>
  );
  return (
    <Stack
      direction="horizontal"
      align={wide ? 'center' : 'start'}
      gap="cozy"
      position="relative"
      paddingBlock="cozy"
      paddingInline="comfortable"
      minWidth="none"
    >
      <AgentAvatar slug={run.agentTypeSlug} size={32} state={RUN_AVATAR_STATE[run.state]} />
      <Stack gap="tight" grow minWidth="none">
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Stack minWidth="none">
            <Title run={run} query={query} lines={wide ? 1 : 2} />
          </Stack>
          {run.fresh && (
            <Badge variant="default" size="sm">
              New
            </Badge>
          )}
        </Stack>
        {wide ? (
          <>
            {trailed && <Agents run={run} query={query} />}
            <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
              {!trailed && <Facts>{run.agentTypeName}</Facts>}
              <State run={run} />
              {used !== '' && <Facts color="subtle">{used}</Facts>}
            </Stack>
          </>
        ) : (
          <>
            <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
              <State run={run} />
              {about}
            </Stack>
            {trailed ? (
              <Agents run={run} query={query} />
            ) : (
              <Facts>{[run.agentTypeName, used].filter(Boolean).join(', ')}</Facts>
            )}
          </>
        )}
        <Wait run={run} />
      </Stack>
      {wide && <Stack shrink>{about}</Stack>}
      <Stack shrink align="end" style={{ minWidth: 40 }}>
        <CreatedAt run={run} />
      </Stack>
    </Stack>
  );
}

/** Runs newest first, each day with its heading and its own card of rows. */
export function Timeline({ runs, query }: { runs: Row[]; query: string }): ReactNode {
  const now = useNow();
  const timeZone = useTimeZone();
  return groupByDay(runs, now, timeZone).map((day) => (
    <Stack key={day.key} gap="snug" role="region" aria-label={day.label} minWidth="none">
      <Heading variant="label" level={2}>
        {day.label}
      </Heading>
      <Card>
        <List separator>
          {day.runs.map((run) => (
            <ListItem key={run.id}>
              <TimelineRow run={run} query={query} />
            </ListItem>
          ))}
        </List>
      </Card>
    </Stack>
  ));
}
