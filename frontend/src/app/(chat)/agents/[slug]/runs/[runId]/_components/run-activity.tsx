'use client';

/**
 * @tier 3 — run-page-scoped. The Activity tab: every call of the run on a line of its own, in groups by
 * what the agent was at, with the messages between them. Filters and a search leave only some of it.
 */

import { memo, useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  Avatar,
  Button,
  Icon,
  Input,
  SegmentedControl,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { AgentAvatar, InstructionsMarkdown, ScrollRow } from '@keelgate/components';
import { ScriptOutput } from '@keelgate/components/script-output';
import { agentNameFromPrincipalId, plural } from '@keelgate/utils';
import { useLiveTurns } from '../_context/run-context';
import {
  blockKey,
  blocksOf,
  countsOf,
  factsOf,
  filterBlocks,
  FILTERS,
  isSameGroup,
  isSameLine,
  lineKey,
  type Block,
  type Filter,
  type Group,
  type GroupFacts,
  type Line,
} from '../_lib/run-activity';
import { useRunLayout } from '../_lib/run-layout';
import { NOWRAP, READING_WIDTH } from '../_lib/run-styles';
import { formatMinutes, type Entry } from '../_lib/run-view';
import { entriesOf } from '../_lib/to-run-view';
import { splitEventData } from '../_lib/trigger-message';
import { CallRow } from './call-line';
import { MessageText } from './message-text';
import { StreamingMarkdown } from './streaming-markdown';
import { ThinkingRow } from './thinking-row';
import { FoldedText, SystemMark, TriggerEventView, triggerEventOf } from './trigger-event';

/** An agent that messaged the run: its avatar when its principal id names it, else a plain bot. */
function AgentMark({ id }: { id: string | undefined }) {
  const slug = id && agentNameFromPrincipalId(id);
  return slug ? <AgentAvatar slug={slug} size={20} /> : <SystemMark icon="bot" />;
}

/**
 * A message from a person or an agent: a soft shaded block with the sender. A message from before
 * senders were recorded shows a plain person mark and no name.
 */
function MessageBlock({ entry }: { entry: Extract<Entry, { type: 'message' }> }) {
  const { author } = entry;
  const { text, data } = useMemo(() => splitEventData(entry.text), [entry.text]);
  return (
    <Stack
      gap="snug"
      style={{
        padding: '14px 18px',
        borderRadius: 10,
        background: 'var(--color-surface-elevated)',
      }}
    >
      <Stack direction="horizontal" align="center" gap="snug">
        {author.unrecorded ? (
          <Icon name="user" size="2xs" color="subtle" label="Sender not recorded" />
        ) : author.kind === 'agent' ? (
          <AgentMark id={author.id} />
        ) : (
          <Avatar name={author.name} size="2xs" />
        )}
        <Text size="caption" color="muted" style={{ flex: 1 }}>
          {author.name}
        </Text>
        <Text size="caption" color="subtle">
          {entry.time}
        </Text>
      </Stack>
      <Text size="body" preserveWhitespace style={{ lineHeight: 1.6, maxWidth: READING_WIDTH }}>
        <MessageText text={text} mentions={entry.mentions} />
      </Text>
      {data && <FoldedText label="Event data" text={data} />}
      {entry.error && (
        <Text size="caption" color="status-error" role="alert">
          {entry.error}
        </Text>
      )}
    </Stack>
  );
}

const MessageView = memo(function MessageView({
  entry,
}: {
  entry: Extract<Entry, { type: 'message' }>;
}) {
  return (
    <Stack paddingBlock="cozy">
      {entry.author.kind === 'trigger' ? (
        <TriggerEventView e={triggerEventOf(entry)} />
      ) : (
        <MessageBlock entry={entry} />
      )}
    </Stack>
  );
});

/** The agent's own words, with a mark that moves while they are being written. */
function Words({ text, streaming }: { text: string; streaming?: boolean | undefined }) {
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="cozy"
      paddingBlock="snug"
      style={{ maxWidth: READING_WIDTH, paddingInline: 8 }}
    >
      {/* As high as the first line, so that the mark stands in its middle. */}
      <Stack justify="center" shrink style={{ height: 21 }}>
        <StatusDot status="accent" size="sm" pulse={!!streaming} />
      </Stack>
      <Stack grow minWidth="none">
        {/* Blank lines before the words would push them below their mark. */}
        {streaming ? (
          <StreamingMarkdown text={text.trimStart()} />
        ) : (
          <InstructionsMarkdown content={text} />
        )}
      </Stack>
    </Stack>
  );
}

