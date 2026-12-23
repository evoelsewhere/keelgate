'use client';

/**
 * @tier 3 — catalogs-scoped. The folder tree of a skill or a plugin, as an ARIA tree: arrow keys
 * move and open, Home and End jump, Enter or Space selects.
 */

import { useMemo, useRef, useState } from 'react';
import { Button, Icon, Input, Stack, StatusDot, Text, type IconName } from '@keelgate/hades';
import type { SkillFileEntry } from '@keelgate/shared/api';
import { formatBytes, plural } from '../skill-format';
import { ancestors, buildTree, flatten, type FolderNode, type TreeRow } from './tree';
import type { FileChange } from './types';

/** From this many files the tree starts closed and can be filtered. */
export const MANY_FILES = 30;
/** Rows drawn for a filter; a narrower filter shows the others. */
const MATCH_LIMIT = 200;

const CHANGE = {
  added: { word: 'New', dot: 'healthy' },
  changed: { word: 'Changed', dot: 'degraded' },
  removed: { word: 'Removed', dot: 'error' },
} as const;

export function ChangeMark({ status }: { status: FileChange['status'] }) {
  return (
    <Stack direction="horizontal" align="center" gap="tight" shrink>
      <StatusDot status={CHANGE[status].dot} size="sm" />
      <Text as="span" size="caption" color="muted">
        {CHANGE[status].word}
      </Text>
    </Stack>
  );
}

function fileIcon(file: SkillFileEntry): IconName {
  if (file.script || file.executable) return 'square-terminal';
  if (file.type === 'image') return 'eye';
  if (file.type === 'binary') return 'box';
  return /\.(md|mdc|txt)$/i.test(file.path) ? 'file-text' : 'file-code';
}

interface FileTreeProps {
  files: SkillFileEntry[];
  selected: string | undefined;
  onSelect: (path: string) => void;
  changes?: Record<string, FileChange> | undefined;
  label: string;
}

export function FileTree({ files, selected, onSelect, changes, label }: FileTreeProps) {
  const many = files.length > MANY_FILES;
  const tree = useMemo(() => buildTree(files), [files]);
  const [opened, setOpened] = useState<Record<string, boolean>>({});
  const [filter, setFilter] = useState('');
  const [focused, setFocused] = useState<string | undefined>(undefined);
  const items = useRef(new Map<string, HTMLButtonElement>());

  const needle = filter.trim().toLowerCase();
  const matches = useMemo(
    () => (needle ? files.filter((f) => f.path.toLowerCase().includes(needle)) : null),
    [files, needle],
  );
  const holding = new Set(selected ? ancestors(selected) : []);
  const isOpen = (folder: FolderNode) =>
    matches !== null || (opened[folder.path] ?? (!many || holding.has(folder.path)));
  const rows = flatten(matches ? buildTree(matches.slice(0, MATCH_LIMIT)) : tree, isOpen);

  // One row is in the tab order: the one with the focus, else the selected one, else the first.
  const has = (path: string | undefined) => rows.some((r) => r.node.path === path);
  const tabStop = has(focused) ? focused : has(selected) ? selected : rows[0]?.node.path;

  function focus(path: string | undefined) {
    if (path === undefined) return;
    setFocused(path);
    items.current.get(path)?.focus();
  }

  const toggle = (path: string, open: boolean) => setOpened((prev) => ({ ...prev, [path]: open }));

  function onKeyDown(event: React.KeyboardEvent, row: TreeRow, index: number) {
    const { node, expanded, parent } = row;
    const moves: Record<string, () => void> = {
      ArrowDown: () => focus(rows[index + 1]?.node.path),
      ArrowUp: () => focus(rows[index - 1]?.node.path),
      Home: () => focus(rows[0]?.node.path),
      End: () => focus(rows.at(-1)?.node.path),
      ArrowRight: () => {
        if (expanded === false) toggle(node.path, true);
        else if (expanded) focus(rows[index + 1]?.node.path);
      },
      ArrowLeft: () => {
        if (expanded && !matches) toggle(node.path, false);
        else focus(parent);
      },
    };
    const move = moves[event.key];
    if (!move) return;
    event.preventDefault();
    move();
  }

  return (
    <Stack gap="snug" align="stretch" minWidth="none">
      {many && (
        <Stack gap="tight" paddingInline="snug" paddingTop="snug">
          <Input
            aria-label="Filter files"
            placeholder="Filter files"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
          />
          {matches && (
            <Text size="caption" color="subtle" aria-live="polite">
              {matches.length > MATCH_LIMIT
                ? `${MATCH_LIMIT} of ${matches.length} matches shown`
                : matches.length === 0
                  ? 'No file matches.'
                  : matches.length === 1
                    ? '1 match'
                    : `${matches.length} matches`}
            </Text>
          )}
        </Stack>
      )}
      <Stack gap="none" role="tree" aria-label={label} padding="tight" align="stretch">
        {rows.map((row, index) => {
          const { node, level, expanded } = row;
          const isFile = node.kind === 'file';
          const current = node.path === selected;
          const change = changes?.[node.path]?.status;
          return (
            <Button
              key={node.path}
              ref={(el) => {
                if (el) items.current.set(node.path, el);
                else items.current.delete(node.path);
              }}
              role="treeitem"
              aria-level={level}
              aria-posinset={row.position}
              aria-setsize={row.siblings}
              aria-expanded={expanded}
              aria-selected={isFile ? current : undefined}
              tabIndex={node.path === tabStop ? 0 : -1}
              variant={current ? 'secondary' : 'ghost'}
              size="tile"
              fullWidth
              title={node.path}
              onFocus={() => setFocused(node.path)}
              onKeyDown={(event) => onKeyDown(event, row, index)}
              onClick={() => (isFile ? onSelect(node.path) : toggle(node.path, !expanded))}
            >
              <Stack
                grow
                minWidth="none"
                direction="horizontal"
                align="center"
                gap="snug"
                paddingBlock="tight"
                paddingInline="snug"
                style={{ paddingLeft: `${0.5 + (level - 1) * 1}rem` }}
              >
                {isFile ? (
                  <Stack shrink style={{ width: '0.75rem' }} />
                ) : (
                  <Icon name="chevron-right" size="xs" color="muted" rotate={expanded ? 90 : 0} />
                )}
                <Icon
                  name={isFile ? fileIcon(node.file) : expanded ? 'folder-open' : 'folder'}
                  size="sm"
                  color="muted"
                />
                <Stack grow minWidth="none">
                  <Text
                    as="span"
                    size="supporting"
                    truncate
                    align="start"
                    weight={current ? 'emphasis' : 'regular'}
                  >
                    {node.name}
                  </Text>
                </Stack>
                {change && <ChangeMark status={change} />}
                {isFile && (node.file.script || node.file.executable) && (
                  <Text as="span" size="caption" color="muted">
                    {node.file.script ? 'Script' : 'Executable'}
                  </Text>
                )}
                {/* A changed row says that in place of its size, to leave room for the name. */}
                <Text as="span" size="caption" color="subtle" tabular>
                  {change
                    ? ''
                    : isFile
                      ? formatBytes(node.file.size)
                      : `${plural(node.count, 'file')}, ${formatBytes(node.size)}`}
                </Text>
              </Stack>
            </Button>
          );
        })}
      </Stack>
    </Stack>
  );
}
