'use client';

/**
 * @tier 3 — agents-scoped. The "Skills and plugins" section where bundles are assigned, shared by the
 * Configure modal and the Agent Builder. It says what the agent's harness will not use before saving.
 */

import { useState } from 'react';
import {
  Alert,
  Anchor,
  Button,
  Card,
  CardContent,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Separator,
  Skeleton,
  Stack,
  Text,
  TruncatingBadge,
} from '@keelgate/hades';
import { ClampedList, OptionRow, useIsWide } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentFramework, BundlePlugin, BundleSkill, SkillBundle } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { scopeCovers } from '@keelgate/lib/permissions';
import {
  harnessNotes,
  itemCount,
  itemNames,
  lossOn,
  pluginKey,
  pluginsOf,
  pluginTitle,
} from '../../catalogs/_components/bundle-items';
import { holdsLine } from '../../catalogs/_components/plugin-words';
import { StateLine } from '../../catalogs/_components/state-line';
import { bundleSkillTitle, skillKey } from '../../catalogs/_types';

/** Ends text at its second line with an ellipsis. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

/** The bundles assigned when the section opened come first, each group in list order, so a toggle does not move a card. */
function useAssignedFirst(bundles: SkillBundle[], assigned: string[]) {
  const [initial] = useState(assigned);
  const rank = (b: SkillBundle) => (initial.includes(b.slug) ? 0 : 1);
  return [...bundles].sort((a, b) => rank(a) - rank(b));
}

const toggle = (assigned: string[], slug: string, on: boolean) =>
  on ? [...assigned, slug] : assigned.filter((s) => s !== slug);

/** For each skill in more than one assigned bundle, the other assigned bundles that hold it. */
export function sharedWith(bundles: SkillBundle[], assigned: string[]) {
  const holders = new Map<string, SkillBundle[]>();
  for (const b of bundles.filter((b) => assigned.includes(b.slug)))
    for (const s of b.skills) holders.set(skillKey(s), [...(holders.get(skillKey(s)) ?? []), b]);
  return (bundle: SkillBundle, skill: BundleSkill) => {
    const shared = holders.get(skillKey(skill)) ?? [];
    return shared
      .filter((b) => b.slug !== bundle.slug)
      .map((b) =>
        shared.some((other) => other.name === b.name && other.slug !== b.slug)
          ? `${b.name} (${b.slug})`
          : b.name,
      );
  };
}

/** The distinct skills of the assigned bundles: a skill in two bundles reaches a run once. */
export function distinctSkillCount(bundles: SkillBundle[], assigned: string[]): number {
  const keys = bundles
    .filter((b) => assigned.includes(b.slug))
    .flatMap((b) => b.skills.map(skillKey));
  return new Set(keys).size;
}

/** "2 bundles, 1 plugin, 7 skills", counting an item in two bundles once. Nothing until a bundle is chosen. */
function Summary({ bundles, assigned }: { bundles: SkillBundle[]; assigned: string[] }) {
  const chosen = bundles.filter((b) => assigned.includes(b.slug)).length;
  if (!chosen) return null;
  const skills = distinctSkillCount(bundles, assigned);
  const plugins = new Set(
    bundles
      .filter((b) => assigned.includes(b.slug))
      .flatMap(pluginsOf)
      .map(pluginKey),
  ).size;
  return (
    <Text as="span" size="supporting" color="muted" tabular>
      <Text as="span" size="supporting" weight="heavy" color="accent">
        {chosen}
      </Text>{' '}
      {chosen === 1 ? 'bundle' : 'bundles'},{' '}
      {plugins > 0 && `${plural(plugins, 'plugin', 'plugins')}, `}
      <Text as="span" size="supporting" weight="heavy">
        {skills}
      </Text>{' '}
      {skills === 1 ? 'skill' : 'skills'}
    </Text>
  );
}