/** Memoised: a new word or a tick of the clock draws the line it belongs to and no other. */
const LineView = memo(
  function LineView({ line }: { line: Line }) {
    switch (line.type) {
      case 'call':
        return <CallRow line={line} />;
      case 'thinking':
        return (
          <Stack paddingBlock="snug" style={{ paddingInline: 8, maxWidth: READING_WIDTH }}>
            <ThinkingRow step={line.step} />
          </Stack>
        );
      case 'text':
        return <Words text={line.entry.text} streaming={line.entry.streaming} />;
      case 'notice':
        return (
          <Stack gap="none" paddingBlock="snug" style={{ paddingInline: 8 }}>
            <Text size="supporting" color={line.entry.tone === 'error' ? 'status-error' : 'subtle'}>
              {line.entry.text}
            </Text>
            {line.entry.detail && (
              <Text size="caption" color="subtle" mono>
                {line.entry.detail}
              </Text>
            )}
            {line.entry.output && <ScriptOutput text={line.entry.output} />}
          </Stack>
        );
    }
  },
  (a, b) => isSameLine(a.line, b.line),
);

interface GroupViewProps {
  group: Group;
  /** Of the whole group, also while a filter shows a part of it. */
  facts: GroupFacts;
  open: boolean;
  onToggle: (id: string, open: boolean) => void;
}

const GroupView = memo(
  function GroupView({ group, facts, open, onToggle }: GroupViewProps) {
    const phone = useRunLayout() === 'phone';
    const shown = factsOf(group.lines).calls;
    const calls = plural(facts.calls, 'call', 'calls');
    const counts = [
      shown < facts.calls ? `${shown} of ${calls}` : calls,
      facts.problems > 0 && plural(facts.problems, 'problem', 'problems'),
    ]
      .filter(Boolean)
      .join(', ');
    return (
      <Stack gap="tight" minWidth="none">
        <Stack role="heading" aria-level={3} minWidth="none">
          <Button
            variant="ghost"
            size="tile"
            fullWidth
            aria-expanded={open}
            onClick={() => onToggle(group.id, !open)}
          >
            <Stack
              direction="horizontal"
              align="center"
              gap="snug"
              grow
              minWidth="none"
              style={{ minHeight: 36, paddingInline: '2px 8px' }}
            >
              <Icon
                name={open ? 'chevron-down' : 'chevron-right'}
                size="2xs"
                color="subtle"
                label=""
              />
              {group.title && (
                // An open group shows its title whole.
                <Text as="span" size="supporting" weight="strong" align="start" truncate={!open}>
                  {group.title}
                </Text>
              )}
              {/* The spaces take no room in the row. They keep the parts of its name apart. */}{' '}
              <Text
                as="span"
                size={group.title ? 'caption' : 'supporting'}
                color={group.title ? 'subtle' : 'muted'}
                tabular
                style={NOWRAP}
              >
                {counts}
              </Text>
              <Stack grow />{' '}
              {facts.spanMs !== null && facts.spanMs >= 1000 && (
                <Text as="span" size="caption" color="subtle" tabular style={NOWRAP}>
                  {formatMinutes(facts.spanMs)}
                </Text>
              )}
            </Stack>
          </Button>
        </Stack>
        {open && (
          <Stack gap="none" minWidth="none" style={{ paddingInlineStart: phone ? 0 : 18 }}>
            {group.said && <Words text={group.said} />}
            {group.lines.map((line) => (
              <LineView key={lineKey(line)} line={line} />
            ))}
          </Stack>
        )}
      </Stack>
    );
  },
  (a, b) =>
    a.open === b.open &&
    a.onToggle === b.onToggle &&
    a.facts.calls === b.facts.calls &&
    a.facts.problems === b.facts.problems &&
    a.facts.spanMs === b.facts.spanMs &&
    isSameGroup(a.group, b.group),
);

const FILTER_LABEL: Record<Filter, string> = {
  all: 'All',
  edits: 'Edits',
  commands: 'Commands',
  problems: 'Problems',
  messages: 'Messages',
};

/** A run of up to this many calls opens with its groups unfolded. */
const FEW_CALLS = 40;

const linesIn = (blocks: Block[]) =>
  blocks.reduce((n, b) => n + (b.type === 'group' ? b.lines.length + Number(!!b.said) : 1), 0);

/** The pause in typing after which a search is done. */
const TYPING_MS = 150;

/**
 * What was typed, once the typing rests: a long run is not searched for each letter. A deferred value
 * would not do, as each word of a run at work starts its render again. An emptied field counts at once.
 */
function useTyped(text: string): string {
  const [typed, setTyped] = useState(text);
  useEffect(() => {
    const timer = setTimeout(() => setTyped(text), TYPING_MS);
    return () => clearTimeout(timer);
  }, [text]);
  return text === '' ? '' : typed;
}

