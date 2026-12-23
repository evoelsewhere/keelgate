'use client';

/**
 * @tier 3 — agents-scoped. The Skills section where bundles are assigned, shared by the Configure modal and
 * the Agent Builder. Bundles are the Tools & access cards with their skill names on the second line.
 */

import { useState } from 'react';
import {
  Alert,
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
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundleSkill, SkillBundle } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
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

/** "2 bundles, 7 skills", counting a skill in two bundles once. Nothing until a bundle is chosen. */
function Summary({ bundles, assigned }: { bundles: SkillBundle[]; assigned: string[] }) {
  const chosen = bundles.filter((b) => assigned.includes(b.slug)).length;
  if (!chosen) return null;
  const skills = distinctSkillCount(bundles, assigned);
  return (
    <Text as="span" size="supporting" color="muted" tabular>
      <Text as="span" size="supporting" weight="heavy" color="accent">
        {chosen}
      </Text>{' '}
      {chosen === 1 ? 'bundle' : 'bundles'},{' '}
      <Text as="span" size="supporting" weight="heavy">
        {skills}
      </Text>{' '}
      {skills === 1 ? 'skill' : 'skills'}
    </Text>
  );
}

/** Bundles are edited on the Skills page; a new tab keeps unsaved agent changes. */
function BundlesLink({
  label,
  variant = 'ghost',
}: {
  label: string;
  variant?: 'ghost' | 'outline';
}) {
  return (
    <Button asChild variant={variant} size="xs">
      <a href={APP_ROUTES.catalogs.bundles} target="_blank" rel="noopener noreferrer">
        {label}
        <Icon name="external-link" size="2xs" label="" />
      </a>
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
  const names = bundle.skills.map(bundleSkillTitle).join(', ');
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <OptionRow
        title={bundle.name}
        detail={
          bundle.skills.length === 0 ? undefined : !wide ? (
            // A phone row is too narrow for even one tag beside the count.
            <Text as="span" size="caption" color="muted" style={TWO_LINES} title={names}>
              {names}
            </Text>
          ) : (
            <ClampedList
              items={bundle.skills}
              getKey={skillKey}
              renderItem={(s) => (
                <TruncatingBadge
                  label={bundleSkillTitle(s)}
                  variant="outline"
                  textColor="foreground"
                />
              )}
              noun="skills"
              maxRows={1}
            />
          )
        }
        meta={plural(bundle.skills.length, 'skill', 'skills')}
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
              aria-label={`${open ? 'Collapse' : 'Expand'} ${bundle.name} skills`}
            >
              <Icon name="chevron-down" rotate={open ? 180 : 0} />
            </Button>
          </CollapsibleTrigger>
        }
      >
        <CollapsibleContent>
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
}

export function AgentSkillsSection({
  bundles,
  error,
  assigned,
  readOnly,
  canCreate = false,
  onChange,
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
