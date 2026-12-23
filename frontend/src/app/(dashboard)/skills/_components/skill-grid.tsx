'use client';

/** @tier 3 — skills-scoped. Card view of the skills on this page; a card opens its skill. */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Card, CardContent, Grid, Stack, Text } from '@keelgate/hades';
import { useSkillsContext } from '../_context/skills-context';
import { skillHref, skillKey } from '../_types';
import { clampLines, FavouriteButton } from './skill-chips';
import { SkillSource } from './skill-source';

export function SkillGrid() {
  const { skills, browse, marketplaces, favourites, toggleFavourite } = useSkillsContext();
  const router = useRouter();

  return (
    <Grid cols={{ base: 1, md: 2, xl: 3 }} gap="cozy">
      {skills.map((skill) => {
        const key = skillKey(skill);
        const href = skillHref(skill, browse);
        return (
          <Card key={key} column interactive onClick={() => router.push(href)}>
            <CardContent padded compact grow>
              <Stack gap="snug" grow>
                <Stack direction="horizontal" align="start" justify="between" gap="snug">
                  {/* The name is the link a keyboard and a new tab use; a press elsewhere on the card does the same. */}
                  <Text
                    asChild
                    size="supporting"
                    weight="strong"
                    style={{ overflowWrap: 'anywhere' }}
                  >
                    <Link href={href} onClick={(event) => event.stopPropagation()}>
                      {skill.title}
                    </Link>
                  </Text>
                  <FavouriteButton
                    favourite={favourites.has(key)}
                    onToggle={() => toggleFavourite(key)}
                  />
                </Stack>
                <Text
                  size="supporting"
                  color="muted"
                  style={clampLines(3)}
                  title={skill.description}
                >
                  {skill.description}
                </Text>
                <Stack grow />
                <SkillSource marketplaces={marketplaces} slug={skill.marketplace} />
              </Stack>
            </CardContent>
          </Card>
        );
      })}
    </Grid>
  );
}
