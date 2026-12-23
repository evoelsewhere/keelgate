'use client';

/**
 * @tier 3 — catalogs-scoped. A bundle's items as options: those it holds first, then the plugins of
 * every source and the skills of every Marketplace, searched by one box.
 */

import { useState } from 'react';
import {
  Button,
  Callout,
  Checkbox,
  Icon,
  Input,
  SectionLabel,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { OptionRow } from '@keelgate/components';
import type { BundlePlugin, BundleSkill, Marketplace, SkillSummary } from '@keelgate/shared/api';
import { useLoaded } from '../_hooks/use-loaded';
import { useSkillPicker } from '../_hooks/use-skill-picker';
import { fetchPlugins } from '../_services/plugins-api';
import { bundleSkillTitle, skillKey, marketplaceLabel } from '../_types';
import { pluginKey, pluginTitle, toBundlePlugin } from './bundle-items';
import { holdsLine } from './plugin-words';
import { clampLines } from './skill-chips';
import { MarketplaceFailures } from './load-error-alert';

/** A skill to tick, with its description and the repository it comes from. */
function SkillOption({
  title,
  description,
  repository,
  checked,
  onToggle,
}: {
  title: string;
  description: string;
  repository: string;
  checked: boolean;
  onToggle: () => void;
}) {
  return (
    <OptionRow
      control={<Checkbox checked={checked} onChange={onToggle} aria-label={title} />}
      title={title}
      detail={
        <Stack gap="snug" minWidth="none">
          <Text size="caption" color="muted" title={description} style={clampLines(2)}>
            {description}
          </Text>
          <Text size="micro" color="subtle" truncate>
            {repository}
          </Text>
        </Stack>
      }
      selected={checked}
      onSelect={onToggle}
    />
  );
}

interface Props {
  marketplaces: Marketplace[];
  /** The skills in the bundle. */
  chosen: BundleSkill[];
  onAdd: (skill: SkillSummary) => void;
  onRemove: (skill: BundleSkill) => void;
  chosenPlugins: BundlePlugin[];
  onAddPlugin: (plugin: BundlePlugin) => void;
  onRemovePlugin: (plugin: BundlePlugin) => void;
}

/** Plugins offered before "Show more". */
const PLUGINS_SHOWN = 5;

export function SkillPicker({
  marketplaces,
  chosen,
  onAdd,
  onRemove,
  chosenPlugins,
  onAddPlugin,
  onRemovePlugin,
}: Props) {
  const picker = useSkillPicker();
  const plugins = useLoaded(fetchPlugins);
  const [allPlugins, setAllPlugins] = useState(false);
  const query = picker.query.trim().toLowerCase();
  const takenPlugins = new Set(chosenPlugins.map(pluginKey));
  const offeredPlugins = (plugins.data ?? []).filter(
    (p) =>
      !takenPlugins.has(pluginKey(p)) &&
      (!query || `${p.title} ${p.name} ${p.description}`.toLowerCase().includes(query)),
  );
  const shownPlugins = allPlugins ? offeredPlugins : offeredPlugins.slice(0, PLUGINS_SHOWN);
  const inBundle = chosen.length + chosenPlugins.length;
  const repository = (slug: string) => {
    const found = marketplaces.find((m) => m.slug === slug);
    return found ? marketplaceLabel(found) : slug;
  };
  const taken = new Set(chosen.map(skillKey));
  const offered = picker.skills.filter((s) => !taken.has(skillKey(s)));
  const more = picker.skills.length < picker.total;

  return (
    <Stack gap="relaxed">
      <Input
        type="search"
        value={picker.query}
        onChange={(e) => picker.setQuery(e.target.value)}
        placeholder="Search skills and plugins"
        aria-label="Search skills and plugins"
        startAdornment={<Icon name="search" size="2xs" label="" />}
      />
      {inBundle > 0 && (
        <Stack gap="snug" role="group" aria-label="In this bundle">
          <SectionLabel>In this bundle ({inBundle})</SectionLabel>
          {chosenPlugins.map((p) => (
            <SkillOption
              key={pluginKey(p)}
              title={pluginTitle(p)}
              description={`The whole plugin: ${holdsLine(p.counts)}`}
              repository={p.source}
              checked
              onToggle={() => onRemovePlugin(p)}
            />
          ))}
          {chosen.map((s) => (
            <SkillOption
              key={skillKey(s)}
              title={bundleSkillTitle(s)}
              description={s.skill?.description ?? 'Its marketplace cannot be read right now.'}
              repository={marketplaceLabel({ slug: s.marketplace, repository: s.repository })}
              checked
              onToggle={() => onRemove(s)}
            />
          ))}
        </Stack>
      )}

      {(plugins.error || (plugins.data?.length ?? 0) > 0) && (
        <Stack gap="snug" role="group" aria-label="Plugins to add">
          <SectionLabel>Add plugins, each one whole</SectionLabel>
          {plugins.error ? (
            <Callout variant="error">
              <Stack direction="horizontal" align="center" justify="between" gap="cozy">
                <Text size="caption">The plugins could not be loaded.</Text>
                <Button variant="outline" size="xs" onClick={plugins.reload}>
                  Try again
                </Button>
              </Stack>
            </Callout>
          ) : offeredPlugins.length === 0 ? (
            <Text size="supporting" color="muted">
              {query ? 'No plugins match.' : 'Every plugin is in the bundle.'}
            </Text>
          ) : (
            shownPlugins.map((p) => (
              <SkillOption
                key={pluginKey(p)}
                title={pluginTitle(p)}
                description={p.description}
                repository={holdsLine(p.counts)}
                checked={false}
                onToggle={() => onAddPlugin(toBundlePlugin(p))}
              />
            ))
          )}
          {offeredPlugins.length > shownPlugins.length && (
            <Stack align="start">
              <Button variant="ghost" size="sm" onClick={() => setAllPlugins(true)}>
                Show all {offeredPlugins.length} plugins
              </Button>
            </Stack>
          )}
        </Stack>
      )}

      <Stack gap="snug" role="group" aria-label="Skills to add">
        <SectionLabel>Add skills</SectionLabel>
        {picker.error ? (
          <Callout variant="error">
            <Stack direction="horizontal" align="center" justify="between" gap="cozy">
              <Text size="caption">The skill catalog could not be loaded.</Text>
              <Button variant="outline" size="xs" onClick={picker.retry}>
                Try again
              </Button>
            </Stack>
          </Callout>
        ) : (
          <>
            <MarketplaceFailures
              failures={picker.failures}
              marketplaces={marketplaces}
              retry={picker.retry}
            />
            {picker.loading ? (
              <Stack gap="snug" role="status" aria-label="Loading skills">
                {Array.from({ length: 3 }, (_, i) => (
                  <Skeleton key={i} shape="block" width="full" size="lg" />
                ))}
              </Stack>
            ) : offered.length === 0 ? (
              <Text size="supporting" color="muted">
                {picker.failures.length
                  ? 'No other skills are available.'
                  : !marketplaces.length
                    ? 'No skills are available. An admin connects a marketplace first.'
                    : picker.query.trim()
                      ? 'No skills match.'
                      : more
                        ? 'Every skill shown is in the bundle.'
                        : 'Every skill is in the bundle.'}
              </Text>
            ) : (
              offered.map((s) => (
                <SkillOption
                  key={skillKey(s)}
                  title={s.title}
                  description={s.description}
                  repository={repository(s.marketplace)}
                  checked={false}
                  onToggle={() => onAdd(s)}
                />
              ))
            )}
            {!picker.loading && more && (
              <Stack align="start">
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={picker.loadingMore}
                  onClick={picker.loadMore}
                >
                  {picker.loadingMore ? 'Loading…' : 'Show more'}
                </Button>
              </Stack>
            )}
          </>
        )}
      </Stack>
    </Stack>
  );
}
