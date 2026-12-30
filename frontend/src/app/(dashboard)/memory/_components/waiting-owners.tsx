'use client';

/**
 * @tier 3 · memory-scoped. The agents and repositories with proposals that wait for a person, each a
 * link to where they are decided on.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  EmptyState,
  Icon,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { AgentAvatar, RowLink, TimeAgo } from '@keelgate/components';
import type { WaitingOwner } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { useWaitingProposals } from '../../_components/waiting-proposals';
import { TabSection } from '../../agents/_components/tab-section';
import { waitingOwner } from '../_lib/memory-words';

/** Rows before "Show all". */
const SHOWN = 5;

function Owner({ owner: o }: { owner: WaitingOwner }) {
  const { name, href } = waitingOwner(o);
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="cozy"
      position="relative"
      paddingInline="comfortable"
      paddingBlock="cozy"
      minWidth="none"
    >
      <Stack shrink align="center" justify="center" aria-hidden style={{ width: 24, height: 24 }}>
        {o.agent_slug ? (
          <AgentAvatar slug={o.agent_slug} size={24} />
        ) : (
          <Icon name="git-branch" size="sm" color="muted" />
        )}
      </Stack>
      <Stack gap="tight" grow minWidth="none">
        <RowLink href={href}>{name}</RowLink>
        <Text size="caption" color="muted" tabular>
          {plural(o.waiting, 'proposal', 'proposals')}, {o.waiting > 1 && 'the oldest '}from{' '}
          <TimeAgo at={o.oldest_at} />
          {!o.can_decide && '. Others decide'}
        </Text>
      </Stack>
      <Stack shrink aria-hidden>
        <Icon name="chevron-right" size="xs" color="subtle" />
      </Stack>
    </Stack>
  );
}

/** `alone` is for a reader for whom the page holds nothing else: it then says so when nothing waits. */
export function WaitingOwners({ alone }: { alone: boolean }) {
  const { data, error, loading, retry } = useWaitingProposals();
  const [all, setAll] = useState(false);

  if (loading)
    return alone ? (
      <Card>
        <Stack gap="snug" padding="comfortable" role="status" aria-label="Loading proposals">
          <Skeleton shape="line" width="third" size="sm" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
      </Card>
    ) : null;
  if (!data)
    return error ? (
      <Alert variant="error">
        <Stack gap="snug" align="start">
          <Text size="supporting">The proposals that wait did not load.</Text>
          <Button variant="outline" size="sm" onClick={retry}>
            Try again
          </Button>
        </Stack>
      </Alert>
    ) : null;
  if (data.owners.length === 0)
    return alone ? (
      <EmptyState
        icon="library"
        title="No proposal waits"
        description="What runs remember is used at once, unless somebody unknown had a part in the run. Then the agent stands here until a person decides."
      />
    ) : null;

  const rows = all ? data.owners : data.owners.slice(0, SHOWN);
  return (
    <TabSection
      title="Waiting for a decision"
      aside="What runs remember is used at once, unless somebody unknown had a part in the run. Those wait here, with what the nightly tidying suggests."
    >
      <Card>
        <List separator>
          {rows.map((o) => (
            <ListItem key={o.agent_type_id ?? o.repository}>
              <Owner owner={o} />
            </ListItem>
          ))}
        </List>
      </Card>
      {data.owners.length > SHOWN && (
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Button variant="ghost" size="sm" onClick={() => setAll((a) => !a)}>
            {all ? 'Show fewer' : `Show all ${data.owners.length}`}
          </Button>
          {all && data.total > data.owners.length && (
            <Text size="caption" color="muted">
              These wait longest. {data.total - data.owners.length} more are not shown.
            </Text>
          )}
        </Stack>
      )}
    </TabSection>
  );
}
