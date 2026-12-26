'use client';

/** @tier 3: factories-scoped. The tickets of a factory and where each is: a table, or rows where that has no room. */

import Link from 'next/link';
import {
  Button,
  Card,
  Icon,
  List,
  ListItem,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRoot,
  TableRow,
  Text,
} from '@keelgate/hades';
import { useFitsTable, useNow } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import type { FactoryTicket } from '@keelgate/shared/api';
import { fmtUsd } from '@keelgate/utils';
import type { FlowModel } from '../../_lib/flow-model';
import { placeWords, ticketName } from '../../_lib/factory-words';

/** Leads to the issue or the pull request, when there is one. */
function Ref({ ticket }: { ticket: FactoryTicket }) {
  const object = ticket.objects[0];
  if (!object) return null;
  const name = ticketName(ticket);
  return (
    <Text as="span" size="supporting" color="accent" style={{ whiteSpace: 'nowrap' }}>
      {isSafeUrl(object.url) ? (
        <NewTabLink href={object.url} aria-label={`${object.label} (opens in a new tab)`}>
          {name}
        </NewTabLink>
      ) : (
        name
      )}
    </Text>
  );
}

/** Leads to the run that says where the ticket is. */
function Title({ ticket }: { ticket: FactoryTicket }) {
  const title = ticket.title || ticket.objects[0]?.label || `Work of ${ticket.run.agent.name}`;
  return (
    <Link href={APP_ROUTES.agents.run(ticket.run.agent.slug, ticket.run.id)} title={title}>
      {title}
    </Link>
  );
}

function Place({ ticket, model }: { ticket: FactoryTicket; model: FlowModel }) {
  const words = placeWords(ticket, model, useNow());
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      {ticket.group !== 'resting' && (
        <Stack
          aria-hidden
          shrink
          style={{
            width: 7,
            height: 7,
            borderRadius: 4,
            background: words.waits ? 'var(--color-status-degraded)' : 'var(--color-accent)',
          }}
        />
      )}
      <Text
        as="span"
        size="supporting"
        color={
          words.waits ? 'status-degraded' : ticket.group === 'resting' ? 'muted' : 'foreground'
        }
      >
        {words.text}
      </Text>
    </Stack>
  );
}

function Since({ ticket, model }: { ticket: FactoryTicket; model: FlowModel }) {
  return <>{placeWords(ticket, model, useNow()).since}</>;
}

export interface TicketListProps {
  model: FlowModel;
  tickets: FactoryTicket[];
  /** Shows the way of a ticket in the diagram. */
  onFollow: (id: string) => void;
}

export function TicketList({ model, tickets, onFollow }: TicketListProps) {
  const table = useFitsTable();
  const hidden = tickets.some((t) => t.others_hidden);
  const follow = (t: FactoryTicket) => (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={`Follow ${ticketName(t)} in the diagram`}
      title="Follow in the diagram"
      onClick={() => onFollow(t.id)}
    >
      <Icon name="route" size="sm" color="subtle" />
    </Button>
  );
  return (
    <Stack gap="snug">
      <Card>
        {table ? (
          <TableRoot>
            <Table style={{ tableLayout: 'fixed', minWidth: 680 }}>
              <TableHeader>
                <TableRow>
                  <TableHead style={{ width: 100 }}>Ticket</TableHead>
                  <TableHead aria-label="Title" />
                  <TableHead style={{ width: 230 }}>Is at</TableHead>
                  <TableHead style={{ width: 96 }}>Since</TableHead>
                  <TableHead style={{ width: 84 }}>Cost</TableHead>
                  <TableHead style={{ width: 52 }} aria-label="Follow" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {tickets.map((t) => (
                  <TableRow key={t.id}>
                    <TableCell>
                      <Ref ticket={t} />
                    </TableCell>
                    <TableCell>
                      <Text size="supporting" truncate>
                        <Title ticket={t} />
                      </Text>
                    </TableCell>
                    <TableCell>
                      <Place ticket={t} model={model} />
                    </TableCell>
                    <TableCell>
                      <Text as="span" size="supporting" color="muted" tabular>
                        <Since ticket={t} model={model} />
                      </Text>
                    </TableCell>
                    <TableCell>
                      <Text as="span" size="supporting" tabular>
                        {fmtUsd(t.cost_usd)}
                      </Text>
                    </TableCell>
                    <TableCell>{follow(t)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableRoot>
        ) : (
          <List separator gap="none" aria-label="Tickets">
            {tickets.map((t) => (
              <ListItem key={t.id}>
                <Stack
                  direction="horizontal"
                  align="start"
                  gap="snug"
                  paddingInline="comfortable"
                  paddingBlock="cozy"
                >
                  <Stack gap="tight" grow minWidth="none">
                    <Text size="supporting" weight="emphasis">
                      <Title ticket={t} />
                    </Text>
                    <Place ticket={t} model={model} />
                    <Stack direction="horizontal" align="center" gap="cozy" wrap>
                      <Ref ticket={t} />
                      <Text as="span" size="caption" color="muted" tabular>
                        <Since ticket={t} model={model} />
                      </Text>
                      <Text as="span" size="caption" color="muted" tabular>
                        {fmtUsd(t.cost_usd)}
                      </Text>
                    </Stack>
                  </Stack>
                  {follow(t)}
                </Stack>
              </ListItem>
            ))}
          </List>
        )}
      </Card>
      {hidden && (
        <Text size="caption" color="subtle">
          Places and costs come from the runs you may see. Some tickets have others, which are
          hidden.
        </Text>
      )}
    </Stack>
  );
}
