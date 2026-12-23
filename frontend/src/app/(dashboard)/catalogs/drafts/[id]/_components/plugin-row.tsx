'use client';

/**
 * @tier 3 — catalogs/drafts-scoped. One plugin of a preview: a card to choose it, and below it, when
 * opened, what it holds.
 */

import { Anchor, Button, Card, Checkbox, Icon, OrbitalLoader, Stack, Text } from '@keelgate/hades';
import type { SkillDraftPlugin } from '@keelgate/shared/api';
import { holdsLine, type PartKind } from '../../../_components/plugin-words';
import { clampLines } from '../../../_components/skill-chips';
import { StateLine } from '../../../_components/state-line';
import { plural } from '../../../_components/skill-format';
import { githubUrl, partLine, shortCommit } from '../../../_types/sources';
import {
  hasUsableParts,
  importable,
  toggleSkill,
  WHOLE,
  type Choice,
} from '../../../_utils/selection';
import { PluginPreview, PreviewSection, type ProgramChoices } from './plugin-preview';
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
  programs: ProgramChoices;
}

/** "2 skills, 1 command, 1 server". */
function holds(plugin: SkillDraftPlugin): string {
  const counts: Partial<Record<PartKind, number>> = {};
  const skills = importable(plugin).length;
  if (skills) counts.skill = skills;
  for (const part of plugin.components ?? []) counts[part.kind] = (counts[part.kind] ?? 0) + 1;
  return holdsLine(counts);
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
  programs,
}: Props) {
  const external =
    plugin.repository && plugin.repository.toLowerCase() !== repository?.toLowerCase();
  const reading = !plugin.read && !plugin.reason && !error && (open || !!choice);
  const meta = [
    ...(plugin.read && holds(plugin) ? [holds(plugin)] : []),
    ...(plugin.version ? [`version ${plugin.version}`] : []),
    ...(external ? [`from ${plugin.repository}`] : []),
    ...(choice && !choice.whole ? [`${plural(choice.skills.length, 'skill')} chosen`] : []),
  ].join(', ');
  const waiting = (plugin.components ?? []).filter((c) => c.acceptance && !c.acceptance.accepted);
  // A source without plugins has one entry, whose name says nothing a person chose.
  const name = only && !plugin.plugin ? 'All skills' : plugin.title || plugin.name;
  const empty = plugin.read && importable(plugin).length === 0 && !hasUsableParts(plugin);
  const otherParts = (plugin.components?.length ?? 0) > 0;
  const hasNotes =
    open &&
    plugin.read &&
    !error &&
    !!(
      (plugin.repository && plugin.commit) ||
      plugin.warnings.length ||
      (!otherParts && plugin.leftOut.length) ||
      (plugin.plugin && choice?.whole)
    );

  const skills = (
    <PreviewSection
      title="Skills"
      {...(plugin.plugin &&
        choice &&
        !choice.whole &&
        otherParts && {
          note: "You chose single skills, so the plugin's other parts are not imported: no commands, rules, hooks or servers.",
        })}
    >
      {plugin.skills.length === 0 ? (
        <Text size="caption" color="muted">
          This plugin has no skill.
        </Text>
      ) : (
        <Card column divide>
          {plugin.skills.map((skill) => (
            <SkillPreview
              key={skill.path}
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
          ))}
        </Card>
      )}
    </PreviewSection>
  );

  return (
    <Stack gap="comfortable" align="stretch" minWidth="none" data-slot="plugin-row">
      <Card>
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
            disabled={!!plugin.reason || empty}
            onChange={() => onChoice(choice?.whole ? undefined : WHOLE)}
          />
          <Stack gap="tight" grow minWidth="none">
            <Text
              as="span"
              size="supporting"
              weight="emphasis"
              style={{ overflowWrap: 'anywhere' }}
            >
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
            {waiting.length > 0 && (
              <StateLine status="degraded">{plural(waiting.length, 'program')} to accept</StateLine>
            )}
            {plugin.reason && (
              <StateLine status="error">Cannot be imported: {plugin.reason}</StateLine>
            )}
            {empty && !plugin.reason && (
              <StateLine status="muted">Nothing in it can be imported.</StateLine>
            )}
            {error && !open && (
              <StateLine status="error">Could not be read. Open it to try again.</StateLine>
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
        {hasNotes && (
          <Stack
            gap="snug"
            paddingInline="comfortable"
            paddingBlock="cozy"
            style={{ boxShadow: '0 -1px 0 var(--color-border-subtle)' }}
          >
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
              <StateLine key={warning} status="degraded">
                {warning}
              </StateLine>
            ))}
            {!otherParts && plugin.leftOut.length > 0 && (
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
          </Stack>
        )}
      </Card>

      {open && !plugin.reason && (
        // A rail down the side ties what is opened to the plugin's row above it.
        <Stack
          align="stretch"
          minWidth="none"
          style={{
            marginInlineStart: '0.75rem',
            paddingInlineStart: 'clamp(0.5rem, 2vw, 1.25rem)',
            paddingBlockEnd: '1.5rem',
            boxShadow: 'inset 1px 0 0 var(--color-border-subtle)',
          }}
        >
          {error ? (
            <Stack gap="snug" align="start">
              <Text size="supporting" color="status-error">
                {error}
              </Text>
              <Button variant="outline" size="sm" onClick={onRetry}>
                Try again
              </Button>
            </Stack>
          ) : !plugin.read ? (
            <Text size="supporting" color="muted">
              Reading the plugin…
            </Text>
          ) : (
            <Stack gap="comfortable" align="stretch" minWidth="none">
              <PluginPreview
                draftId={draftId}
                plugin={plugin}
                choices={{
                  ...programs,
                  refused:
                    programs.refused ??
                    (choice?.whole ? undefined : 'Choose the whole plugin to accept its programs.'),
                }}
                skills={skills}
              />
            </Stack>
          )}
        </Stack>
      )}
    </Stack>
  );
}
