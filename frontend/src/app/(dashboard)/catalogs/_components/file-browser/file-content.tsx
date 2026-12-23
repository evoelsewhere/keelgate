'use client';

/** @tier 3 — catalogs-scoped. The open file: its path and facts, then what it holds. */

import { useState } from 'react';
import Image from 'next/image';
import {
  Breadcrumbs,
  Button,
  CopyButton,
  Icon,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import type { SkillFile, SkillFileEntry, SkillReference } from '@keelgate/shared/api';
import type { SkillsLoadError } from '../../_types';
import { LoadErrorAlert } from '../load-error-alert';
import { formatBytes } from '../skill-format';
import { CodeView } from './code-view';
import { ChangeMark } from './file-tree';
import { languageOf } from './highlight';
import { MarkdownView } from './markdown-view';
import type { FileChange } from './types';

/** Longer Markdown opens as source: drawing it all would hold the page. */
const RENDER_LIMIT = 100_000;

type View = 'rendered' | 'source' | 'changes';

const isMarkdown = (path: string) => /\.(md|mdc|markdown)$/i.test(path);

function Picture({ path, file }: { path: string; file: SkillFile }) {
  const [size, setSize] = useState<string>();
  return (
    <Stack gap="snug" align="center" padding="comfortable">
      <Stack
        align="center"
        justify="center"
        padding="comfortable"
        style={{
          background: 'var(--color-surface-elevated)',
          borderRadius: 6,
          alignSelf: 'stretch',
        }}
      >
        {/* A data address: the picture is drawn, and an SVG's scripts never run. */}
        <Image
          unoptimized
          src={`data:${file.mediaType};base64,${file.content}`}
          alt={path}
          width={640}
          height={480}
          onLoad={(event) => {
            const { naturalWidth, naturalHeight } = event.currentTarget;
            setSize(`${naturalWidth} x ${naturalHeight} px`);
          }}
          style={{ width: 'auto', height: 'auto', maxWidth: '100%', maxHeight: '32rem' }}
        />
      </Stack>
      {size && (
        <Text size="caption" color="subtle" tabular>
          {size}
        </Text>
      )}
    </Stack>
  );
}

function Unshown({
  title,
  note,
  action,
}: {
  title: string;
  note: string;
  action?: React.ReactNode;
}) {
  return (
    <Stack gap="snug" align="center" padding="spacious" textAlign="center">
      <Icon name="file" size="lg" color="muted" />
      <Text size="supporting" weight="emphasis">
        {title}
      </Text>
      <Text size="supporting" color="muted">
        {note}
      </Text>
      {action}
    </Stack>
  );
}

export interface FileContentProps {
  entry: SkillFileEntry;
  file: SkillFile | undefined;
  failure: SkillsLoadError | undefined;
  onRetry: () => void;
  files: Set<string>;
  onOpen: (path: string, line?: number) => void;
  line: number | undefined;
  change?: FileChange | undefined;
  references?: SkillReference[] | undefined;
  download?: React.ReactNode;
}

export function FileContent(props: FileContentProps) {
  const { entry, file, failure, onRetry, files, onOpen, line, change, references } = props;
  const { path } = entry;
  const markdown = isMarkdown(path);
  const type = file?.type ?? entry.type ?? 'text';
  const picture = file?.encoding === 'base64' && file.mediaType?.startsWith('image/');
  const text = file && !file.tooLarge && type !== 'binary' && !file.encoding;
  const removed = change?.status === 'removed';

  const [chosen, setView] = useState<View>();
  const fallback: View = change?.diff
    ? 'changes'
    : markdown && entry.size <= RENDER_LIMIT
      ? 'rendered'
      : 'source';
  const view = line !== undefined ? 'source' : (chosen ?? fallback);

  const views = [
    ...(change?.diff && !removed ? [{ value: 'changes', label: 'Changes' }] : []),
    ...(markdown && text ? [{ value: 'rendered', label: 'Rendered' }] : []),
    ...((markdown || change?.diff) && text && !removed
      ? [{ value: 'source', label: 'Source' }]
      : []),
  ];
  const broken = (references ?? []).filter((r) => r.from === path && r.status !== 'ok');
  const parts = path.split('/');

  return (
    <Stack gap="none" align="stretch" minWidth="none">
      <Stack
        gap="snug"
        paddingInline="comfortable"
        paddingBlock="cozy"
        style={{ boxShadow: '0 1px 0 var(--color-border-subtle)' }}
      >
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <Stack minWidth="none" style={{ overflowWrap: 'anywhere' }}>
            <Breadcrumbs aria-label="Path of the file" items={parts.map((label) => ({ label }))} />
          </Stack>
          <Stack direction="horizontal" align="center" gap="snug">
            {views.length > 1 && (
              <SegmentedControl
                aria-label="File view"
                value={view}
                onChange={(value) => {
                  setView(value as View);
                  if (line !== undefined) onOpen(path);
                }}
                options={views}
              />
            )}
            {text && <CopyButton value={file.content} label={`Copy ${path}`} />}
          </Stack>
        </Stack>
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text size="caption" color="subtle" tabular>
            {[
              formatBytes(entry.size),
              type === 'image' ? 'Image' : type === 'binary' ? 'Binary' : 'Text',
              ...(entry.script ? ['Script'] : []),
              ...(entry.executable ? ['Executable'] : []),
            ].join(', ')}
          </Text>
          {change && <ChangeMark status={change.status} />}
        </Stack>
        {broken.map((reference) => (
          <Stack
            key={`${reference.path}:${reference.line}`}
            direction="horizontal"
            align="start"
            gap="snug"
          >
            <Icon name="triangle-alert" size="xs" color="status-degraded" label="" />
            <Stack direction="horizontal" align="baseline" gap="snug" wrap grow minWidth="none">
              <Text size="caption" style={{ overflowWrap: 'anywhere' }}>
                Line {reference.line} names {reference.path},{' '}
                {reference.status === 'outside'
                  ? 'which is outside the folder.'
                  : 'which is not there.'}
              </Text>
              <Button variant="ghost" size="xs" onClick={() => onOpen(path, reference.line)}>
                Show line {reference.line}
              </Button>
            </Stack>
          </Stack>
        ))}
      </Stack>

      {view === 'changes' || removed ? (
        <Stack padding="comfortable">
          {change?.diff ?? (
            <Text size="supporting" color="muted">
              This file is removed.
            </Text>
          )}
        </Stack>
      ) : failure ? (
        <Stack padding="comfortable">
          <LoadErrorAlert
            {...(failure.status !== 502 && { title: 'This file could not be read.' })}
            error={failure}
            onRetry={onRetry}
          />
        </Stack>
      ) : !file ? (
        <Stack role="status" aria-label="Loading the file" gap="snug" padding="comfortable">
          <Skeleton shape="line" width="half" />
          <Skeleton shape="line" width="full" />
          <Skeleton shape="block" width="full" size="xl" />
        </Stack>
      ) : file.tooLarge ? (
        <Unshown
          title={`Too large to show: ${formatBytes(entry.size)}`}
          note="An agent gets the whole file."
          action={props.download}
        />
      ) : picture ? (
        <Picture path={path} file={file} />
      ) : !text ? (
        <Unshown
          title={`Binary file, ${formatBytes(entry.size)}`}
          note="It cannot be shown as text. An agent gets it as it is."
          action={props.download}
        />
      ) : file.content === '' ? (
        <Unshown title="This file is empty." note="" />
      ) : view === 'rendered' ? (
        <MarkdownView path={path} content={file.content} files={files} onOpen={onOpen} />
      ) : (
        <>
          {markdown && entry.size > RENDER_LIMIT && (
            <Stack paddingInline="comfortable" paddingTop="snug">
              <Text size="caption" color="subtle">
                A long file opens as source.
              </Text>
            </Stack>
          )}
          <CodeView content={file.content} language={languageOf(path, file.content)} line={line} />
        </>
      )}
    </Stack>
  );
}
