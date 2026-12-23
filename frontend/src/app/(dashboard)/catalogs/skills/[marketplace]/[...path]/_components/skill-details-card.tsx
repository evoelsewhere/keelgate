'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The side cards that say what the skill asks for
 * and which copy of it this is.
 */

import Link from 'next/link';
import { Anchor, Card, CardContent, CardHeader, FactList, Stack, Text } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Marketplace, Skill } from '@keelgate/shared/api';
import { SHORT_COMMIT, folderUrl, refLabel } from './skill-header';

export function SkillToolsCard({ tools }: { tools: string[] }) {
  return (
    <Card>
      <CardHeader compact title="Tools it asks for" divider />
      <CardContent padded>
        {tools.length === 0 ? (
          <Text size="supporting" color="muted">
            None
          </Text>
        ) : (
          <Stack gap="tight">
            {tools.map((tool) => (
              <Text key={tool} size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
                {tool}
              </Text>
            ))}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}

export function SkillDetailsCard({
  skill,
  marketplace,
  stored = false,
}: {
  skill: Skill;
  marketplace?: Marketplace;
  /** Imported or uploaded: its version is a hash over the stored files, not a commit. */
  stored?: boolean;
}) {
  return (
    <Card>
      <CardHeader compact title="Details" divider />
      <CardContent padded>
        <FactList
          facts={[
            // An upload has no repository, so no ref.
            ...(skill.repository ? [{ label: 'Ref', value: refLabel(skill.ref), mono: true }] : []),
            {
              label: stored ? 'Version' : 'Commit',
              value: skill.commit.slice(0, SHORT_COMMIT),
              mono: true,
            },
            {
              label: 'Folder',
              value: stored ? (
                skill.path
              ) : (
                <Anchor href={folderUrl(skill)} target="_blank" rel="noopener noreferrer">
                  {skill.path}
                </Anchor>
              ),
              mono: true,
            },
            ...(skill.plugins?.length
              ? [
                  {
                    label: skill.plugins.length > 1 ? 'Plugins' : 'Plugin',
                    value: (
                      <Stack gap="tight">
                        {skill.plugins.map(({ source, name }) => (
                          <Anchor key={`${source}/${name}`} asChild>
                            <Link href={APP_ROUTES.catalogs.plugin(source, name)}>{name}</Link>
                          </Anchor>
                        ))}
                      </Stack>
                    ),
                  },
                ]
              : []),
            ...(skill.tags.length ? [{ label: 'Tags', value: skill.tags.join(', ') }] : []),
            ...(marketplace?.syncedAt
              ? [{ label: 'Synced', value: <TimeAgo at={marketplace.syncedAt} /> }]
              : []),
          ]}
        />
      </CardContent>
    </Card>
  );
}
