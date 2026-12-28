'use client';

/** @tier 3 — runs-scoped. One ticket as a line, and what opens under it: its links and its runs in order. */

import { useEffect, useState } from 'react';
import Link from 'next/link';
import { Badge, Button, Icon, List, ListItem, Stack, Text } from '@keelgate/hades';
import {
  AgentAvatar,
  RUN_AVATAR_STATE,
  RunStateIcon,
  useMinWidth,
  useIsWide,
  useNow,
  useTimeZone,
} from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import { waitWords } from '@keelgate/lib/run-wait';
import type {
  QueuedRun,
  RunLinkChainResponse,
  RunWithAttribution,
  Ticket,
} from '@keelgate/shared/api';
import { fmtDate, fmtUsd } from '@keelgate/utils';
import { fetchRead } from '../../../agents/_services/agents-api';
import { clockTime, stateWords } from '../../_lib/run-days';
import { objectWords, runsWords, stageWords, ticketTitle, whereWords } from '../_lib/ticket-words';
import { TicketTimePart } from './ticket-time';

/** The stage of a ticket. Nothing where the organization shows none, and "Not known" rather than an old one. */
function Stage({ ticket }: { ticket: Ticket }) {
  const now = useNow();
  if (ticket.stage) {
    const words = stageWords(ticket.stage, now);
    return (
      <Badge variant="secondary" size="sm" title={`Stage ${words}`}>
        {words}
      </Badge>
    );
  }
  return (
    <Text as="span" size="caption" color="subtle">
      {ticket.stage_unknown ? 'Stage not known' : 'No stage'}
    </Text>
  );
}

function ObjectLine({ object, stages }: { object: Ticket['objects'][number]; stages: boolean }) {
  const now = useNow();
  const kind = object.kind === 'issue' ? 'Issue' : 'Pull request';
  const name = `${kind} ${object.label}`;
  return (
    <Stack gap="tight" align="start" minWidth="none">
      {isSafeUrl(object.url) ? (
        <Badge asChild interactive variant="secondary" size="sm" shape="pill">
          <NewTabLink
            href={object.url}
            aria-label={`${name} (opens in a new tab)`}
            style={{ maxWidth: '100%', textDecoration: 'none' }}
          >
            <Text as="span" size="caption" truncate>
              {name}
            </Text>
            <Icon name="external-link" size="2xs" color="subtle" shrink />
          </NewTabLink>
        </Badge>
      ) : (
        <Text size="caption">{name}</Text>
      )}
      <Text size="caption" color="muted">
        {objectWords(object, stages, now)}
      </Text>
    </Stack>
  );
}

function RunLine({ run }: { run: RunWithAttribution }) {
  const now = useNow();
  const timeZone = useTimeZone();
  const wide = useIsWide();
  const started = (
    <Text as="span" size="caption" color="subtle" tabular>
      {`${fmtDate(run.created_at, timeZone)}, ${clockTime(run.created_at, timeZone)}`}
    </Text>
  );
  const agent = run.agent_name || run.agent_slug || `Run ${run.id.slice(0, 8)}`;
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none" paddingBlock="tight">
      <Stack aria-hidden shrink>
        <RunStateIcon state={run.state} />
      </Stack>
      <Stack
        direction="horizontal"
        align="baseline"
        gap="none"
        wrap
        grow
        minWidth="none"
        style={{ columnGap: 8 }}
      >
        <Text size="caption" weight="emphasis">
          <Link href={APP_ROUTES.agents.run(run.agent_slug ?? '', run.id)}>{agent}</Link>
        </Text>
        <Text as="span" size="caption" color="muted">
          {stateWords(
            { state: run.state, startedAt: run.started_at, completedAt: run.completed_at },
            now,
            (run.handed_to?.length ?? 0) > 0,
          )}
        </Text>
        {!wide && started}
      </Stack>
      {wide && started}
      <Text as="span" size="caption" tabular align="end" style={{ minWidth: 56 }}>
        {run.usage ? fmtUsd(run.usage.cost_usd) : ''}
      </Text>
    </Stack>
  );
}

/** The runs of an open ticket, read when it opens and again when the ticket changes. */
function Runs({ ticket }: { ticket: Ticket }) {
  const [read, setRead] = useState<{ runs: RunWithAttribution[] | null; error: boolean }>();
  // The run that says where the ticket is, its state and the cost change with every step of the ticket.
  const { id, state } = ticket.run;
  useEffect(() => {
    let current = true;
    void fetchRead<RunLinkChainResponse>(ApiRoute.runs.chain(id)).then(({ data }) => {
      if (current) setRead((known) => ({ runs: data?.runs ?? known?.runs ?? null, error: !data }));
    });
    return () => {
      current = false;
    };
  }, [id, state, ticket.runs, ticket.cost_usd]);

  if (!read)
    return (
      <Text size="caption" color="muted" role="status">
        Loading the runs…
      </Text>
    );
  const listed = read.runs ?? [];
  return (
    <Stack gap="tight" minWidth="none">
      {read.error && (
        <Text size="caption" color="status-error" role="alert">
          The runs could not be loaded.
        </Text>
      )}
      {listed.length > 0 && (
        <List ordered>
          {listed.map((run) => (
            <ListItem key={run.id}>
              <RunLine run={run} />
            </ListItem>
          ))}
        </List>
      )}
      {listed.length > 0 && listed.length < ticket.runs && (
        <Text
          size="caption"
          color="muted"
        >{`The first ${listed.length} of ${ticket.runs} runs.`}</Text>
      )}
      {ticket.others_hidden && (
        <Text size="caption" color="muted">
          The runs and the cost are those you may see. Others are hidden.
        </Text>
      )}
    </Stack>
  );
}

