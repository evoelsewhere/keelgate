'use client';

/** @tier 3 — events-scoped. Who did an event and what caused it, as the table and the rows draw them. */

import { Avatar, Button, Icon, Stack, Text } from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { eventSummary, principalName } from '../_types';
import type { EventPrincipalType, KeelgateEvent } from '../_types';

const TYPE_WORDS: Record<EventPrincipalType, string> = {
  USER: 'Person',
  AGENT: 'Agent',
  TRIGGER: 'Trigger',
  SYSTEM: 'System',
};

/** A mark for an agent, initials for a person, an icon otherwise; its name says the type. */
function ByMark({ event }: { event: KeelgateEvent }) {
  const type = event.keelgateprincipaltype;
  return (
    <Stack
      shrink={false}
      align="center"
      justify="center"
      role="img"
      aria-label={TYPE_WORDS[type] ?? type}
      style={{ width: 24 }}
    >
      {type === 'AGENT' ? (
        <AgentAvatar slug={event.keelgateagent ?? principalName(event)} size={20} />
      ) : type === 'USER' ? (
        <Avatar name={principalName(event)} size="sm" />
      ) : (
        <Icon name={type === 'TRIGGER' ? 'zap' : 'cpu'} size="2xs" color="subtle" label="" />
      )}
    </Stack>
  );
}

export function EventBy({ event, delegator }: { event: KeelgateEvent; delegator?: string }) {
  const name = principalName(event);
  const who = delegator === undefined ? name : `${name} for ${delegator}`;
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <ByMark event={event} />
      <Text size="supporting" truncate title={who}>
        {who}
      </Text>
    </Stack>
  );
}

/** "Caused by Run failed", which opens the cause when it is among the loaded events. */
export function CauseLink({
  cause,
  compact,
  flush = false,
  onOpen,
}: {
  /** Undefined when the cause is older than the events loaded. */
  cause: KeelgateEvent | undefined;
  /** Where there is no room for the words, an icon that carries them. */
  compact: boolean;
  /** Starts level with the text above it, with no padding of its own. */
  flush?: boolean;
  onOpen: (id: string) => void;
}) {
  const words = `Caused by ${cause === undefined ? 'an older event' : eventSummary(cause)}`;
  if (cause === undefined) {
    return compact ? (
      <Stack shrink={false} role="img" aria-label={words} title={words}>
        <Icon name="git-branch" size="2xs" color="subtle" label="" />
      </Stack>
    ) : (
      <Text size="caption" color="subtle" truncate>
        {words}
      </Text>
    );
  }
  return (
    // A press here opens the cause, not the row it sits in.
    <Stack
      shrink={compact ? false : undefined}
      minWidth="none"
      onClick={(e) => e.stopPropagation()}
    >
      <Button
        variant="muted"
        size="xs"
        aria-label={words}
        title={words}
        onClick={() => onOpen(cause.id)}
        style={{ minWidth: 0, maxWidth: '100%', ...(flush && { paddingInline: 0 }) }}
      >
        <Icon name="git-branch" size="2xs" label="" />
        {!compact && (
          <Text as="span" size="caption" truncate>
            {words}
          </Text>
        )}
      </Button>
    </Stack>
  );
}
