'use client';

/**
 * @tier 3 — catalogs-scoped. The files of a skill, a plugin or a preview: the folder tree beside the
 * open file. Below `md` the tree is the view and a file opens over it.
 *
 * Give it a `key` when the folder it shows changes: it keeps what it has read.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Button, Card, Icon, Stack, Text } from '@keelgate/hades';
import { useIsWide, useMinWidth } from '@keelgate/components';
import type { SkillFile, SkillFileEntry, SkillReference } from '@keelgate/shared/api';
import type { FetchResult } from '../../_services/skills-api';
import type { SkillsLoadError } from '../../_types';
import { formatBytes, plural } from '../skill-format';
import { FileContent } from './file-content';
import { FileTree } from './file-tree';
import type { FileChange } from './types';

export type { FileChange } from './types';
export { useSelectedFile, type SelectedFile } from './use-selected-file';

export interface FileBrowserProps {
  /** Every file, the entry file (SKILL.md) included. */
  files: SkillFileEntry[];
  /** Reads one file. Called once for each file a person opens. */
  loadFile: (path: string, signal: AbortSignal) => Promise<FetchResult<SkillFile>>;
  selected: string | undefined;
  onSelect: (path: string | undefined, line?: number) => void;
  /** Names the tree, as "Files of Code Review". */
  label: string;
  /** Open on a wide screen when nothing is selected; else SKILL.md, README.md or the first file. */
  defaultPath?: string | undefined;
  /** A line of the selected file to show in its source. */
  line?: number | undefined;
  /** Files already read, by path. */
  initial?: Record<string, SkillFile>;
  /** What a preview changes, by path. A removed file may be left out of `files`. */
  changes?: Record<string, FileChange>;
  references?: SkillReference[] | undefined;
  /** Offered where a file cannot be shown. */
  download?: React.ReactNode;
}

const PANE = { maxHeight: 'min(75vh, 46rem)' } as const;

export function FileBrowser(props: FileBrowserProps) {
  const { files, loadFile, selected, onSelect, label, line, initial, changes } = props;
  const wide = useIsWide();
  // Below `lg` the two panes are close; the tree gives the file more of them.
  const roomy = useMinWidth(1024);
  const all = useMemo(() => {
    const listed = new Set(files.map((f) => f.path));
    const removed = Object.entries(changes ?? {})
      .filter(([path, change]) => change.status === 'removed' && !listed.has(path))
      .map(([path]) => ({ path, size: 0 }));
    return [...files, ...removed];
  }, [files, changes]);
  const paths = useMemo(() => new Set(all.map((f) => f.path)), [all]);

  const fallback =
    props.defaultPath ?? ['SKILL.md', 'README.md'].find((path) => paths.has(path)) ?? all[0]?.path;
  const path = selected ?? (wide ? fallback : undefined);
  const entry = all.find((f) => f.path === path);

  const [loaded, setLoaded] = useState<Record<string, SkillFile>>({});
  const [failures, setFailures] = useState<Record<string, SkillsLoadError | undefined>>({});
  const pending = useRef(new Set<string>());
  const controller = useRef<AbortController | null>(null);
  const file = path === undefined ? undefined : (initial?.[path] ?? loaded[path]);
  const removed = path !== undefined && changes?.[path]?.status === 'removed';

  // Leaving cancels the reads in flight.
  useEffect(() => {
    const current = new AbortController();
    const inFlight = pending.current;
    controller.current = current;
    return () => {
      current.abort();
      inFlight.clear();
    };
  }, []);

  const read = useCallback(
    (target: string) => {
      const signal = controller.current?.signal;
      if (!signal || pending.current.has(target)) return;
      pending.current.add(target);
      void loadFile(target, signal).then((result) => {
        if (signal.aborted) return;
        pending.current.delete(target);
        if (result.data) setLoaded((prev) => ({ ...prev, [target]: result.data }));
        else setFailures((prev) => ({ ...prev, [target]: result.error }));
      });
    },
    [loadFile],
  );

  const wanted = entry && !file && !removed ? entry.path : undefined;
  const failed = wanted ? failures[wanted] : undefined;
  useEffect(() => {
    if (wanted && !failed) read(wanted);
  }, [wanted, failed, read]);

  const tree = (
    <FileTree
      files={all}
      selected={path}
      onSelect={(next) => onSelect(next)}
      changes={changes}
      label={label}
    />
  );
  const content = entry ? (
    <FileContent
      key={entry.path}
      entry={entry}
      file={file}
      failure={failures[entry.path]}
      // Clearing the failure makes the file wanted again.
      onRetry={() => setFailures((prev) => ({ ...prev, [entry.path]: undefined }))}
      files={paths}
      onOpen={onSelect}
      line={line}
      change={changes?.[entry.path]}
      references={props.references}
      download={props.download}
    />
  ) : (
    <Stack padding="comfortable">
      <Text size="supporting" color="muted">
        There is no file at {path}.
      </Text>
    </Stack>
  );
  const summary = `${plural(files.length, 'file')}, ${formatBytes(
    files.reduce((sum, f) => sum + f.size, 0),
  )}`;

  if (all.length === 0) {
    return (
      <Text size="supporting" color="muted">
        No files.
      </Text>
    );
  }

  if (!wide) {
    return (
      <Card>
        {path === undefined ? (
          <Stack gap="none" align="stretch">
            <Stack paddingInline="cozy" paddingTop="cozy">
              <Text size="caption" color="subtle" tabular>
                {summary}
              </Text>
            </Stack>
            {tree}
          </Stack>
        ) : (
          <Stack gap="none" align="stretch" minWidth="none">
            <Stack direction="horizontal" paddingInline="snug" paddingTop="snug">
              <Button variant="ghost" size="sm" autoFocus onClick={() => onSelect(undefined)}>
                <Icon name="arrow-left" size="xs" />
                All files
              </Button>
            </Stack>
            {content}
          </Stack>
        )}
      </Card>
    );
  }

  return (
    <Card>
      <Stack direction="horizontal" gap="none" align="stretch" minWidth="none">
        <Stack
          gap="none"
          shrink
          align="stretch"
          overflowY="auto"
          style={{
            ...PANE,
            width: roomy ? '19rem' : '17rem',
            boxShadow: '1px 0 0 var(--color-border-subtle)',
          }}
        >
          <Stack paddingInline="cozy" paddingTop="cozy">
            <Text size="caption" color="subtle" tabular>
              {summary}
            </Text>
          </Stack>
          {tree}
        </Stack>
        <Stack gap="none" grow minWidth="none" overflowY="auto" style={PANE} align="stretch">
          {content}
        </Stack>
      </Stack>
    </Card>
  );
}