export function TicketRow({
  ticket,
  stages,
  wait,
  open,
  onToggle,
}: {
  ticket: Ticket;
  /** The organization shows stages. */
  stages: boolean;
  /** What the ticket's run waits for while it is queued, once it is known. */
  wait?: QueuedRun | undefined;
  open: boolean;
  onToggle: () => void;
}) {
  const wide = useIsWide();
  // One line a ticket, with where it is in a column of its own, where both columns have room.
  const columns = useMinWidth(1280);
  const now = useNow();
  const timeZone = useTimeZone();
  const { run } = ticket;
  const title = ticketTitle(ticket);
  const cost = (
    <Text as="span" size="supporting" tabular>
      {fmtUsd(ticket.cost_usd)}
    </Text>
  );
  const state = (
    <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
      <Stack aria-hidden shrink>
        <RunStateIcon state={run.state} />
      </Stack>
      <Text as="span" size="caption">
        {whereWords(ticket, now)}
      </Text>
    </Stack>
  );
  const runs = (
    <Text as="span" size="caption" color="subtle">
      {runsWords(ticket)}
    </Text>
  );
  const queued = run.state === 'pending' && wait && (
    <Text size="caption" color="muted">
      {waitWords(wait, (iso) => clockTime(iso, timeZone))}
    </Text>
  );
  const heading = (
    <Text size="supporting" weight="emphasis" truncate={wide} title={title}>
      {title}
    </Text>
  );
  return (
    <Stack gap="none" minWidth="none">
      {/* The whole line opens it under a mouse. The button does the same for the keyboard and a screen reader. */}
      <Stack
        direction="horizontal"
        align={wide ? 'center' : 'start'}
        gap="cozy"
        paddingBlock={columns ? 'snug' : 'cozy'}
        paddingInline="comfortable"
        minWidth="none"
        onClick={onToggle}
        style={{ cursor: 'pointer' }}
      >
        <AgentAvatar
          slug={run.agent.slug}
          size={columns ? 24 : 32}
          state={RUN_AVATAR_STATE[run.state]}
        />
        {columns ? (
          <>
            <Stack minWidth="none" style={{ flex: '1.4 1 0' }}>
              {heading}
            </Stack>
            <Stack gap="tight" minWidth="none" style={{ flex: '1 1 0' }}>
              <Stack
                direction="horizontal"
                align="center"
                gap="none"
                wrap
                style={{ columnGap: 12 }}
              >
                {state}
                {runs}
              </Stack>
              {queued}
            </Stack>
          </>
        ) : (
          <Stack gap="tight" grow minWidth="none">
            {heading}
            {wide ? (
              <Stack
                direction="horizontal"
                align="center"
                gap="none"
                wrap
                style={{ columnGap: 12 }}
              >
                {state}
                {runs}
              </Stack>
            ) : (
              <>
                {state}
                <Stack direction="horizontal" align="center" gap="snug" wrap>
                  {stages && <Stage ticket={ticket} />}
                  {cost}
                  {runs}
                </Stack>
              </>
            )}
            {queued}
          </Stack>
        )}
        {wide && stages && (
          <Stack align="start" shrink style={{ width: 160 }}>
            <Stage ticket={ticket} />
          </Stack>
        )}
        {wide && (
          <Stack align="end" shrink style={{ width: 72 }}>
            {cost}
          </Stack>
        )}
        <Button
          variant="ghost"
          size="icon-sm"
          aria-expanded={open}
          aria-label={`${open ? 'Close' : 'Open'} ${title}`}
          onClick={(event) => {
            event.stopPropagation();
            onToggle();
          }}
        >
          <Icon name={open ? 'chevron-up' : 'chevron-down'} size="sm" />
        </Button>
      </Stack>
      {open && (
        <Stack
          role="region"
          aria-label={title}
          gap="comfortable"
          minWidth="none"
          paddingInline="comfortable"
          style={{ paddingBottom: 16, ...(wide && { paddingLeft: columns ? 52 : 60 }) }}
        >
          <Stack gap="cozy" minWidth="none">
            {ticket.objects.map((o) => (
              <ObjectLine key={o.key} object={o} stages={stages} />
            ))}
          </Stack>
          <TicketTimePart ticket={ticket} />
          <Runs ticket={ticket} />
        </Stack>
      )}
    </Stack>
  );
}
