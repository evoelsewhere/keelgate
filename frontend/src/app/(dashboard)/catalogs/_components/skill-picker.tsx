'use client';

/**
 * @tier 3 — skills-scoped. The bundle's skills as options: those it holds first, then the catalog of
 * every Marketplace, searched and read a page at a time.
 */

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
import type { BundleSkill, Marketplace, SkillSummary } from '@keelgate/shared/api';
import { useSkillPicker } from '../_hooks/use-skill-picker';
import { bundleSkillTitle, skillKey, marketplaceLabel } from '../_types';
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
}

export function SkillPicker({ marketplaces, chosen, onAdd, onRemove }: Props) {
  const picker = useSkillPicker();
  const repository = (slug: string) => {
    const found = marketplaces.find((m) => m.slug === slug);
    return found ? marketplaceLabel(found) : slug;
  };
  const taken = new Set(chosen.map(skillKey));
  const offered = picker.skills.filter((s) => !taken.has(skillKey(s)));
  const more = picker.skills.length < picker.total;

  return (
    <Stack gap="relaxed">
      {chosen.length > 0 && (
        <Stack gap="snug" role="group" aria-label="In this bundle">
          <SectionLabel>In this bundle ({chosen.length})</SectionLabel>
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

      <Stack gap="snug" role="group" aria-label="Skills to add">
        <SectionLabel>Add skills</SectionLabel>
        <Input
          type="search"
          value={picker.query}
          onChange={(e) => picker.setQuery(e.target.value)}
          placeholder="Search skills"
          aria-label="Search skills"
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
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
