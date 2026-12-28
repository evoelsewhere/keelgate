'use client';

/**
 * @tier 3 — events-scoped. One event in full: a sentence that says what happened, the values an
 * update changed, the facts with their links, and the raw event on request.
 */

import Link from 'next/link';
import {
  Anchor,
  Button,
  CodeBlock,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  CopyButton,
  FactList,
  type Fact,
  Icon,
  ModalColumns,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { LocalTime, TimeAgo, useIsWide } from '@keelgate/components';
import { fmtDate, fmtTime } from '@keelgate/utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import {
  deliveryIdOf,
  eventPeople,
  eventSummary,
  eventTone,
  formatUtc,
  principalName,
  resourceOf,
  shortId,
  traceHref,
  traceIdOf,
  triggerIdsOf,
  withoutOutsideIds,
} from '../_types';
import type { KeelgateEvent, SeenPrincipal } from '../_types';
import { usePersonNames } from '../_hooks/use-person-names';
import { eventSentence, fieldName, fieldWords } from '../_lib/event-words';
import { EventPrincipalBadge } from './event-parts';

/** A trigger's name from the principals the feed has seen, or its short id. */
export function triggerName(
  id: string,
  principals: SeenPrincipal[],
  event?: KeelgateEvent,
): string {
  const own = event?.data.entity.name;
  if (event?.subject === `triggers/${id}` && typeof own === 'string' && own !== '') return own;
  const subject = `trigger:${id}`;
  const name = principals.find((p) => p.subject === subject)?.name;
  // A trigger token with no display name records its subject as the name.
  return name !== undefined && name !== subject ? name : shortId(id);
}

const WRAP = { overflowWrap: 'anywhere' } as const;

// The time keeps its AM or PM beside it when the line wraps.
const dateAndTime = (iso: string, timeZone: string) =>
  `${fmtDate(iso, timeZone)}, ${fmtTime(iso, timeZone).replace(' ', '\u00a0')}`;

function InternalLink({ href, children }: { href: string; children: string }) {
  return (
    <Anchor asChild size="md">
      <Link href={href}>
        <Text as="span" size="supporting">
          {children}
        </Text>
      </Link>
    </Anchor>
  );
}

/** A changed field's new value: its words, or a line for each item of a list. */
function Value({ words }: { words: string | string[] }) {
  return (
    <Stack gap="tight" minWidth="none">
      {(Array.isArray(words) ? words : [words]).map((line) => (
        <Text key={line} size="supporting" mono={Array.isArray(words)} style={WRAP}>
          {line}
        </Text>
      ))}
    </Stack>
  );
}

/** Another event in the chain: a loaded one opens in place, an unloaded one shows its id. */
function ChainLink({
  event,
  id,
  onOpenEvent,
}: {
  event: KeelgateEvent | undefined;
  id: string;
  onOpenEvent: (id: string) => void;
}) {
  if (event === undefined) {
    return (
      <Text size="caption" mono color="muted" style={WRAP}>
        {id}
      </Text>
    );
  }
  return (
    <Stack align="start" minWidth="none">
      <Button size="xs" variant="ghost" onClick={() => onOpenEvent(id)}>
        <StatusDot status={eventTone(event.type)} size="sm" />
        <Text as="span" size="caption" truncate>
          {eventSummary(event)}
        </Text>
      </Button>
    </Stack>
  );
}

export interface EventDetailProps {
  event: KeelgateEvent;
  /** The principals the feed has seen, for trigger and delegator names. */
  principals: SeenPrincipal[];
  /** The deployment's trace URL template; empty when tracing has no UI. */
  traceUrlTemplate: string;
  /** The loaded event that caused this one. */
  cause?: KeelgateEvent;
  /** The loaded events this one caused. */
  effects: KeelgateEvent[];
  onOpenEvent: (id: string) => void;
}

