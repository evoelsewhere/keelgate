'use client';

/**
 * @tier 3 — mcp-gateway-scoped. A server's tools by group: name and what it does, and the scope
 * that grants it on request.
 */
import { useState } from 'react';
import {
  Button,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  CopyButton,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  Input,
  Stack,
  Text,
  useCopy,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { DomainGroup, McpToolRow } from '../_types';
import { toolCount } from './server-words';

/** From this many tools on, the list has a search field. */
export const SEARCH_FROM = 12;
/** With this many groups or fewer, every group starts open. */
const OPEN_UP_TO = 3;

/** A tool's name and scope are single tokens: they may break anywhere. */
const BREAK = { overflowWrap: 'anywhere' } as const;

/** A row is a button as tall as its words, read from the left. */
const ROW = {
  width: '100%',
  height: 'auto',
  justifyContent: 'flex-start',
  textAlign: 'left',
  whiteSpace: 'normal',
  paddingBlock: '0.5rem',
} as const;

function Chevron({ open }: { open: boolean }) {
  return <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" color="subtle" label="" />;
}

function Tool({ tool }: { tool: McpToolRow }) {
  const [open, setOpen] = useState(false);
  // Name and description sit side by side only where there is room; stacked, neither has a width.
  const beside = useIsDesktop();
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" style={ROW}>
          <Stack direction={beside ? 'horizontal' : 'vertical'} gap="tight" grow minWidth="none">
            <Stack shrink minWidth="none" {...(beside && { style: { width: '14rem' } })}>
              <Text as="span" size="caption" weight="emphasis" mono style={BREAK}>
                {tool.toolName}
              </Text>
            </Stack>
            <Stack grow minWidth="none">
              <Text as="span" size="caption" color="muted" style={{ lineHeight: 1.5 }}>
                {tool.description || 'No description'}
              </Text>
            </Stack>
          </Stack>
          <Chevron open={open} />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Stack
          direction="horizontal"
          align="center"
          gap="snug"
          paddingInline="cozy"
          paddingBlock="tight"
          minWidth="none"
        >
          <Text size="caption" color="subtle">
            Scope
          </Text>
          <Stack grow minWidth="none">
            <Text size="caption" mono style={BREAK}>
              {tool.scope}
            </Text>
          </Stack>
          <CopyButton value={tool.scope} label={`Copy the scope of ${tool.toolName}`} />
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

function Group({
  group,
  startsOpen,
  searching,
}: {
  group: DomainGroup;
  startsOpen: boolean;
  searching: boolean;
}) {
  const [open, setOpen] = useState(startsOpen);
  const { copy } = useCopy(group.rollupScope);
  // A search shows what it found, whatever was folded.
  const shown = open || searching;
  return (
    <Stack gap="none" minWidth="none">
      <Collapsible open={shown} onOpenChange={setOpen}>
        <Stack
          direction="horizontal"
          align="center"
          gap="tight"
          paddingInline="snug"
          paddingBlock="tight"
        >
          <Stack grow minWidth="none">
            <CollapsibleTrigger asChild>
              <Button variant="ghost" style={ROW}>
                <Chevron open={shown} />
                <Text as="span" size="supporting" weight="strong" style={BREAK}>
                  {group.domain}
                </Text>
                <Text
                  as="span"
                  size="caption"
                  color="subtle"
                  tabular
                  style={{ flexShrink: 0, whiteSpace: 'nowrap' }}
                >
                  {toolCount(group.tools.length)}
                </Text>
              </Button>
            </CollapsibleTrigger>
          </Stack>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${group.domain}`}>
                <Icon name="more-horizontal" size="2xs" label="" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void copy()}>
                Copy scope for all actions
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </Stack>
        <CollapsibleContent>
          <Stack gap="none" paddingInline="snug" paddingBottom="snug">
            {group.tools.map((tool) => (
              <Tool key={tool.toolName} tool={tool} />
            ))}
          </Stack>
        </CollapsibleContent>
      </Collapsible>
    </Stack>
  );
}

export function ToolList({
  groups,
  emptyDetail,
}: {
  groups: DomainGroup[];
  /** Said where the server has no tools: when it was last read. */
  emptyDetail: string;
}) {
  const [query, setQuery] = useState('');
  const total = groups.reduce((sum, g) => sum + g.tools.length, 0);
  const q = query.trim().toLowerCase();
  const found = q
    ? groups
        .map((g) => ({
          ...g,
          tools: g.tools.filter((t) =>
            [t.toolName, t.description, t.scope].some((v) => v.toLowerCase().includes(q)),
          ),
        }))
        .filter((g) => g.tools.length > 0)
    : groups;

  return (
    <Stack gap="cozy" minWidth="none">
      <Text as="span" size="body" weight="strong" role="heading" aria-level={2}>
        {total > 0 ? `Tools ${total}` : 'Tools'}
      </Text>
      {total >= SEARCH_FROM && (
        <Input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search tools…"
          aria-label="Search tools"
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
      )}
      {total === 0 ? (
        <EmptyState icon="wrench" title="No tools" description={emptyDetail} />
      ) : found.length === 0 ? (
        <EmptyState icon="search-x" title="No tools match" description="Try a different search." />
      ) : (
        // One card for the list, with a hairline between the groups.
        <Card column divide>
          {found.map((group) => (
            <Group
              key={group.domain}
              group={group}
              startsOpen={groups.length <= OPEN_UP_TO}
              searching={q !== ''}
            />
          ))}
        </Card>
      )}
    </Stack>
  );
}