/** Bundles are edited on the Catalogs page; a new tab keeps unsaved agent changes. */
function BundlesLink({
  label,
  variant = 'ghost',
}: {
  label: string;
  variant?: 'ghost' | 'outline';
}) {
  return (
    <Button asChild variant={variant} size="xs">
      <NewTabLink href={APP_ROUTES.catalogs.bundles}>
        {label}
        <Icon name="external-link" size="2xs" label="" />
      </NewTabLink>
    </Button>
  );
}

function EmptyBundles({ anyBundles, canCreate }: { anyBundles: boolean; canCreate: boolean }) {
  return (
    <Card>
      <CardContent padded>
        <Stack direction="horizontal" align="center" justify="between" gap="cozy">
          <Text size="supporting" color="muted">
            {anyBundles ? 'No bundles assigned.' : 'No bundles yet.'}
          </Text>
          {!anyBundles && canCreate && <BundlesLink label="Create a bundle" variant="outline" />}
        </Stack>
      </CardContent>
    </Card>
  );
}

/** One skill: its name and what it does, and the other assigned bundles that also hold it. */
function SkillLine({ skill, alsoIn }: { skill: BundleSkill; alsoIn: string[] }) {
  return (
    <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
      <Stack grow gap="tight" minWidth="none">
        <Text as="span" size="caption" weight="heavy" truncate>
          {bundleSkillTitle(skill)}
        </Text>
        {skill.skill?.description && (
          <Text as="span" size="micro" color="subtle" truncate>
            {skill.skill.description}
          </Text>
        )}
      </Stack>
      {alsoIn.length > 0 && (
        <Stack shrink={false}>
          <Text as="span" size="micro" color="subtle">
            Also in {alsoIn.join(', ')}
          </Text>
        </Stack>
      )}
    </Stack>
  );
}

const newTab = { target: '_blank', rel: 'noopener noreferrer' } as const;

const listed = (items: string[]) =>
  items.length < 2 ? (items[0] ?? '') : `${items.slice(0, -1).join(', ')} and ${items.at(-1)}`;

/** The tool grants as the screen holds them, saved or not. */
export interface AgentTools {
  grants: string[];
  /** The MCP servers that exist; absent while they cannot be read. */
  servers?: string[] | undefined;
}

/**
 * What the agent lacks for a plugin's remote servers: a grant for one that is connected, or the
 * connection itself. A server that is connected and granted needs no words.
 */
export function serverNeeds(plugin: BundlePlugin, { grants, servers }: AgentTools) {
  const connected = plugin.servers.flatMap(({ state, server }) =>
    (state === 'connected' || state === 'changed') && server && (servers?.includes(server) ?? true)
      ? [server]
      : [],
  );
  const without = (name: string) => {
    const tools = `mcp:${name}:use`;
    // A grant over the server or every server, or of one of its tools.
    return !grants.some((g) => scopeCovers(g, tools) || scopeCovers(tools, g));
  };
  return {
    ungranted: [...new Set(connected.filter(without))],
    open: plugin.servers
      .filter(
        (s) =>
          s.state === 'not_connected' ||
          (!!s.server && !!servers && !servers.includes(s.server) && s.state !== 'impossible'),
      )
      .map((s) => s.name),
    impossible: plugin.servers.filter((s) => s.state === 'impossible').map((s) => s.name),
  };
}

