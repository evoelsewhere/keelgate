'use client';

/** @tier 3 — run-page-scoped. The run's thread and its rows: messages, the agent's words, calls. */

import { memo, useMemo } from 'react';
import { Avatar, Icon, Stack, Text } from '@keelgate/hades';
import { AgentAvatar, InstructionsMarkdown } from '@keelgate/components';
import { agentNameFromPrincipalId } from '@keelgate/utils';
import { ScriptOutput } from '@keelgate/components/script-output';
import { useRunLayout } from '../_lib/run-layout';
import { useLiveTurns } from '../_context/run-context';
import { isSameRow, rowsOf, type Entry, type Row } from '../_lib/run-view';
import { entriesOf } from '../_lib/to-run-view';
import { splitEventData } from '../_lib/trigger-message';
import { CallBlock, QuietLine } from './call-block';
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
      <Text size="body" preserveWhitespace style={{ lineHeight: 1.6 }}>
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

/**
 * The agent's own words, set for reading, with its avatar in the gutter. It moves while the words are
 * being written. A phone has no gutter; there the header's avatar, always in view, does that.
 */
function Prose({ text, streaming, slug }: { text: string; streaming?: boolean; slug: string }) {
  const phone = useRunLayout() === 'phone';
  return (
    <Stack position="relative" style={{ fontSize: 16, lineHeight: 1.7 }}>
      {!phone && slug && (
        <Stack style={{ position: 'absolute', left: -32, top: 2 }}>
          <AgentAvatar
            slug={slug}
            size={24}
            state={streaming ? 'working' : 'idle'}
            live={streaming}
          />
        </Stack>
      )}
      {streaming ? <StreamingMarkdown text={text} /> : <InstructionsMarkdown content={text} />}
    </Stack>
  );
}

/**
 * Memoised: a new word or a tick of the clock draws the row it belongs to and no other. Rows are made
 * anew each time, so what they hold is compared.
 */
export const RowView = memo(
  function RowView({
    row,
    agentSlug,
  }: {
    row: Row;
    /** The run's agent, whose words the thread shows. */
    agentSlug: string;
  }) {
    if (row.type === 'thinking') return <ThinkingRow step={row.step} />;
    if (row.type === 'quiet') return <QuietLine steps={row.steps} />;
    if (row.type === 'step') return <CallBlock step={row.step} nested={row.children} />;
    const e = row.entry;
    switch (e.type) {
      case 'message':
        return e.author.kind === 'trigger' ? (
          <TriggerEventView e={triggerEventOf(e)} />
        ) : (
          <MessageBlock entry={e} />
        );
      case 'text':
        return <Prose text={e.text} streaming={e.streaming} slug={agentSlug} />;
      case 'plan':
        return null; // The plan's progress shows in the header and updates in place.
      case 'notice':
        return (
          <Stack gap="none">
            <Text size="supporting" color={e.tone === 'error' ? 'status-error' : 'subtle'}>
              {e.text}
            </Text>
            {e.detail && (
              <Text size="caption" color="subtle" mono>
                {e.detail}
              </Text>
            )}
            {e.output && <ScriptOutput text={e.output} />}
          </Stack>
        );
    }
  },
  (a, b) => a.agentSlug === b.agentSlug && isSameRow(a.row, b.row),
);

/** A row's key: its entry's, step's or fold's id. */
export const rowKey = (row: Row) =>
  row.type === 'entry' ? row.entry.id : row.type === 'quiet' ? row.id : row.step.id;

/** The rows, with every word as it comes. */
export function RunThread({ agentSlug }: { agentSlug: string }) {
  const { turns, run, isStreaming } = useLiveTurns();
  const rows = useMemo(
    () => rowsOf(entriesOf(turns, run, isStreaming).entries),
    [turns, run, isStreaming],
  );
  return (
    <>
      {rows.map((row) => (
        <RowView key={rowKey(row)} row={row} agentSlug={agentSlug} />
      ))}
    </>
  );
}