export function RunActivity({
  filter,
  onFilter,
  unfolded,
  start,
}: {
  filter: Filter;
  onFilter: (next: Filter) => void;
  /** Opens every group: the reader follows a run at work. A long run that is over shows its outline. */
  unfolded: boolean;
  /** What stands in the place of the filters until the agent has done something. */
  start?: ReactNode;
}) {
  const { turns, run, isStreaming } = useLiveTurns();
  const phone = useRunLayout() === 'phone';
  const [search, setSearch] = useState('');
  const query = useTyped(search);

  const entries = useMemo(
    () => entriesOf(turns, run, isStreaming).entries,
    [turns, run, isStreaming],
  );
  const counts = useMemo(() => countsOf(entries), [entries]);
  const blocks = useMemo(() => blocksOf(entries), [entries]);
  const facts = useMemo(
    () => new Map(blocks.flatMap((b) => (b.type === 'group' ? [[b.id, factsOf(b.lines)]] : []))),
    [blocks],
  );
  const shown = useMemo(() => filterBlocks(blocks, filter, query), [blocks, filter, query]);

  const narrowed = filter !== 'all' || !!query.trim();
  // Until the agent does or says something there is nothing to filter.
  const starting =
    !!start &&
    !narrowed &&
    !search &&
    entries.every((e) => e.type === 'message' || e.type === 'notice');
  // What the reader folded holds for the filter they folded it under.
  const view = `${filter} ${narrowed}`;
  const [folds, setFolds] = useState<{ view: string; open: ReadonlyMap<string, boolean> }>({
    view,
    open: new Map(),
  });
  const toggled = folds.view === view ? folds.open : null;
  const setFold = useCallback(
    (ids: string[], open: boolean) =>
      setFolds((f) => ({
        view,
        open: new Map([
          ...(f.view === view ? f.open : []),
          ...ids.map((id) => [id, open] as const),
        ]),
      })),
    [view],
  );
  const onToggle = useCallback((id: string, open: boolean) => setFold([id], open), [setFold]);
  const isOpen = (id: string) =>
    toggled?.get(id) ?? (narrowed || unfolded || counts.all <= FEW_CALLS);

  const groups = shown.flatMap((b) => (b.type === 'group' ? [b.id] : []));
  const anyOpen = groups.some(isOpen);

  return (
    <Stack gap="snug" minWidth="none">
      {starting ? (
        start
      ) : (
        <Stack
          direction={phone ? 'vertical' : 'horizontal'}
          align={phone ? 'stretch' : 'center'}
          gap="snug"
          wrap={false}
          style={
            // A long run keeps its filters in view. A phone has no room to spare for them.
            phone
              ? { paddingBottom: 8 }
              : {
                  position: 'sticky',
                  top: 0,
                  zIndex: 1,
                  paddingBlock: '16px 8px',
                  background: 'var(--color-background)',
                }
          }
        >
          <ScrollRow>
            <SegmentedControl
              aria-label="Show"
              value={filter}
              onChange={(next) => onFilter(next as Filter)}
              options={FILTERS.map((value) => ({
                value,
                label: FILTER_LABEL[value],
                count: counts[value],
                ...(value === 'problems' &&
                  counts.problems > 0 && { icon: <StatusDot status="error" size="sm" /> }),
              }))}
            />
          </ScrollRow>
          {/* Takes the room that is left, so that the field stays beside the filters while it can. */}
          {!phone && <Stack style={{ flex: '1 0 0' }} />}
          {groups.length > 1 && !phone && (
            <Button variant="muted" size="sm" onClick={() => setFold(groups, !anyOpen)}>
              {anyOpen ? 'Fold all' : 'Unfold all'}
            </Button>
          )}
          <Stack minWidth="none" style={phone ? {} : { flex: '0 100 200px', minWidth: 130 }}>
            <Input
              type="search"
              compact
              aria-label="Find in this run"
              placeholder="Find in this run"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape' && search) {
                  e.preventDefault();
                  setSearch('');
                }
              }}
            />
          </Stack>
        </Stack>
      )}
      {/* Always there, so that a screen reader hears it change. */}
      <Stack role="status" aria-live="polite">
        {query.trim() && (
          <Text size="caption" color="subtle" style={{ paddingInline: 8 }}>
            {plural(linesIn(shown), 'line', 'lines')} found
          </Text>
        )}
      </Stack>
      {shown.map((block) =>
        block.type === 'group' ? (
          <GroupView
            key={blockKey(block)}
            group={block}
            facts={facts.get(block.id) ?? factsOf(block.lines)}
            open={isOpen(block.id)}
            onToggle={onToggle}
          />
        ) : block.type === 'message' ? (
          <MessageView key={blockKey(block)} entry={block.entry} />
        ) : (
          <LineView key={blockKey(block)} line={block.line} />
        ),
      )}
      {shown.length === 0 && !starting && (
        <Stack align="start" gap="snug" paddingBlock="comfortable" style={{ paddingInline: 8 }}>
          <Text size="supporting" color="muted">
            {narrowed ? 'Nothing in this run matches.' : 'Nothing has happened yet.'}
          </Text>
          {narrowed && (
            <Button
              variant="outline"
              size="xs"
              onClick={() => {
                setSearch('');
                onFilter('all');
              }}
            >
              Show all of it
            </Button>
          )}
        </Stack>
      )}
    </Stack>
  );
}