export function EventDetail({
  event: received,
  principals,
  traceUrlTemplate,
  cause,
  effects,
  onOpenEvent,
}: EventDetailProps) {
  // Outside user ids are never shown, in the facts or in the JSON.
  const event = withoutOutsideIds(received);
  const people = eventPeople(event);
  const names = usePersonNames(people.map((p) => p.userId));
  const delegator =
    event.keelgatedelegator === undefined
      ? undefined
      : (principals.find((p) => p.subject === event.keelgatedelegator)?.name ??
        event.keelgatedelegator);
  const triggerIds = triggerIdsOf(event);
  const deliveryId = deliveryIdOf(event);
  const traceId = traceIdOf(event.traceparent);
  const trace = traceId === null ? null : traceHref(traceUrlTemplate, traceId);
  const resource = resourceOf(event);
  const wide = useIsWide();
  // A field whose new value the event does not carry has nothing to show.
  const changed = (event.data.changed ?? []).filter((f) => event.data.entity[f] !== undefined);
  const raw = JSON.stringify(event, null, 2);

  const happened: Fact[] = [
    {
      label: 'Time',
      value: (
        <Stack gap="snug">
          <Text size="supporting">
            <LocalTime at={event.time} format={dateAndTime} />
          </Text>
          <Text size="caption" color="muted">
            {formatUtc(event.time)}
          </Text>
        </Stack>
      ),
    },
    {
      label: 'By',
      value: (
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text size="supporting" title={event.keelgateprincipal} style={WRAP}>
            {principalName(event)}
          </Text>
          <EventPrincipalBadge type={event.keelgateprincipaltype} />
        </Stack>
      ),
    },
    ...(delegator === undefined ? [] : [{ label: 'On behalf of', value: delegator }]),
    ...people.map((p) => ({ label: p.label, value: names.get(p.userId) ?? p.userId })),
    {
      label: 'Resource',
      value: (
        // An account link's subject ends in the outside user id, which is not shown.
        <Text
          size="supporting"
          style={WRAP}
          title={resource.kind === 'Account link' ? resource.label : event.subject}
        >
          {resource.kind} {resource.label}
        </Text>
      ),
    },
    ...(event.keelgateagent === undefined
      ? []
      : [
          {
            label: 'Agent',
            value: (
              <InternalLink href={APP_ROUTES.agents.detail(event.keelgateagent)}>
                {event.keelgateagent}
              </InternalLink>
            ),
          },
        ]),
    ...(event.keelgaterun === undefined || event.keelgateagent === undefined
      ? []
      : [
          {
            label: 'Run',
            value: (
              <InternalLink href={APP_ROUTES.agents.run(event.keelgateagent, event.keelgaterun)}>
                {shortId(event.keelgaterun)}
              </InternalLink>
            ),
          },
        ]),
    ...(triggerIds.length === 0
      ? []
      : [
          {
            label: triggerIds.length === 1 ? 'Trigger' : 'Triggers',
            value: (
              <Stack gap="tight" align="start">
                {triggerIds.map((id) => (
                  <InternalLink key={id} href={APP_ROUTES.trigger(id)}>
                    {triggerName(id, principals, event)}
                  </InternalLink>
                ))}
              </Stack>
            ),
          },
        ]),
    ...(deliveryId === undefined
      ? []
      : [
          {
            label: 'Delivery',
            value: (
              <InternalLink href={APP_ROUTES.triggerDelivery(deliveryId)}>
                {shortId(deliveryId)}
              </InternalLink>
            ),
          },
        ]),
  ];
  // Where the event stands in its chain, and what names it.
  const record: Fact[] = [
    ...(event.keelgatecausedby === undefined
      ? []
      : [
          {
            label: 'Caused by',
            value: (
              <ChainLink event={cause} id={event.keelgatecausedby} onOpenEvent={onOpenEvent} />
            ),
          },
        ]),
    ...(effects.length === 0
      ? []
      : [
          {
            label: 'Caused',
            value: (
              <Stack gap="tight">
                {effects.map((e) => (
                  <ChainLink key={e.id} event={e} id={e.id} onOpenEvent={onOpenEvent} />
                ))}
              </Stack>
            ),
          },
        ]),
    ...(traceId === null
      ? []
      : [
          {
            label: 'Trace',
            value:
              trace === null ? (
                traceId.slice(0, 12)
              ) : (
                <Stack direction="horizontal" align="center" gap="tight">
                  <Anchor size="md" href={trace} target="_blank" rel="noopener noreferrer">
                    <Text as="span" size="supporting" mono>
                      {traceId.slice(0, 12)}
                    </Text>
                  </Anchor>
                  <Icon name="external-link" size="2xs" color="muted" label="" />
                </Stack>
              ),
            mono: true,
          },
        ]),
    { label: 'Source', value: event.source, mono: true },
    { label: 'Type', value: event.type, mono: true, copy: event.type },
    { label: 'Event ID', value: event.id, mono: true, copy: event.id },
  ];

  return (
    <Stack gap="relaxed" minWidth="none">
      <Text size="supporting" style={{ ...WRAP, lineHeight: 1.6 }}>
        {eventSentence(event)}, <TimeAgo at={event.time} />
      </Text>

      {changed.length > 0 && (
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
            <SectionLabel>What changed</SectionLabel>
            {event.data.entity_version !== undefined && (
              <Text size="caption" color="subtle">
                Version {event.data.entity_version}, values after the change
              </Text>
            )}
          </Stack>
          <FactList
            stacked={!wide}
            facts={changed.map((field) => ({
              label: fieldName(field),
              value: (
                <Value words={fieldWords(field, event.data.entity[field], event.data.entity)} />
              ),
            }))}
          />
        </Stack>
      )}

      <ModalColumns>
        <FactList facts={happened} />
        <FactList facts={record} />
      </ModalColumns>

      <Collapsible>
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between">
            <CollapsibleTrigger asChild>
              <Button size="sm" variant="ghost">
                <Icon name="braces" size="2xs" label="" />
                Raw event
                <Icon name="chevron-down" size="2xs" label="" />
              </Button>
            </CollapsibleTrigger>
            <CopyButton value={raw} label="Copy raw event" />
          </Stack>
          <CollapsibleContent>
            <CodeBlock density="compact" language="json" wrap text={raw} />
          </CollapsibleContent>
        </Stack>
      </Collapsible>
    </Stack>
  );
}
