'use client';

/** @tier 3: runs-scoped. Where the time of an open ticket went: one bar with its values, its agents, and what stands out. */

import { useEffect, useState } from 'react';
import { Button, Icon, List, ListItem, Skeleton, Stack, Text } from '@keelgate/hades';
import { useNow } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { Ticket, TicketTime } from '@keelgate/shared/api';
import { fetchRead } from '../../../agents/_services/agents-api';
import {
  agentTimeWords,
  countedWords,
  flagWords,
  shareWords,
  timeParts,
  timeWords,
  wallWords,
} from '../_lib/ticket-time-words';

const MINUTE = 60_000;

/** The bar repeats the values under it, so a screen reader passes it over. */
function Bar({ time }: { time: TicketTime }) {
  return (
    <Stack
      aria-hidden
      direction="horizontal"
      gap="none"
      style={{ height: 12, gap: 2, borderRadius: 4, overflow: 'hidden' }}
    >
      {timeParts(time).map((p) => (
        <Stack
          key={p.key}
          data-part={p.key}
          style={{ flex: `${p.ms} 1 0`, minWidth: 2, background: p.color }}
        />
      ))}
    </Stack>
  );
}

function Values({ time }: { time: TicketTime }) {
  return (
    <Stack style={{ maxWidth: '28rem' }}>
      <List gap="tight">
        {timeParts(time).map((p) => (
          <ListItem key={p.key}>
            <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
              <Stack
                aria-hidden
                shrink
                style={{
                  width: 8,
                  height: 8,
                  borderRadius: 2,
                  background: p.color,
                  boxShadow: 'inset 0 0 0 1px var(--color-border)',
                }}
              />
              <Stack grow minWidth="none">
                <Text as="span" size="caption">
                  {p.label}
                </Text>
              </Stack>
              <Text as="span" size="caption" tabular>
                {timeWords(p.ms)}
              </Text>
              <Stack align="end" shrink style={{ minWidth: 64 }}>
                <Text as="span" size="caption" color="muted" tabular>
                  {shareWords(p.ms, time.wall_ms)}
                </Text>
              </Stack>
            </Stack>
          </ListItem>
        ))}
      </List>
    </Stack>
  );
}

function Figures({ time }: { time: TicketTime }) {
  const counted = countedWords(time);
  const flags = time.flags.map((f) => flagWords(f, time)).filter(Boolean);
  return (
    <Stack gap="cozy" minWidth="none">
      <Text size="caption" color="muted">
        {wallWords(time)}
      </Text>
      <Bar time={time} />
      <Values time={time} />
      <List gap="tight">
        {time.agents.map((a) => (
          <ListItem key={a.agent.id}>
            <Stack
              direction="horizontal"
              align="baseline"
              gap="none"
              wrap
              minWidth="none"
              style={{ columnGap: 8 }}
            >
              <Text as="span" size="caption" weight="emphasis">
                {a.agent.name}
              </Text>
              <Text as="span" size="caption" color="muted" tabular>
                {agentTimeWords(a)}
              </Text>
            </Stack>
          </ListItem>
        ))}
      </List>
      {flags.length > 0 && (
        <List gap="tight">
          {flags.map((words) => (
            <ListItem key={words}>
              <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
                <Stack aria-hidden shrink>
                  <Icon name="info" size="2xs" color="muted" />
                </Stack>
                <Text size="caption">{words}</Text>
              </Stack>
            </ListItem>
          ))}
        </List>
      )}
      {counted && (
        <Text size="caption" color="muted">
          {counted}
        </Text>
      )}
    </Stack>
  );
}

function Loading() {
  return (
    <Stack gap="cozy" role="status" aria-label="Loading where the time went" aria-busy="true">
      <Skeleton width="half" size="xs" />
      <Skeleton shape="block" size="xs" />
      <Skeleton width="half" size="xs" />
      <Skeleton width="half" size="xs" />
    </Stack>
  );
}

/** Read when the ticket opens, when it changes, and each minute while it waits or is at work. */
export function TicketTimePart({ ticket }: { ticket: Ticket }) {
  const [read, setRead] = useState<{ time: TicketTime | null; error: boolean }>();
  const [tries, setTries] = useState(0);
  const now = useNow();
  const minute = ticket.group !== 'resting' ? Math.floor(now / MINUTE) : 0;
  const { id, state } = ticket.run;
  useEffect(() => {
    let current = true;
    void fetchRead<{ data: TicketTime }>(ApiRoute.runs.ticketTime(ticket.id)).then(({ data }) => {
      if (!current) return;
      setRead((known) => ({ time: data?.data ?? known?.time ?? null, error: !data?.data }));
    });
    return () => {
      current = false;
    };
  }, [ticket.id, id, state, ticket.runs, minute, tries]);

  return (
    <Stack gap="snug" minWidth="none" role="group" aria-label="Where the time went">
      <Text size="supporting" weight="emphasis">
        Where the time went
      </Text>
      {!read && <Loading />}
      {read?.error && (
        <Stack direction="horizontal" align="center" gap="snug" wrap role="alert">
          <Text size="caption" color="status-error">
            {read.time
              ? 'This may be out of date. The time could not be loaded again.'
              : 'The time could not be loaded.'}
          </Text>
          <Button size="xs" variant="secondary" onClick={() => setTries((n) => n + 1)}>
            <Icon name="refresh-cw" size="2xs" />
            Try again
          </Button>
        </Stack>
      )}
      {read?.time && <Figures time={read.time} />}
    </Stack>
  );
}
