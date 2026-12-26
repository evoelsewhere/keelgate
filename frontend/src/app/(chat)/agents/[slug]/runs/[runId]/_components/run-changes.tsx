'use client';

/** @tier 3 — run-page-scoped. The Changes tab: the files the agent edited, each once, with its diffs. */

import { memo, useCallback, useEffect, useRef, useState } from 'react';
import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { plural } from '@keelgate/utils';
import { splitPath, type ChangedFile } from '../_lib/run-activity';
import { NOWRAP, RING } from '../_lib/run-styles';
import { DiffLines, LineCounts } from './diff-lines';

/** A file with more lines than this shows its first ones, then the rest when asked. */
const SHOWN_LINES = 300;
/** With more files than this they start folded, as a list to pick from. */
const FEW_FILES = 8;

/** The first edits of a file that fit, the last of them cut where the lines end. */
function firstLines(edits: ChangedFile['edits'], most: number): ChangedFile['edits'] {
  const shown: ChangedFile['edits'] = [];
  let left = most;
  for (const edit of edits) {
    if (left <= 0) break;
    shown.push(edit.lines ? { ...edit, lines: edit.lines.slice(0, left) } : edit);
    left -= edit.lines?.length ?? 1;
  }
  return shown;
}

const FileEntry = memo(function FileEntry({
  file,
  open,
  onToggle,
}: {
  file: ChangedFile;
  open: boolean;
  onToggle: (path: string, open: boolean) => void;
}) {
  const [all, setAll] = useState(false);
  const { name, dir } = splitPath(file.path);
  const total = file.edits.reduce((n, e) => n + (e.lines?.length ?? 0), 0);
  const edits = all ? file.edits : firstLines(file.edits, SHOWN_LINES);
  return (
    <Stack
      gap="none"
      minWidth="none"
      overflow="hidden"
      role="group"
      aria-label={file.path}
      style={{ boxShadow: RING, borderRadius: 8 }}
    >
      <Stack role="heading" aria-level={3} minWidth="none">
        <Button
          variant="ghost"
          size="tile"
          shape="square"
          fullWidth
          aria-expanded={open}
          onClick={() => onToggle(file.path, !open)}
        >
          <Stack
            direction="horizontal"
            align="center"
            gap="snug"
            grow
            minWidth="none"
            style={{ minHeight: 40, paddingInline: '10px 14px' }}
          >
            <Icon
              name={open ? 'chevron-down' : 'chevron-right'}
              size="2xs"
              color="subtle"
              label=""
            />
            <Text as="span" size="supporting" mono align="start" truncate title={file.path}>
              <Text as="span" size="supporting" mono weight="strong">
                {name}
              </Text>{' '}
              <Text as="span" size="supporting" mono color="subtle">
                {dir}
              </Text>
            </Text>
            <Stack grow />{' '}
            {file.change && (
              <Text as="span" size="caption" color="subtle" style={NOWRAP}>
                {file.change === 'add' ? 'new file' : 'deleted'}
              </Text>
            )}{' '}
            {file.edits.length > 1 && (
              <Text as="span" size="caption" color="subtle" style={NOWRAP}>
                {file.edits.length} edits
              </Text>
            )}{' '}
            <LineCounts added={file.added} removed={file.removed} />
          </Stack>
        </Button>
      </Stack>
      {open && (
        <Stack gap="cozy" minWidth="none" style={{ padding: '6px 0 12px' }}>
          {edits.map((edit) =>
            edit.lines ? (
              <DiffLines key={edit.id} lines={edit.lines} />
            ) : (
              <Text key={edit.id} size="caption" color="subtle" style={{ paddingInline: 14 }}>
                {edit.lines === null && file.added + file.removed > 0
                  ? 'An edit too large to compare line by line.'
                  : 'The harness recorded this edit without its text.'}
              </Text>
            ),
          )}
          {!all && total > SHOWN_LINES && (
            <Stack direction="horizontal" style={{ paddingInline: 14 }}>
              <Button variant="outline" size="xs" onClick={() => setAll(true)}>
                Show all {total.toLocaleString('en-GB')} lines
              </Button>
            </Stack>
          )}
        </Stack>
      )}
    </Stack>
  );
});

export function RunChanges({ files, at }: { files: ChangedFile[]; at: string | null }) {
  const [toggled, setToggled] = useState<ReadonlyMap<string, boolean>>(new Map());
  const onToggle = useCallback(
    (path: string, open: boolean) => setToggled((t) => new Map([...t, [path, open]])),
    [],
  );
  // A link to one file brings it into view, once.
  const target = useRef<HTMLDivElement>(null);
  const found = files.some((f) => f.path === at);
  useEffect(() => {
    if (found) target.current?.scrollIntoView?.({ block: 'start' });
  }, [at, found]);
  const added = files.reduce((n, f) => n + f.added, 0);
  const removed = files.reduce((n, f) => n + f.removed, 0);
  return (
    <Stack gap="cozy" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Text size="supporting">{plural(files.length, 'file', 'files')}</Text>
        <LineCounts added={added} removed={removed} />
        <Text size="caption" color="subtle">
          Edits in the order they were made. What a command changed is not here.
        </Text>
      </Stack>
      {files.map((file) => (
        <Stack
          key={file.path}
          minWidth="none"
          {...(file.path === at && { ref: target })}
          style={{ scrollMarginTop: 16 }}
        >
          <FileEntry
            file={file}
            open={toggled.get(file.path) ?? (file.path === at || files.length <= FEW_FILES)}
            onToggle={onToggle}
          />
        </Stack>
      ))}
    </Stack>
  );
}
