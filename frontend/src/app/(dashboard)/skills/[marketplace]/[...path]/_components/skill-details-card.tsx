'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The side cards that say what the skill asks for
 * and which copy of it this is.
 */

import { Anchor, Card, CardContent, CardHeader, FactList, Stack, Text } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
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
}: {
  skill: Skill;
  marketplace?: Marketplace;
}) {
  return (
    <Card>
      <CardHeader compact title="Details" divider />
      <CardContent padded>
        <FactList
          facts={[
            { label: 'Ref', value: refLabel(skill.ref), mono: true },
            { label: 'Commit', value: skill.commit.slice(0, SHORT_COMMIT), mono: true },
            {
              label: 'Folder',
              value: (
                <Anchor href={folderUrl(skill)} target="_blank" rel="noopener noreferrer">
                  {skill.path}
                </Anchor>
              ),
              mono: true,
            },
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
