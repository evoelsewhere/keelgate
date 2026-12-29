'use client';

/**
 * @tier 3 — runs-scoped. The page of tickets: each issue and pull request with runs the viewer may read, where it is and
 * whom it waits for. It only shows; the labels on GitHub stay the state.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  EmptyState,
  Heading,
  Icon,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { PageHeader, useRunQueue } from '@keelgate/components';
import { useTickets } from '../_hooks/use-tickets';
import { GROUPS } from '../_lib/ticket-words';
import { StagesButton } from './stages-dialog';
import { TicketRow } from './ticket-row';

function Loading() {
  return (
    <Stack gap="none" role="status" aria-label="Loading tickets" aria-busy="true">
      {Array.from({ length: 6 }, (_, i) => (
        <Stack key={i} justify="center" style={{ height: 60 }}>
          <Skeleton shape="block" width="full" size="md" />
        </Stack>
      ))}
    </Stack>
  );
}

function TryAgain({ onClick }: { onClick: () => void }) {
  return (
    <Button size="xs" variant="secondary" onClick={onClick}>
      <Icon name="refresh-cw" size="2xs" />
      Try again
    </Button>
  );
}

export function TicketsPage() {
  const { page, error, loading, reload, ...pager } = useTickets();
  const [open, setOpen] = useState<string | null>(null);
  const tickets = page?.tickets ?? [];
  const { queue } = useRunQueue(
    tickets.flatMap(({ run }) => (run.state === 'pending' ? [run.id] : [])),
  );
  const stages = !!page?.stage_prefix;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Tickets"
        description="Issues and pull requests your agents worked on. Those that wait for a person come first."
        actions={
          page && (
            <StagesButton
              key={page.stage_prefix}
              prefix={page.stage_prefix}
              declared={page.stage_prefix_declared}
              onSaved={reload}
            />
          )
        }
      />
      {loading && <Loading />}
      {error !== null && page === null && (
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Tickets did not load"
            description={error}
            action={<TryAgain onClick={reload} />}
          />
        </Stack>
      )}
      {error !== null && page !== null && (
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Stack grow>
            <Text size="caption" color="status-error">
              {`This may be out of date. ${error}`}
            </Text>
          </Stack>
          <TryAgain onClick={reload} />
        </Alert>
      )}
      {page !== null && tickets.length === 0 && (
        <EmptyState
          icon="circle-dot"
          title={pager.hasPrevious ? 'No more tickets' : 'No tickets yet'}
          description="An issue or a pull request shows here once a trigger started a run for it."
        />
      )}
      {GROUPS.map(({ group, label }) => {
        const mine = tickets.filter((t) => t.group === group);
        if (mine.length === 0) return null;
        return (
          <Stack key={group} gap="snug" role="region" aria-label={label} minWidth="none">
            <Heading variant="label" level={2}>
              {label}
            </Heading>
            <Card>
              <List separator>
                {mine.map((t) => (
                  <ListItem key={t.id}>
                    <TicketRow
                      ticket={t}
                      stages={stages}
                      wait={queue.get(t.run.id)}
                      open={open === t.id}
                      onToggle={() => setOpen((id) => (id === t.id ? null : t.id))}
                    />
                  </ListItem>
                ))}
              </List>
            </Card>
          </Stack>
        );
      })}
      {(pager.hasPrevious || pager.hasNext) && (
        <Stack direction="horizontal" align="center" gap="tight" justify="end">
          <Button
            variant="outline"
            size="sm"
            onClick={pager.previous}
            disabled={!pager.hasPrevious}
          >
            Previous
          </Button>
          <Button variant="outline" size="sm" onClick={pager.next} disabled={!pager.hasNext}>
            Next
          </Button>
        </Stack>
      )}
    </Stack>
  );
}
