'use client';

/** @tier 3 — skills/drafts-scoped. One skill of a preview: what it holds and what is wrong with it. */

import { useState } from 'react';
import { Badge, Button, Checkbox, Icon, Stack, Text } from '@keelgate/hades';
import type { SkillDraftSkill } from '@keelgate/shared/api';
import { FileDiff } from '../../../_components/file-diff';
import { formatBytes, plural } from '../../../_components/skill-format';
import { clampLines } from '../../../_components/skill-chips';
import { DraftFiles } from './draft-files';

const STATUS_LABEL = {
  new: 'New',
  changed: 'Changed',
  unchanged: 'Unchanged',
  removed: 'Removed',
} as const;

interface Props {
  draftId: string;
  /** The name of the plugin the skill is in. */
  plugin: string;
  skill: SkillDraftSkill;
  /** Left out where the skill cannot be chosen on its own, as in an update. */
  selection?: { checked: boolean; onToggle: () => void };
  /** Says whether the skill is new or changed, where the source may hold it already. */
  showStatus: boolean;
  /** Whether the changed lines are open at first. */
  openChanges?: boolean;
}

export function SkillPreview({
  draftId,
  plugin,
  skill,
  selection,
  showStatus,
  openChanges = false,
}: Props) {
  const [open, setOpen] = useState(openChanges);
  const removed = skill.status === 'removed';
  const title = skill.title || skill.name || skill.path;
  const size = skill.files.reduce((sum, f) => sum + f.size, 0);
  const changed = skill.changes.length > 0;
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="cozy"
      paddingInline="comfortable"
      paddingBlock="cozy"
      data-slot="skill-preview"
    >
      {selection && (
        <Checkbox
          aria-label={title}
          checked={selection.checked}
          onChange={selection.onToggle}
          disabled={!!skill.problem || removed}
        />
      )}
      <Stack gap="snug" grow minWidth="none">
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text as="span" size="supporting" weight="emphasis">
            {title}
          </Text>
          <Text as="span" size="caption" color="subtle" mono style={{ overflowWrap: 'anywhere' }}>
            {skill.path}
          </Text>
          {showStatus && skill.status && (
            <Badge variant={skill.status === 'unchanged' ? 'dim' : 'secondary'} size="sm">
              {STATUS_LABEL[skill.status]}
            </Badge>
          )}
        </Stack>
        {skill.description && (
          <Text size="caption" color="muted" title={skill.description} style={clampLines(3)}>
            {skill.description}
          </Text>
        )}
        {skill.problem && (
          <Text size="caption" color="status-error">
            Cannot be imported: {skill.problem}
          </Text>
        )}
        {skill.warnings.map((warning) => (
          <Text key={warning} size="caption" color="status-degraded">
            {warning}
          </Text>
        ))}
        {skill.scripts.length > 0 && (
          <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
            <Stack shrink={false}>
              <Icon name="terminal" size="2xs" label="" />
            </Stack>
            <Text size="caption" style={{ overflowWrap: 'anywhere', minWidth: 0 }}>
              Scripts the agent may run:{' '}
              <Text as="span" size="caption" mono>
                {skill.scripts.join(', ')}
              </Text>
            </Text>
          </Stack>
        )}
        {skill.omitted.length > 0 && (
          <Text size="caption" color="subtle" style={{ overflowWrap: 'anywhere' }}>
            Left out: {skill.omitted.map((o) => `${o.path} (${o.reason})`).join(', ')}
          </Text>
        )}
        {(skill.files.length > 0 || changed) && (
          <Stack direction="horizontal">
            <Button
              variant="muted"
              size="xs"
              aria-expanded={open}
              aria-label={`${changed ? 'Changes' : 'Files'} of ${title}`}
              onClick={() => setOpen((v) => !v)}
            >
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" label="" />
              {changed
                ? plural(skill.changes.length, 'changed file')
                : `${plural(skill.files.length, 'file')}, ${formatBytes(size)}`}
            </Button>
          </Stack>
        )}
        {open && (
          <Stack gap="snug" align="stretch">
            {skill.changes.map((change) => (
              <FileDiff
                key={change.path}
                change={change}
                executable={!!skill.files.find((f) => f.path === change.path)?.executable}
              />
            ))}
            {/* The changed lines are not the whole skill, so every file stays in reach. */}
            {changed && skill.files.length > 0 && (
              <Text size="caption" color="subtle">
                All files
              </Text>
            )}
            <DraftFiles draftId={draftId} plugin={plugin} skill={skill.path} files={skill.files} />
          </Stack>
        )}
      </Stack>
    </Stack>
  );
}
