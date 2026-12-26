'use client';

/** @tier 3 · skills-scoped. The changed lines of one file of a skill, as plain text. `TextDiff`, the lines alone, also shows how an agent's instructions changed. */

import { useMemo, useState } from 'react';
import { Button, Card, Stack, Text } from '@keelgate/hades';
import type { SkillFileChange } from '@keelgate/shared/api';
import { diffLines, type DiffLine } from '../_utils/line-diff';
import { visible } from '../_utils/visible';
import { plural } from './skill-format';
import { StateLine } from './state-line';

/** Lines drawn before the person asks for the rest. */
const SHOWN_LINES = 200;

const MARK = { same: ' ', added: '+', removed: '-' } as const;

const TINT = {
  same: undefined,
  added: 'color-mix(in srgb, var(--color-status-healthy) 14%, transparent)',
  removed: 'color-mix(in srgb, var(--color-status-error) 14%, transparent)',
} as const;

function Line({ line }: { line: DiffLine }) {
  if (line.kind === 'skipped') {
    return (
      <Stack paddingInline="cozy" paddingBlock="tight">
        <Text size="micro" color="subtle">
          {plural(line.count, 'unchanged line')}
        </Text>
      </Stack>
    );
  }
  return (
    <Stack
      direction="horizontal"
      gap="snug"
      paddingInline="cozy"
      data-slot={`diff-${line.kind}`}
      {...(TINT[line.kind] && { style: { background: TINT[line.kind] } })}
    >
      <Text
        as="span"
        size="caption"
        mono
        color="subtle"
        preserveWhitespace
        style={{ flexShrink: 0 }}
      >
        {MARK[line.kind]}
      </Text>
      <Text
        as="span"
        size="caption"
        mono
        preserveWhitespace
        style={{ overflowWrap: 'anywhere', lineHeight: 1.6, minWidth: 0 }}
      >
        {visible(line.text)}
      </Text>
    </Stack>
  );
}

/** The changed lines between two texts, with a button for those past the first `SHOWN_LINES`. */
export function TextDiff({ before, after }: { before: string; after: string }) {
  const [all, setAll] = useState(false);
  const lines = useMemo(() => diffLines(before, after), [before, after]);
  const shown = all ? lines : lines.slice(0, SHOWN_LINES);
  return (
    <>
      {shown.map((line, i) => (
        <Line key={i} line={line} />
      ))}
      {lines.length > shown.length && (
        <Stack direction="horizontal" paddingInline="cozy" paddingBlock="tight">
          <Button variant="ghost" size="xs" onClick={() => setAll(true)}>
            Show all {lines.length} lines
          </Button>
        </Stack>
      )}
    </>
  );
}

const BADGE = { added: 'Added', changed: 'Changed', removed: 'Removed' } as const;
const DOT = { added: 'healthy', changed: 'pending', removed: 'muted' } as const;

/** What a change that shows no lines is, in words. */
function wordsFor(change: SkillFileChange, executable: boolean | undefined): string | null {
  const mode =
    executable === undefined
      ? 'Whether the file can be run has changed.'
      : executable
        ? 'It is now executable.'
        : 'It is no longer executable.';
  if (change.binary) {
    const what = { added: 'added', changed: 'changed', removed: 'removed' }[change.status];
    return `Binary file ${what}.${change.modeChanged ? ` ${mode}` : ''}`;
  }
  if (change.modeChanged && change.before === change.after) return `The text is the same. ${mode}`;
  return null;
}

export function FileDiff({
  change,
  executable,
}: {
  change: SkillFileChange;
  /** Whether the new file can be run, for a change of that. */
  executable?: boolean;
}) {
  const { before, after, status } = change;
  // A side the status has and the answer lacks was not read.
  const known =
    (status === 'added' || before !== undefined) && (status === 'removed' || after !== undefined);
  const words = wordsFor(change, executable);
  return (
    <Card column divide data-slot="file-diff">
      <Stack
        direction="horizontal"
        align="center"
        justify="between"
        gap="snug"
        paddingInline="cozy"
        paddingBlock="snug"
      >
        <Text size="caption" mono truncate="start" title={change.path}>
          {change.path}
        </Text>
        <Stack shrink={false}>
          <StateLine status={DOT[status]}>{BADGE[status]}</StateLine>
        </Stack>
      </Stack>
      <Stack gap="none" paddingBlock="tight">
        {words !== null ? (
          <Stack paddingInline="cozy" paddingBlock="tight">
            <Text size="caption" color="muted">
              {words}
            </Text>
          </Stack>
        ) : !known ? (
          <Stack paddingInline="cozy" paddingBlock="tight">
            <Text size="caption" color="muted">
              The contents are not loaded.
            </Text>
          </Stack>
        ) : before === after ? (
          <Stack paddingInline="cozy" paddingBlock="tight">
            <Text size="caption" color="muted">
              The text is the same.
            </Text>
          </Stack>
        ) : (
          <TextDiff before={before ?? ''} after={after ?? ''} />
        )}
      </Stack>
    </Card>
  );
}
