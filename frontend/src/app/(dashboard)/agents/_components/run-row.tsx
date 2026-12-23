'use client';

/**
 * @tier 3 — agents-scoped. One run as a list row: state icon, title over a meta line, source
 * chips, who started it and when. Used by the agent detail page's Runs tab and Recent Runs, and
 * the Agents page's Running now card.
 */

import { Fragment } from 'react';
import { Stack, Text } from '@keelgate/hades';
import {
  AgentAvatar,
  RunSourceChips,
  RunStateIcon,
  StarterMark,
  useIsWide,
  useNow,
} from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import {
  formatDuration,
  formatRelativeTime,
  runTitle,
  shortElapsed,
  shortRelativeTime,
} from '../_types';
import type { RunRow } from '../_types';

/** The right-edge time, short, with the full value for its tooltip; a dash before the run starts. */
function rowTime(
  row: RunRow,
  time: 'started' | 'elapsed',
  now: number,
): { text: string; title?: string } {
  if (time === 'elapsed') {
    if (row.durationMs === null) return { text: '—' };
    return { text: shortElapsed(row.durationMs), title: formatDuration(row.durationMs) };
  }
  if (!row.startedAt) return { text: '—' };
  return {
    text: shortRelativeTime(row.startedAt, now),
    title: formatRelativeTime(row.startedAt, now),
  };
}

/** What started a run, in words: the first source, and how many more there are. */
function sourceText(sources: RunRow['sources']): string {
  const [first, ...rest] = sources;
  if (!first) return '';
  return rest.length > 0 ? `${first.label} +${rest.length}` : first.label;
}

/** Ends text at its second line with an ellipsis, for a title on a phone. */
const CLAMP_2 = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

export interface RunListRowProps {
  row: RunRow;
  /** How many delivery chips show before the rest fold into "+N". */
  maxChips?: number;
  /** Lead the meta line with the agent's name, for a list that spans agents. */
  showAgent?: boolean;
  /** The right-edge time: when the run started, or how long it has run. */
  time?: 'started' | 'elapsed';
  /** A trailing control, such as Delete. */
  action?: React.ReactNode;
}

export function RunListRow({
  row,
  maxChips,
  showAgent = false,
  time = 'started',
  action,
}: RunListRowProps) {
  const title = runTitle(row);
  // A phone has no room for chips beside the title, and links under it would be targets too small to
  // hit apart from the row: what started the run is named in text there.
  const wide = useIsWide();
  const metaParts = [
    ...(showAgent ? [row.agentTypeName] : []),
    // A narrow row keeps its line for the duration and cost; the id is on the run's page.
    ...(wide ? [row.id.slice(0, 8)] : []),
    formatDuration(row.durationMs),
    ...(row.costUsd != null ? [fmtUsd(row.costUsd)] : []),
  ];
  const when = rowTime(row, time, useNow());
  return (
    // The end padding keeps a trailing control's focus ring inside the cell, which clips overflow.
    <Stack
      direction="horizontal"
      align="center"
      gap="cozy"
      grow
      minWidth="none"
      style={{ paddingInlineEnd: 4 }}
    >
      <RunStateIcon state={row.state} />
      <Stack gap="tight" grow minWidth="none">
        {title.known ? (
          <Text
            size="body"
            weight="emphasis"
            truncate={wide}
            {...(!wide && { style: CLAMP_2 })}
            title={title.text}
          >
            {title.text}
          </Text>
        ) : (
          <Text size="body" color="subtle" truncate={wide} {...(!wide && { style: CLAMP_2 })}>
            {title.text}
          </Text>
        )}
        {/* One text run, so a narrow row ends it with an ellipsis instead of clipping a glyph. */}
        <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
          {showAgent && <AgentAvatar slug={row.agentTypeSlug} size={20} />}
          <Text as="span" mono size="caption" color="muted" truncate title={metaParts.join(' · ')}>
            {metaParts.map((part, i) => (
              <Fragment key={i}>
                {/* The dots are in the body face, which keeps them narrower than mono. */}
                {i > 0 && (
                  <Text as="span" size="caption" color="subtle">
                    {' · '}
                  </Text>
                )}
                {/* An agent name is prose, so it keeps the body face. */}
                {showAgent && i === 0 ? (
                  <Text as="span" size="caption" color="muted">
                    {part}
                  </Text>
                ) : (
                  part
                )}
              </Fragment>
            ))}
          </Text>
        </Stack>
        {!wide && row.sources.length > 0 && (
          <Text size="caption" color="subtle" truncate title={sourceText(row.sources)}>
            {sourceText(row.sources)}
          </Text>
        )}
      </Stack>
      <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
        {wide && (
          <Stack direction="horizontal" justify="end" minWidth="none" maxWidth="form-field">
            <RunSourceChips sources={row.sources} max={maxChips} />
          </Stack>
        )}
        <Stack direction="horizontal" align="center" gap="tight" shrink={false}>
          <StarterMark row={row} />
          {/* Fixed to the widest short time, so the marks line up down the list. */}
          <Text
            size="caption"
            color="muted"
            align="end"
            tabular
            title={when.title}
            style={{ width: '1.75rem', flexShrink: 0 }}
          >
            {when.text}
          </Text>
        </Stack>
      </Stack>
      {/* Outside the right-hand group, which clips to its own height, so the focus ring shows whole. */}
      {action}
    </Stack>
  );
}
