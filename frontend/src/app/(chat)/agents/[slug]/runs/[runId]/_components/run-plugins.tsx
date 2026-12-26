'use client';

/**
 * @tier 3 — chat/runs-scoped. The plugins a run started with: those of the catalog and those its
 * repositories brought, each with its parts by what became of them.
 */

import { Children, useState } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
  StatusDot,
  Text,
  type StatusDotProps,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunPlugin, RunPluginPart } from '@keelgate/shared/api';
import { useHasScope } from '../../../../../../(dashboard)/_components/permissions-provider';
import {
  kindCount,
  kindName,
} from '../../../../../../(dashboard)/catalogs/_components/plugin-words';
import { StateLine } from '../../../../../../(dashboard)/catalogs/_components/state-line';
import { SKILLS_WRITE_SCOPE } from '../../../../../../(dashboard)/catalogs/_types';
import type { RunPluginView, RunSkillView } from '../_lib/run-view';

type Status = RunPluginPart['status'];

const GROUPS: { status: Status; label: string; dot: StatusDotProps['status'] }[] = [
  { status: 'delivered', label: 'Delivered', dot: 'healthy' },
  { status: 'gateway', label: 'Through the tool gateway', dot: 'pending' },
  { status: 'not_accepted', label: 'Waits for an admin', dot: 'degraded' },
  { status: 'blocked', label: 'Needs an option', dot: 'degraded' },
  { status: 'unused', label: 'Not used by this harness', dot: 'muted' },
];

const FAILURES: Record<string, string> = {
  plugin_unavailable: 'Not delivered: its source could not be read',
  too_large: "Not delivered: the run's files passed the size limit",
};

const WRAP = { overflowWrap: 'anywhere' } as const;

/** Where it came from, at which version. */
function origin(plugin: RunPlugin): string {
  const at = plugin.commit ? plugin.commit.slice(0, 7) : '';
  if (plugin.origin === 'repository') {
    return [plugin.repository, at && `at ${at}`].filter(Boolean).join(' ');
  }
  const version = plugin.version ? `version ${plugin.version}` : at && `commit ${at}`;
  return [plugin.source, version].filter(Boolean).join(', ');
}

/** The parts that share a reason stand together, so that it is said once. */
function byReason(parts: RunPluginPart[]) {
  const groups = new Map<string, RunPluginPart[]>();
  for (const part of parts) {
    groups.set(part.note ?? '', [...(groups.get(part.note ?? '') ?? []), part]);
  }
  return [...groups];
}

function Parts({ plugin }: { plugin: RunPlugin }) {
  const repository = plugin.origin === 'repository';
  return GROUPS.map(({ status, label, dot }) => {
    const parts = plugin.parts.filter((p) => p.status === status);
    if (parts.length === 0) return null;
    // A repository's programs run in no harness, so none is named.
    const words = repository && status === 'unused' ? 'Not used' : label;
    return (
      <Stack key={status} gap="tight" role="group" aria-label={words}>
        <StateLine status={dot}>{words}</StateLine>
        <Stack gap="snug" paddingInline="cozy">
          {byReason(parts).map(([note, same]) => (
            <Stack key={note} gap="none" minWidth="none">
              {same.map((part) => (
                <Text key={part.id} size="caption" style={WRAP}>
                  {part.name}{' '}
                  <Text as="span" size="caption" color="subtle">
                    {kindName(part.kind)}
                  </Text>
                </Text>
              ))}
              {note && (
                <Text size="caption" color="muted" style={WRAP}>
                  {note}
                </Text>
              )}
            </Stack>
          ))}
        </Stack>
      </Stack>
    );
  });
}

function PluginGroup({
  view: { plugin, skills },
  renderSkill,
}: {
  view: RunPluginView;
  renderSkill: (s: RunSkillView) => React.ReactNode;
}) {
  const [open, setOpen] = useState(!!plugin.error);
  const mayImport = useHasScope(SKILLS_WRITE_SCOPE);
  const repository = plugin.origin === 'repository';
  const name = repository ? (plugin.repository ?? plugin.name) : plugin.title || plugin.name;
  const waits = plugin.parts.some((p) => p.status === 'not_accepted' || p.status === 'blocked');
  const delivered = [
    ...(skills.length ? [kindCount(skills.filter((s) => s.commit).length, 'skill')] : []),
    ...(plugin.parts.length
      ? [`${plugin.parts.filter((p) => p.status === 'delivered').length} of ${plugin.parts.length}`]
      : []),
  ].join(', ');
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" size="tile" fullWidth>
          <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
            <Stack shrink align="center" style={{ width: 14 }}>
              <Icon
                name="chevron-right"
                size="2xs"
                color="subtle"
                rotate={open ? 90 : 0}
                label=""
              />
            </Stack>
            <Stack grow minWidth="none">
              <Text as="span" size="supporting" align="start" truncate>
                {name}
              </Text>
            </Stack>
            {(waits || plugin.error) && (
              <StatusDot
                status={plugin.error ? 'error' : 'degraded'}
                size="sm"
                role="img"
                aria-label={plugin.error ? 'Not delivered' : 'Something of it did not start'}
              />
            )}
          </Stack>
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Stack gap="cozy" paddingTop="snug" paddingInline="comfortable">
          <Stack gap="tight">
            <Text size="caption" color="subtle" style={WRAP}>
              {origin(plugin)}
            </Text>
            {delivered && (
              <Text size="caption" color="subtle">
                Delivered: {delivered}
              </Text>
            )}
          </Stack>
          {plugin.error && (
            <StateLine status="error">{FAILURES[plugin.error] ?? 'Not delivered'}</StateLine>
          )}
          {skills.map(renderSkill)}
          <Parts plugin={plugin} />
          {repository ? (
            mayImport &&
            plugin.repository && (
              <Stack direction="horizontal">
                <Button asChild variant="outline" size="xs">
                  <Link href={APP_ROUTES.catalogs.add(plugin.repository)}>
                    Import from this repository
                  </Link>
                </Button>
              </Stack>
            )
          ) : (
            <Text size="caption">
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.plugin(plugin.source, plugin.name)}>
                  Plugin page
                </Link>
              </Anchor>
            </Text>
          )}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

/** Catalog plugins and repository items apart; `bundles` are the catalog's bundle groups. */
export function RunCatalog({
  plugins,
  bundles,
  renderSkill,
}: {
  plugins: RunPluginView[];
  bundles: React.ReactNode;
  renderSkill: (s: RunSkillView) => React.ReactNode;
}) {
  const catalog = plugins.filter((v) => v.plugin.origin !== 'repository');
  const repository = plugins.filter((v) => v.plugin.origin === 'repository');
  // A run may have nothing but what its repository brought, and a heading needs something under it.
  const fromCatalog = catalog.length > 0 || Children.count(bundles) > 0;
  const group = (view: RunPluginView) => (
    <PluginGroup
      key={`${view.plugin.source}/${view.plugin.name}`}
      view={view}
      renderSkill={renderSkill}
    />
  );
  return (
    <>
      {fromCatalog && (
        <Stack gap="snug" role="group" aria-label="From the catalog">
          {repository.length > 0 && (
            <Text size="caption" color="muted">
              From the catalog
            </Text>
          )}
          {catalog.map(group)}
          {bundles}
        </Stack>
      )}
      {repository.length > 0 && (
        <Stack gap="snug" role="group" aria-label="From the repository">
          <Text size="caption" color="muted">
            From the repository
          </Text>
          {repository.map(group)}
        </Stack>
      )}
    </>
  );
}
