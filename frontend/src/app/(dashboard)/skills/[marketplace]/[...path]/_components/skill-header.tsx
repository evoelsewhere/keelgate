'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page's header: its name, where it comes
 * from, and what a person can do with it.
 */

import { Anchor, Button, Icon } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import type { Skill } from '@keelgate/shared/api';
import { usePreferences } from '../../../../_preferences/preferences-context';
import { FavouriteButton, OriginBadge, ShareButton } from '../../../_components/skill-chips';
import { skillKey, toggleFavouriteKey } from '../../../_types';

export const SHORT_COMMIT = 7;

/** The ref as the resource names it; an empty ref follows the repository's default branch. */
export const refLabel = (ref: string) => ref || 'default branch';

const encode = (value: string) => value.split('/').map(encodeURIComponent).join('/');

export const repoUrl = (skill: Skill) => `https://github.com/${encode(skill.repository)}`;

/** The skill folder on its host at the served commit, the same files this page shows. */
export function folderUrl(skill: Skill): string {
  const at = skill.commit || skill.ref || 'HEAD';
  return `${repoUrl(skill)}/tree/${encode(at)}/${encode(skill.path)}`;
}

export function SkillHeader({
  skill,
  internal,
  addTo,
}: {
  skill: Skill;
  /** Says "Internal", which tells skills apart only where third-party ones are listed too. */
  internal: boolean;
  /** The "Add to bundle" action, left out for a person who cannot change bundles. */
  addTo?: React.ReactNode;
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
          value: (
            <Anchor href={repoUrl(skill)} target="_blank" rel="noopener noreferrer">
              {skill.repository}
            </Anchor>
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
          <Button asChild variant="outline" size="sm">
            <a href={folderUrl(skill)} target="_blank" rel="noopener noreferrer">
              <Icon name="external-link" size="xs" label="" />
              View source
            </a>
          </Button>
        </>
      }
    />
  );
}
