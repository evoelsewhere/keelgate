'use client';

/**
 * @tier 3 — skills/drafts-scoped. The files of a previewed skill. A row opens its text in place, as
 * plain text: nothing in it is rendered, so what is read is what an agent gets.
 */

import { useState } from 'react';
import { Button, CodeBlock, Icon, Skeleton, Stack, Text } from '@keelgate/hades';
import type { SkillFileSize } from '@keelgate/shared/api';
import { LoadErrorAlert } from '../../../_components/load-error-alert';
import { formatBytes } from '../../../_components/skill-format';
import { fetchDraftFile } from '../../../_services/sources-api';
import type { SkillsLoadError } from '../../../_types';

interface Where {
  draftId: string;
  plugin: string;
  skill: string;
}

export function DraftFiles({ files, ...where }: Where & { files: SkillFileSize[] }) {
  return (
    <Stack gap="tight" align="stretch">
      {files.map((file) => (
        <DraftFile key={file.path} file={file} {...where} />
      ))}
    </Stack>
  );
}

type Load =
  | { status: 'idle' | 'loading' }
  | { status: 'error'; error: SkillsLoadError }
  | { status: 'ready'; content: string };

function DraftFile({ file, draftId, plugin, skill }: Where & { file: SkillFileSize }) {
  const [open, setOpen] = useState(false);
  const [load, setLoad] = useState<Load>({ status: 'idle' });

  async function read() {
    setLoad({ status: 'loading' });
    const res = await fetchDraftFile(draftId, plugin, skill, file.path);
    setLoad(
      res.error
        ? { status: 'error', error: res.error }
        : { status: 'ready', content: res.data.content },
    );
  }

  function toggle() {
    setOpen(!open);
    if (!open && (load.status === 'idle' || load.status === 'error')) void read();
  }

  return (
    <Stack gap="tight" align="stretch" minWidth="none">
      <Button variant="ghost" size="tile" fullWidth aria-expanded={open} onClick={toggle}>
        <Stack
          grow
          direction="horizontal"
          align="center"
          gap="snug"
          paddingBlock="tight"
          minWidth="none"
        >
          <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" label="" />
          <Text as="span" size="caption" mono truncate="start" title={file.path}>
            {file.path}
          </Text>
          <Stack shrink={false}>
            <Text as="span" size="caption" color="subtle">
              {formatBytes(file.size)}
              {file.executable && ', can be run'}
            </Text>
          </Stack>
        </Stack>
      </Button>
      {open &&
        (load.status === 'error' ? (
          <LoadErrorAlert
            title="This file could not be read."
            error={load.error}
            onRetry={() => void read()}
          />
        ) : load.status !== 'ready' ? (
          <Stack role="status" aria-label={`Loading ${file.path}`}>
            <Skeleton shape="block" width="full" />
          </Stack>
        ) : load.content === '' ? (
          <Text size="caption" color="muted">
            This file is empty.
          </Text>
        ) : (
          <Stack maxHeight="scroll-lg" overflow="auto">
            <CodeBlock text={load.content} wrap density="compact" />
          </Stack>
        ))}
    </Stack>
  );
}
