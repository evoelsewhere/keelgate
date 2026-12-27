'use client';

/** @tier 3: factories-scoped. Heads the form of an agent or a trigger of a repository: a change becomes a pull request. */

import { Fragment, type ReactNode } from 'react';
import { Anchor, Callout, Stack, Text } from '@keelgate/hades';
import { repositoryUrl } from '@keelgate/lib/declarative';
import type { ProposalFactory } from '../_hooks/use-proposal-factory';

export function ProposeNotice({
  into,
  children,
}: {
  into: ProposalFactory;
  /** What still changes at once. */
  children?: ReactNode;
}) {
  const { repository, branch } = into.factory.import!;
  const url = repositoryUrl(`github.com/${repository}`);
  return (
    <Callout variant="info" aria-label="Changes become a pull request">
      <Stack gap="tight">
        <Text size="supporting" weight="strong">
          Changes become a pull request
        </Text>
        <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
          This comes from{' '}
          <Anchor href={url ?? undefined} target="_blank" rel="noopener noreferrer">
            {repository}
            {branch && `@${branch}`}
          </Anchor>
          . Nothing changes here until the pull request is merged and synced.
          {children && <> {children}</>}
        </Text>
        {into.open.length > 0 && (
          <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
            Open already:{' '}
            {into.open.map((p, i) => (
              <Fragment key={p.id}>
                {i > 0 && ', '}
                <Anchor href={p.url} target="_blank" rel="noopener noreferrer">
                  #{p.number} {p.title}
                </Anchor>
              </Fragment>
            ))}
          </Text>
        )}
      </Stack>
    </Callout>
  );
}
