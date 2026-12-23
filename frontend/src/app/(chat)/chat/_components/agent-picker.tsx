'use client';

/**
 * @tier 3 — chat-scoped. Chooses the agent a new run starts: a button in the composer that opens
 * the agents the viewer can see, each with what it does and who its runs act as.
 */

import { useRef, useState } from 'react';
import {
  Button,
  Combobox,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { useRunLayout } from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/run-layout';
import type { AgentTypeRow as Agent } from '@keelgate/app/(dashboard)/agents/_types';

/** A list this long gets a search field. */
const SEARCH_FROM = 8;

/** On a phone a description takes two lines; elsewhere its first line and the rest in its title. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

/** Who a run of the agent acts as, in a few words. */
const actsAs = (agent: Agent) =>
  agent.identityMode === 'delegated' ? 'Acts as you' : 'Acts as itself';

function AgentOption({ agent, selected }: { agent: Agent; selected: boolean }) {
  const phone = useRunLayout() === 'phone';
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="cozy"
      grow
      minWidth="none"
      paddingInline="tight"
    >
      <AgentAvatar slug={agent.slug} size={32} />
      <Stack gap="tight" grow minWidth="none">
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Text as="span" size="supporting" weight="strong">
            {agent.name}
          </Text>
          <Text as="span" size="caption" color="subtle">
            {agent.canRun ? actsAs(agent) : 'No access'}
          </Text>
        </Stack>
        <Text
          size="caption"
          color="muted"
          title={agent.description}
          {...(phone ? { style: TWO_LINES } : { truncate: true })}
        >
          {agent.description}
        </Text>
      </Stack>
      {/* Its place is kept, so a row's text does not move when it is picked. */}
      <Stack shrink style={{ width: 16 }}>
        {selected && <Icon name="check" size="2xs" color="accent" label="" />}
      </Stack>
    </Stack>
  );
}

export function AgentPicker({
  agents,
  value,
  onChange,
}: {
  /** Null while the agents load. */
  agents: Agent[] | null;
  value: Agent | null;
  onChange: (agent: Agent) => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const list = useRef<HTMLDivElement>(null);
  const search = (agents?.length ?? 0) >= SEARCH_FROM;
  const label = value?.name ?? 'Choose an agent';
  if (!agents) {
    return (
      <Button variant="ghost" size="sm" disabled aria-label="Agent: loading">
        <Icon name="bot" size="2xs" label="" />
        <Stack style={{ width: 72 }}>
          <Skeleton size="sm" />
        </Stack>
      </Button>
    );
  }
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery('');
      }}
    >
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" aria-label={`Agent: ${label}`}>
          {value ? (
            <AgentAvatar slug={value.slug} size={20} />
          ) : (
            <Icon name="bot" size="2xs" label="" />
          )}
          {label}
          <Icon name="chevron-down" size="2xs" color="subtle" label="" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        wide
        align="start"
        onOpenAutoFocus={(e) => {
          // Without a search field, focus the list so the arrow keys move through it.
          if (search) return;
          e.preventDefault();
          list.current?.focus();
        }}
      >
        <Combobox label="Search agents" defaultValue={value?.slug}>
          {search && (
            <ComboboxInput placeholder="Search agents" value={query} onValueChange={setQuery} />
          )}
          <ComboboxList ref={list} label="Agents">
            {agents.map((a) => (
              <ComboboxItem
                key={a.id}
                value={a.slug}
                keywords={[a.name, a.description]}
                disabled={!a.canRun}
                onSelect={() => {
                  onChange(a);
                  setOpen(false);
                  setQuery('');
                }}
              >
                <AgentOption agent={a} selected={a.id === value?.id} />
              </ComboboxItem>
            ))}
            <ComboboxEmpty>No agent matches “{query.trim()}”.</ComboboxEmpty>
          </ComboboxList>
        </Combobox>
      </PopoverContent>
    </Popover>
  );
}
