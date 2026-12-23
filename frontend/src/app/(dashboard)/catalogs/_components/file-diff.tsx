'use client';

/** @tier 3 — skills-scoped. The changed lines of one file of a skill, as plain text. */

import { useMemo, useState } from 'react';
import { Badge, Button, Card, Stack, Text } from '@keelgate/hades';
import type { SkillFileChange } from '@keelgate/shared/api';
import { diffLines, type DiffLine } from '../_utils/line-diff';
import { plural } from './skill-format';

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
      <Text as="span" size="caption" mono color="subtle">
        {MARK[line.kind]}
      </Text>
      <Text
        as="span"
        size="caption"
        mono
        preserveWhitespace
        style={{ overflowWrap: 'anywhere', lineHeight: 1.6, minWidth: 0 }}
      >
        {line.text}
      </Text>
    </Stack>
  );
}

const BADGE = { added: 'Added', changed: 'Changed', removed: 'Removed' } as const;

export function FileDiff({ change }: { change: SkillFileChange }) {
  const [all, setAll] = useState(false);
  const { before, after, status } = change;
  // A side the status has and the answer lacks was not read.
  const known =
    (status === 'added' || before !== undefined) && (status === 'removed' || after !== undefined);
  const lines = useMemo(
    () => (known ? diffLines(before ?? '', after ?? '') : []),
    [known, before, after],
  );
  const shown = all ? lines : lines.slice(0, SHOWN_LINES);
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
          <Badge variant="secondary" size="sm">
            {BADGE[status]}
          </Badge>
        </Stack>
      </Stack>
      <Stack gap="none" paddingBlock="tight">
        {!known ? (
          <Stack paddingInline="cozy" paddingBlock="tight">
            <Text size="caption" color="muted">
              The contents are not loaded.
            </Text>
          </Stack>
        ) : before === after ? (
          <Stack paddingInline="cozy" paddingBlock="tight">
            <Text size="caption" color="muted">
              The text is the same. Whether the file can be run has changed.
            </Text>
          </Stack>
        ) : (
          shown.map((line, i) => <Line key={i} line={line} />)
        )}
        {lines.length > shown.length && (
          <Stack direction="horizontal" paddingInline="cozy" paddingBlock="tight">
            <Button variant="ghost" size="xs" onClick={() => setAll(true)}>
              Show all {lines.length} lines
            </Button>
          </Stack>
        )}
      </Stack>
    </Card>
  );
}