/** What the chosen harness will not use of the assigned plugins, what waits for an admin and what the agent lacks. */
function HarnessFit({
  bundles,
  framework,
  tools,
}: {
  bundles: SkillBundle[];
  framework: AgentFramework;
  tools?: AgentTools | undefined;
}) {
  const notes = new Map(harnessNotes(bundles, framework).map((n) => [pluginKey(n.plugin), n]));
  const plugins = [...new Map(bundles.flatMap(pluginsOf).map((p) => [pluginKey(p), p])).values()];
  const lines = plugins.flatMap((plugin) => {
    const title = pluginTitle(plugin);
    const id = pluginKey(plugin);
    if (plugin.missing) {
      return [
        <StateLine key={id} status="error">
          {title} is no longer in its source.
        </StateLine>,
      ];
    }
    const link = (
      <Anchor href={APP_ROUTES.catalogs.plugin(plugin.source, plugin.name)} {...newTab}>
        {title}
      </Anchor>
    );
    const { leftOut = [], waiting = 0 } = notes.get(id) ?? {};
    const need = tools && serverNeeds(plugin, tools);
    const one = (names: string[]) => names.length === 1;
    return [
      leftOut.length > 0 && (
        <StateLine key={`${id} left`} status="muted">
          {lossOn(framework, leftOut, title)}
        </StateLine>
      ),
      waiting > 0 && (
        <StateLine key={`${id} waiting`} status="degraded">
          {link}: {plural(waiting, 'program', 'programs')} to accept. Until an admin does,{' '}
          {waiting === 1 ? 'it does' : 'they do'} not run.
        </StateLine>
      ),
      !!need?.ungranted.length && (
        <StateLine key={`${id} grant`} status="degraded">
          {title} needs the MCP {one(need.ungranted) ? 'server' : 'servers'}{' '}
          {listed(need.ungranted)}. This agent has no tool of {one(need.ungranted) ? 'it' : 'them'}:
          grant them under Tools &amp; access.
        </StateLine>
      ),
      !!need?.open.length && (
        <StateLine key={`${id} open`} status="degraded">
          {link} names the {one(need.open) ? 'server' : 'servers'} {listed(need.open)}, which{' '}
          {one(need.open) ? 'is' : 'are'} not connected.
        </StateLine>
      ),
      !!need?.impossible.length && (
        <StateLine key={`${id} impossible`} status="muted">
          {link} names the {one(need.impossible) ? 'server' : 'servers'} {listed(need.impossible)},
          which cannot be connected.
        </StateLine>
      ),
    ].filter(Boolean);
  });
  if (lines.length === 0) return null;
  return (
    <Stack gap="tight" role="group" aria-label="What this agent will not get">
      {lines}
    </Stack>
  );
}

function PluginLine({ plugin }: { plugin: BundlePlugin }) {
  return (
    <Stack gap="tight" minWidth="none">
      <Text as="span" size="caption" weight="heavy" truncate>
        {pluginTitle(plugin)}
      </Text>
      <Text as="span" size="micro" color="subtle">
        Plugin: {holdsLine(plugin.counts)}
      </Text>
    </Stack>
  );
}

function BundleCard({
  bundle,
  on,
  readOnly,
  alsoIn,
  onToggle,
}: {
  bundle: SkillBundle;
  on: boolean;
  readOnly: boolean;
  alsoIn: (skill: BundleSkill) => string[];
  onToggle: (on: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const wide = useIsWide();
  const names = itemNames(bundle).join(', ');
  const plugins = pluginsOf(bundle);
  const items = [
    ...plugins.map((p) => ({ key: pluginKey(p), title: pluginTitle(p) })),
    ...bundle.skills.map((s) => ({ key: skillKey(s), title: bundleSkillTitle(s) })),
  ];
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <OptionRow
        title={bundle.name}
        detail={
          items.length === 0 ? undefined : !wide ? (
            // A phone row is too narrow for even one tag beside the count.
            <Text as="span" size="caption" color="muted" style={TWO_LINES} title={names}>
              {names}
            </Text>
          ) : (
            <ClampedList
              items={items}
              getKey={(item) => item.key}
              renderItem={(item) => (
                <TruncatingBadge label={item.title} variant="outline" textColor="foreground" />
              )}
              noun={plugins.length ? 'items' : 'skills'}
              maxRows={1}
            />
          )
        }
        meta={itemCount(bundle)}
        selected={on && !readOnly}
        {...(!readOnly && { onSelect: () => onToggle(!on) })}
        control={
          !readOnly && (
            <Checkbox
              size="md"
              checked={on}
              onChange={onToggle}
              aria-label={`Assign ${bundle.name}`}
            />
          )
        }
        trailing={
          <CollapsibleTrigger asChild>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`${open ? 'Collapse' : 'Expand'} ${bundle.name} ${plugins.length ? 'contents' : 'skills'}`}
            >
              <Icon name="chevron-down" rotate={open ? 180 : 0} />
            </Button>
          </CollapsibleTrigger>
        }
      >
        <CollapsibleContent>
          {plugins.map((p) => (
            <Stack key={pluginKey(p)} gap="none">
              <Separator />
              <Stack padding="cozy" paddingInline="relaxed">
                <PluginLine plugin={p} />
              </Stack>
            </Stack>
          ))}
          {bundle.skills.map((s) => (
            <Stack key={skillKey(s)} gap="none">
              <Separator />
              <Stack padding="cozy" paddingInline="relaxed">
                <SkillLine skill={s} alsoIn={on ? alsoIn(s) : []} />
              </Stack>
            </Stack>
          ))}
        </CollapsibleContent>
      </OptionRow>
    </Collapsible>
  );
}

