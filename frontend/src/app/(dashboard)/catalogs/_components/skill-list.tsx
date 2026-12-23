'use client';

/**
 * @tier 3 — skills-scoped. The skills of this page as a list, the default view: a table where the
 * columns fit, and rows below that. A row opens its skill.
 */

import { useMemo } from 'react';
import { useRouter } from 'next/navigation';
import { DataTable, Stack, Text, type DataTableColumn } from '@keelgate/hades';
import { RecordCard, RecordCardList, useFitsTable } from '@keelgate/components';
import type { SkillSummary } from '@keelgate/shared/api';
import { useBundlesContext } from '../_context/bundles-context';
import { useSkillsContext } from '../_context/skills-context';
import { skillHref, skillKey } from '../_types';
import { clampLines, FavouriteButton } from './skill-chips';
import { SkillSource } from './skill-source';

export function SkillList() {
  const { skills, browse, marketplaces, favourites, toggleFavourite } = useSkillsContext();
  const { bundles } = useBundlesContext();
  const router = useRouter();
  const wide = useFitsTable();
  const open = (skill: SkillSummary) => router.push(skillHref(skill, browse));

  const columns = useMemo<DataTableColumn<SkillSummary>[]>(
    () => [
      {
        id: 'skill',
        header: 'Name',
        gridWidth: '14rem',
        minWidth: '10rem',
        wrap: true,
        cell: (skill) => (
          <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
            {skill.title}
          </Text>
        ),
      },
      {
        id: 'description',
        header: 'Description',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '12rem',
        wrap: true,
        cell: (skill) => (
          <Text size="supporting" color="muted" title={skill.description} style={clampLines(2)}>
            {skill.description}
          </Text>
        ),
      },
      {
        id: 'source',
        header: 'Source',
        gridWidth: '12rem',
        minWidth: '8rem',
        cell: (skill) => <SkillSource marketplaces={marketplaces} slug={skill.marketplace} />,
      },
      {
        id: 'bundles',
        header: 'Bundles',
        gridWidth: '10rem',
        minWidth: '8rem',
        cell: (skill) => {
          const names = bundles
            .filter((b) => b.skills.some((s) => skillKey(s) === skillKey(skill)))
            .map((b) => b.name);
          if (names.length === 0) return null;
          return (
            <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
              <Text size="caption" truncate title={names.join(', ')}>
                {names[0]}
              </Text>
              {names.length > 1 && (
                <Text size="caption" color="subtle">
                  +{names.length - 1}
                </Text>
              )}
            </Stack>
          );
        },
      },
      {
        id: 'favourite',
        header: '',
        gridWidth: '3.5rem',
        locked: true,
        cell: (skill) => (
          <FavouriteButton
            favourite={favourites.has(skillKey(skill))}
            onToggle={() => toggleFavourite(skillKey(skill))}
          />
        ),
      },
    ],
    [marketplaces, bundles, favourites, toggleFavourite],
  );

  if (wide) {
    return (
      <DataTable
        data={skills}
        columns={columns}
        getRowKey={skillKey}
        noun="skills"
        onRowClick={open}
        rowLabel={(skill) => `Open ${skill.title}`}
        emptyMessage="No skills on this page."
        columnToggle={false}
      />
    );
  }
  return (
    <RecordCardList>
      {skills.map((skill) => (
        <RecordCard
          key={skillKey(skill)}
          title={skill.title}
          label={`Open ${skill.title}`}
          onClick={() => open(skill)}
          trailing={
            <FavouriteButton
              favourite={favourites.has(skillKey(skill))}
              onToggle={() => toggleFavourite(skillKey(skill))}
            />
          }
          subtitle={
            <Stack gap="tight" minWidth="none">
              <Text
                size="caption"
                color="muted"
                style={{ ...clampLines(2), overflowWrap: 'anywhere' }}
              >
                {skill.description}
              </Text>
              <SkillSource marketplaces={marketplaces} slug={skill.marketplace} />
            </Stack>
          }
        />
      ))}
    </RecordCardList>
  );
}
