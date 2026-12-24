'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page's header: its name, where it comes
 * from, and what a person can do with it.
 */

import Link from 'next/link';
import { Anchor, Button, Icon } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { PageHeader } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import type { Skill } from '@keelgate/shared/api';
import { usePreferences } from '../../../../../_preferences/preferences-context';
import { FavouriteButton, OriginBadge, ShareButton } from '../../../../_components/skill-chips';
import { skillKey, toggleFavouriteKey } from '../../../../_types';

export const SHORT_COMMIT = 7;

/** The ref as the resource names it; an empty ref follows the repository's default branch. */
export const refLabel = (ref: string) => ref || 'default branch';

const encode = (value: string) => value.split('/').map(encodeURIComponent).join('/');

export const repoUrl = (skill: Skill) => `${skill.githubWebUrl}/${encode(skill.repository)}`;

/** The skill folder on its host at the served commit, the same files this page shows. */
export function folderUrl(skill: Skill): string {
  const at = skill.commit || skill.ref || 'HEAD';
  return `${repoUrl(skill)}/tree/${encode(at)}/${encode(skill.path)}`;
}

/**
 * The stored source the skill was imported or uploaded from. Its `commit` is a hash over the stored
 * files, which GitHub knows nothing of. 'unknown' while the sources cannot be read.
 */
export type StoredSource = { slug: string; name: string } | 'unknown';

export function SkillHeader({
  skill,
  internal,
  addTo,
  stored,
}: {
  skill: Skill;
  /** Says "Internal", which tells skills apart only where third-party ones are listed too. */
  internal: boolean;
  /** The "Add to bundle" action, left out for a person who cannot change bundles. */
  addTo?: React.ReactNode;
  /** Left out for a Marketplace declared in files, which GitHub serves. */
  stored?: StoredSource;
}) {
  const { preferences, updatePreferences } = usePreferences();
  const key = skillKey(skill);
  const favourite = preferences.skills.favouriteSkills.includes(key);

  return (
    <PageHeader
      title={skill.title}
      {...(internal && { status: <OriginBadge origin="internal" /> })}
      facts={[
        {
          label: 'Source',
          value:
            stored && stored !== 'unknown' ? (
              <Anchor asChild>
                <Link href={APP_ROUTES.catalogs.source(stored.slug)}>{stored.name}</Link>
              </Anchor>
            ) : skill.repository ? (
              <Anchor href={repoUrl(skill)} target="_blank" rel="noopener noreferrer">
                {skill.repository}
              </Anchor>
            ) : (
              'Uploads'
            ),
        },
        ...(skill.version ? [{ label: 'Version', value: `v${skill.version}` }] : []),
        { label: 'Slug', value: skill.name, mono: true, copy: skill.name },
      ]}
      {...(addTo !== undefined && { primaryAction: addTo })}
      actions={
        <>
          <FavouriteButton
            favourite={favourite}
            onToggle={() => updatePreferences((prev) => toggleFavouriteKey(prev, key))}
          />
          <ShareButton skill={skill} />
          {!stored && (
            <Button asChild variant="outline" size="sm">
              <NewTabLink href={folderUrl(skill)}>
                <Icon name="external-link" size="xs" label="" />
                View source
              </NewTabLink>
            </Button>
          )}
        </>
      }
    />
  );
}
