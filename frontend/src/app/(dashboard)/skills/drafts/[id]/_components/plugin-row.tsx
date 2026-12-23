'use client';

/** @tier 3 — skills/drafts-scoped. One plugin of a preview, opened on demand. */

import { Anchor, Button, Checkbox, Icon, OrbitalLoader, Stack, Text } from '@keelgate/hades';
import type { SkillDraftPlugin } from '@keelgate/shared/api';
import { plural } from '../../../_components/skill-format';
import { clampLines } from '../../../_components/skill-chips';
import { githubUrl, partLine, shortCommit } from '../../../_types/sources';
import { importable, toggleSkill, WHOLE, type Choice } from '../../../_utils/selection';
import { SkillPreview } from './skill-preview';

interface Props {
  draftId: string;
  githubWebUrl: string;
  plugin: SkillDraftPlugin;
  /** The source's own repository; another one is named. */
  repository?: string;
  choice: Choice | undefined;
  onChoice: (choice: Choice | undefined) => void;
  open: boolean;
  onOpen: (open: boolean) => void;
  error?: string;
  onRetry: () => void;
  showStatus: boolean;
  /** A preview with one entry has nothing to open or close. */
  only: boolean;
}

export function PluginRow({
  draftId,
  githubWebUrl,
  plugin,
  repository,
  choice,
  onChoice,
  open,
  onOpen,
  error,
  onRetry,
  showStatus,
  only,
}: Props) {
  const external =
    plugin.repository && plugin.repository.toLowerCase() !== repository?.toLowerCase();
  const reading = !plugin.read && !plugin.reason && !error && (open || !!choice);
  const meta = [
    ...(plugin.read && plugin.skills.length ? [plural(importable(plugin).length, 'skill')] : []),
    ...(external ? [`from ${plugin.repository}`] : []),
    ...(choice && !choice.whole ? [`${choice.skills.length} chosen`] : []),
  ].join(', ');
  /** What is said of the plugin above its skills. */
  const hasNotes =
    (plugin.repository && plugin.commit) ||
    plugin.warnings.length > 0 ||
    plugin.leftOut.length > 0 ||
    (plugin.plugin && choice?.whole) ||
    plugin.skills.length === 0;
  // A source without plugins has one entry, whose name says nothing a person chose.
  const name = only && !plugin.plugin ? 'All skills' : plugin.name;

  return (
    <Stack data-slot="plugin-row">
      <Stack
        direction="horizontal"
        align="start"
        gap="cozy"
        paddingInline="comfortable"
        paddingBlock="cozy"
      >
        <Checkbox
          aria-label={`Import ${name}`}
          checked={!!choice?.whole}
          indeterminate={choice?.whole === false}
          disabled={!!plugin.reason}
          onChange={() => onChoice(choice?.whole ? undefined : WHOLE)}
        />
        <Stack gap="snug" grow minWidth="none">
          <Text as="span" size="supporting" weight="emphasis">
            {name}
          </Text>
          {plugin.description && (
            <Text size="caption" color="muted" title={plugin.description} style={clampLines(2)}>
              {plugin.description}
            </Text>
          )}
          {meta && (
            <Text size="caption" color="subtle">
              {meta}
            </Text>
          )}
          {plugin.reason && (
            <Text size="caption" color="status-degraded">
              Cannot be imported: {plugin.reason}
            </Text>
          )}
          {error && !open && (
            <Text size="caption" color="status-error">
              Could not be read. Open it to try again.
            </Text>
          )}
        </Stack>
        {reading && <OrbitalLoader size="sm" />}
        {!only && !plugin.reason && (
          <Button
            variant="ghost"
            size="icon-sm"
            aria-expanded={open}
            aria-label={`${open ? 'Hide' : 'Show'} ${name}`}
            onClick={() => onOpen(!open)}
          >
            <Icon name={open ? 'chevron-down' : 'chevron-right'} size="xs" label="" />
          </Button>
        )}
      </Stack>

      {open && !plugin.reason && (
        <Stack style={{ borderTop: '1px solid var(--color-border-subtle)' }}>
          {error ? (
            <Stack gap="snug" align="start" padding="comfortable">
              <Text size="supporting" color="status-error">
                {error}
              </Text>
              <Button variant="outline" size="sm" onClick={onRetry}>
                Try again
              </Button>
            </Stack>
          ) : !plugin.read ? (
            <Stack padding="comfortable">
              <Text size="supporting" color="muted">
                Reading the skills…
              </Text>
            </Stack>
          ) : (
            <>
              {hasNotes && (
                <Stack gap="snug" paddingInline="comfortable" paddingBlock="cozy">
                  {plugin.repository && plugin.commit && (
                    <Text size="caption" color="muted">
                      <Anchor
                        href={githubUrl(githubWebUrl, plugin.repository, plugin.commit)}
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        Read the files on GitHub
                      </Anchor>
                      , at {shortCommit(plugin.commit)}
                    </Text>
                  )}
                  {plugin.warnings.map((warning) => (
                    <Text key={warning} size="caption" color="status-degraded">
                      {warning}
                    </Text>
                  ))}
                  {plugin.leftOut.length > 0 && (
                    <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                      Not imported: {plugin.leftOut.map(partLine).join('; ')}
                    </Text>
                  )}
                  {plugin.plugin && choice?.whole && (
                    <Checkbox
                      checked={choice.bundle}
                      onChange={(bundle) => onChoice({ whole: true, bundle })}
                    >
                      <Text as="span" size="supporting">
                        Make a bundle of this plugin
                      </Text>
                    </Checkbox>
                  )}
                  {plugin.skills.length === 0 && (
                    <Text size="supporting" color="muted">
                      This plugin has no skill.
                    </Text>
                  )}
                </Stack>
              )}
              {plugin.skills.map((skill, i) => (
                <Stack
                  key={skill.path}
                  {...((hasNotes || i > 0) && {
                    style: { borderTop: '1px solid var(--color-border-subtle)' },
                  })}
                >
                  <SkillPreview
                    draftId={draftId}
                    plugin={plugin.name}
                    skill={skill}
                    showStatus={showStatus}
                    selection={{
                      checked:
                        !skill.problem &&
                        skill.status !== 'removed' &&
                        (choice?.whole === true || !!choice?.skills.includes(skill.path)),
                      onToggle: () => onChoice(toggleSkill(plugin, choice, skill.path)),
                    }}
                  />
                </Stack>
              ))}
            </>
          )}
        </Stack>
      )}
    </Stack>
  );
}
