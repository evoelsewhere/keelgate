'use client';

/**
 * @tier 3 — catalogs/drafts-scoped. What an update does to one plugin: first what changed (parts, files,
 * skills, server addresses), then the programs to accept again.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';
import { Anchor, Card, Stack, Text, type StatusDotProps } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PluginDetail, SkillDraft, SkillDraftPlugin } from '@keelgate/shared/api';
import { FileDiff } from '../../../_components/file-diff';
import { kindName } from '../../../_components/plugin-words';
import { HOOK_WARNING } from '../../../_components/runs-in';
import { StateLine } from '../../../_components/state-line';
import { fetchPlugin } from '../../../_services/plugins-api';
import { endingAcceptances, movedServers, partChanges } from '../../../_utils/plugin-changes';
import { isProgram } from '../../../plugins/[source]/[plugin]/_components/plugin-words';
import { PreviewSection } from './plugin-preview';
import { hasHook, ProgramChoice, ProgramList } from './program-choice';
import { SkillPreview } from './skill-preview';

/** Above this many changed files, they start as a list to open. */
const OPEN_UP_TO = 10;

/** The plugin as it is now; null while it is read, and when it cannot be. */
function useCurrent(source: string, name: string, wanted: boolean) {
  const [current, setCurrent] = useState<PluginDetail | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let mounted = true;
    if (!wanted) return;
    void fetchPlugin(source, name).then((res) => {
      if (!mounted) return;
      if (res.error) setFailed(true);
      else setCurrent(res.data);
    });
    return () => {
      mounted = false;
    };
  }, [source, name, wanted]);
  return { current, failed };
}

const DOT: Record<'added' | 'changed' | 'removed', StatusDotProps['status']> = {
  added: 'healthy',
  changed: 'pending',
  removed: 'muted',
};
const WORD = { added: 'Added', changed: 'Changed', removed: 'Removed' } as const;

interface Props {
  draft: SkillDraft;
  plugin: SkillDraftPlugin;
  accepted: readonly string[];
  onAccept: (id: string, accept: boolean) => void;
  refused?: string | undefined;
  openChanges: boolean;
}

