'use client';

/** @tier 3 — skills-scoped. A bundle's skill as a row of a card: on the bundle page and in the wizard's review. */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Button,
  Separator,
  Stack,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import { RowActionIcon, rowPress } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundleSkill } from '@keelgate/shared/api';
import { bundleSkillTitle, skillKey, marketplaceLabel } from '../_types';
import { clampLines } from './skill-chips';

/** A skill's title and repository over its description in two lines. */
function SkillName({ skill, href }: { skill: BundleSkill; href?: string }) {
  const title = bundleSkillTitle(skill);
  const description = skill.skill?.description ?? 'Its marketplace cannot be read right now.';
  return (
    <Stack gap="tight" grow minWidth="none">
      <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none" wrap>
        {href === undefined ? (
          <Text as="span" size="supporting" weight="emphasis" style={ANYWHERE}>
            {title}
          </Text>
        ) : (
          // The name is the link a keyboard uses; a press elsewhere on the row does the same.
          <Text asChild size="supporting" weight="emphasis" style={ANYWHERE}>
            <Link href={href}>{title}</Link>
          </Text>
        )}
        <Text as="span" size="caption" color="muted">
          {marketplaceLabel({ slug: skill.marketplace, repository: skill.repository })}
        </Text>
      </Stack>
      <Text size="caption" color="muted" title={description} style={clampLines(2)}>
        {description}
      </Text>
    </Stack>
  );
}

const ANYWHERE = { overflowWrap: 'anywhere' } as const;

/**
 * One skill of a bundle, numbered in the order the bundle gives them to an agent. With `onRemove`
 * it has a Remove button; with `removeBlocked` that is disabled and its tooltip gives the reason.
 */
export function BundleSkillRow({
  skill,
  order,
  onRemove,
  removeBlocked,
}: {
  skill: BundleSkill;
  order: number;
  onRemove?: (s: BundleSkill) => void;
  removeBlocked?: string;
}) {
  const router = useRouter();
  const href = APP_ROUTES.catalogs.skill(skill.marketplace, skill.path);
  const remove = onRemove && (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={`Remove ${bundleSkillTitle(skill)}`}
      disabled={!!removeBlocked}
      onClick={() => onRemove(skill)}
    >
      <RowActionIcon name="close" size="xs" />
    </Button>
  );
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="snug"
      paddingInline="relaxed"
      paddingBlock="cozy"
      onClick={rowPress(() => router.push(href))}
      style={{ cursor: 'pointer' }}
    >
      <Text as="span" size="caption" color="subtle" tabular style={{ minWidth: '1.25rem' }}>
        {order}
      </Text>
      <SkillName skill={skill} href={href} />
      {remove &&
        (removeBlocked ? (
          // A disabled button takes no pointer events, so the span carries the hover.
          <Tooltip>
            <TooltipTrigger asChild>
              <Text as="span" onClick={(event) => event.stopPropagation()}>
                {remove}
              </Text>
            </TooltipTrigger>
            <TooltipContent>{removeBlocked}</TooltipContent>
          </Tooltip>
        ) : (
          remove
        ))}
    </Stack>
  );
}

/** Skills as dense lines with full-width rules between them, for the wizard's review card. */
export function BundleSkillLines({ skills }: { skills: BundleSkill[] }) {
  return skills.map((s, i) => (
    <Stack key={skillKey(s)} gap="none">
      {i > 0 && <Separator />}
      <Stack paddingInline="relaxed" paddingBlock="cozy" minWidth="none">
        <SkillName skill={s} />
      </Stack>
    </Stack>
  ));
}