interface Props {
  /** The tenant's bundles, or null while they load. */
  bundles: SkillBundle[] | null;
  /** Why the bundles could not be loaded. */
  error?: string | null;
  assigned: string[];
  /** Without edit access, or with the agent managed in git: only the assigned bundles, no checkboxes. */
  readOnly: boolean;
  /** The caller may create bundles, so an empty tenant links to the Bundles tab. */
  canCreate?: boolean;
  onChange: (next: string[]) => void;
  /** The harness chosen for the agent, which decides what of a plugin it uses. */
  framework?: AgentFramework;
  /** The agent's tool grants, which a plugin's servers need. */
  tools?: AgentTools | undefined;
}

export function AgentSkillsSection({
  bundles,
  error,
  assigned,
  readOnly,
  canCreate = false,
  onChange,
  framework,
  tools,
}: Props) {
  const sorted = useAssignedFirst(bundles ?? [], assigned);
  if (error) {
    // The assigned slugs are still known, so they stay listed by slug.
    return (
      <Stack gap="snug">
        <Alert variant="error">
          <Text size="caption" color="status-error">
            {error}
          </Text>
        </Alert>
        {assigned.length > 0 && (
          <Text size="supporting" color="muted">
            Assigned: {assigned.join(', ')}
          </Text>
        )}
      </Stack>
    );
  }
  if (!bundles) {
    return (
      <Stack gap="snug" role="status" aria-label="Loading bundles">
        <Skeleton shape="block" width="full" size="sm" />
        <Skeleton shape="block" width="full" size="sm" />
      </Stack>
    );
  }
  const shown = readOnly ? sorted.filter((b) => assigned.includes(b.slug)) : sorted;
  const shared = sharedWith(bundles, assigned);

  if (!shown.length) {
    return <EmptyBundles anyBundles={readOnly || bundles.length > 0} canCreate={canCreate} />;
  }

  return (
    <Stack gap="relaxed">
      <Stack direction="horizontal" align="center" gap="cozy">
        <Stack grow>
          <Summary bundles={bundles} assigned={assigned} />
        </Stack>
        {!readOnly && canCreate && <BundlesLink label="Manage bundles" />}
      </Stack>
      {framework && (
        <HarnessFit
          bundles={bundles.filter((b) => assigned.includes(b.slug))}
          framework={framework}
          tools={tools}
        />
      )}
      <Stack gap="snug">
        {shown.map((b) => (
          <BundleCard
            key={b.slug}
            bundle={b}
            on={assigned.includes(b.slug)}
            readOnly={readOnly}
            alsoIn={(s) => shared(b, s)}
            onToggle={(on) => onChange(toggle(assigned, b.slug, on))}
          />
        ))}
      </Stack>
    </Stack>
  );
}