export function UpdatePlugin({ draft, plugin, accepted, onAccept, refused, openChanges }: Props) {
  const whole = plugin.plugin && !!plugin.components;
  const { current, failed } = useCurrent(draft.source.slug, plugin.name, whole);
  const parts = whole && (current || failed) ? partChanges(current, plugin) : [];
  const ending = endingAcceptances(current, plugin);
  const moved = movedServers(current, plugin);
  const programs = (plugin.components ?? []).filter(
    (c) => isProgram(c) && c.acceptance && !c.acceptance.accepted,
  );
  const gone = (current?.components ?? []).filter(
    (c) => ending.has(c.id) && !plugin.components?.some((n) => n.id === c.id),
  );
  const paths = new Set((plugin.files ?? []).map((f) => f.path));
  const changes = plugin.changes ?? [];
  const skills = plugin.skills.filter((s) => s.status !== 'unchanged');
  const bundles = current?.bundles ?? [];
  const versions =
    current?.version && plugin.version && current.version !== plugin.version
      ? `version ${current.version} to ${plugin.version}`
      : plugin.version && `version ${plugin.version}`;

  return (
    <Stack gap="comfortable" align="stretch" minWidth="none">
      <Stack gap="tight">
        <Stack direction="horizontal" align="baseline" gap="snug" wrap>
          <Text weight="strong" role="heading" aria-level={2}>
            {plugin.plugin ? plugin.title || plugin.name : 'Skills'}
          </Text>
          {versions && (
            <Text as="span" size="caption" color="subtle" tabular>
              {versions}
            </Text>
          )}
        </Stack>
        {bundles.length > 0 && (
          <Text size="supporting" color="muted">
            Agents with the {bundles.length === 1 ? 'bundle' : 'bundles'}{' '}
            {bundles.map((b, i) => (
              <Text as="span" size="supporting" key={b.slug}>
                {i > 0 && ', '}
                <Anchor asChild>
                  <Link href={APP_ROUTES.catalogs.bundle(b.slug)}>{b.name}</Link>
                </Anchor>
              </Text>
            ))}{' '}
            get this version.
          </Text>
        )}
        {plugin.warnings.map((warning) => (
          <StateLine key={warning} status="degraded">
            {warning}
          </StateLine>
        ))}
        {failed && (
          <StateLine status="degraded">
            The plugin as it is now could not be read, so removed parts and ending acceptances are
            not listed.
          </StateLine>
        )}
        {gone.map((part) => (
          <StateLine key={part.id} status="degraded">
            {part.name} was accepted and is removed, so it stops running.
          </StateLine>
        ))}
      </Stack>

      {parts.length > 0 && (
        <PreviewSection level={3} title="Parts">
          <Card column divide>
            {parts.map(({ status, part }) => (
              <Stack
                key={part.id}
                direction="horizontal"
                align="baseline"
                justify="between"
                gap="cozy"
                paddingInline="comfortable"
                paddingBlock="snug"
              >
                <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none" wrap>
                  <Text as="span" size="supporting" style={{ overflowWrap: 'anywhere' }}>
                    {part.name}
                  </Text>
                  <Text as="span" size="caption" color="subtle">
                    {kindName(part.kind)}
                  </Text>
                </Stack>
                <Stack shrink={false}>
                  <StateLine status={DOT[status]}>{WORD[status]}</StateLine>
                </Stack>
              </Stack>
            ))}
          </Card>
        </PreviewSection>
      )}

      {moved.length > 0 && (
        <PreviewSection
          level={3}
          title="Server addresses"
          note="A connected MCP server keeps what was saved until someone reviews it on the plugin's page."
        >
          <Card column divide>
            {moved.map((server) => (
              <Stack key={server.name} gap="tight" paddingInline="comfortable" paddingBlock="cozy">
                <Text size="supporting" weight="emphasis">
                  {server.name}
                </Text>
                {[
                  ['Now', server.from],
                  ['After', server.to],
                ].map(([label, address]) => {
                  const { url, headers } = address as typeof server.from;
                  return (
                    <Text
                      key={label as string}
                      size="caption"
                      mono
                      style={{ overflowWrap: 'anywhere' }}
                    >
                      {label as string}: {url}
                      {headers?.length ? `, sends ${headers.map((h) => h.name).join(', ')}` : ''}
                    </Text>
                  );
                })}
              </Stack>
            ))}
          </Card>
        </PreviewSection>
      )}

      {changes.length > 0 && (
        <PreviewSection level={3} title={`Plugin files (${changes.length})`}>
          {changes.length > OPEN_UP_TO && !openChanges ? (
            <Text size="caption" color="subtle">
              {changes.map((c) => c.path).join(', ')}
            </Text>
          ) : null}
          {changes.map((change) => (
            <FileDiff
              key={change.path}
              change={change}
              executable={!!plugin.files?.find((f) => f.path === change.path)?.executable}
            />
          ))}
        </PreviewSection>
      )}

      {skills.length > 0 && (
        <PreviewSection level={3} title="Skills">
          <Card column divide>
            {skills.map((skill) => (
              <SkillPreview
                key={skill.path}
                draftId={draft.id}
                plugin={plugin.name}
                skill={skill}
                showStatus
                openChanges={openChanges}
              />
            ))}
          </Card>
        </PreviewSection>
      )}

      {programs.length > 0 && (
        <PreviewSection
          level={3}
          title="Programs"
          note={`An update ends every acceptance of the plugin. Read a command again to accept it in the same step.${hasHook(programs) ? ` ${HOOK_WARNING}` : ''}`}
        >
          <ProgramList
            parts={programs}
            render={(part) => (
              <ProgramChoice
                key={part.id}
                draftId={draft.id}
                plugin={plugin.name}
                part={part}
                files={paths}
                options={plugin.options}
                accepted={accepted.includes(part.id)}
                onAccept={(on) => onAccept(part.id, on)}
                refused={refused}
                ends={ending.has(part.id)}
                changes={changes}
              />
            )}
          />
        </PreviewSection>
      )}
    </Stack>
  );
}
