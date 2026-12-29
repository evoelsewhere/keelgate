'use client';

/**
 * @tier 3 · run-page-scoped. The line of the rail's set-up about memories: how many memories the run started with,
 * and a dialog with each as the run got it, what the run said about it, those it found later and the
 * one it proposed.
 */

import { type ReactNode } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Badge,
  Card,
  Grid,
  Heading,
  Icon,
  List,
  ListItem,
  Stack,
  Text,
} from '@keelgate/hades';
import { MemoryText } from '@keelgate/app/(dashboard)/memory/_components/memory-text';
import { STATE_WORDS, repositoryLabel } from '@keelgate/app/(dashboard)/memory/_lib/memory-words';
import { visible } from '@keelgate/app/(dashboard)/catalogs/_utils/visible';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { GivenMemory, Memory, RunMemoriesResponse } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { useRunRead } from '../_hooks/use-run-read';
import { RailMore } from './rail-more';
import { SetupRow } from './setup-row';

const count = (n: number) => plural(n, 'memory', 'memories');

/** "For example-org/platform" or "For this agent". */
const ownerWords = (m: { repository?: string }) =>
  `For ${m.repository ? repositoryLabel(m.repository) : 'this agent'}`;

/** What the run said about a memory it got. */
function Feedback({ memory: m }: { memory: GivenMemory }) {
  if (!m.feedback)
    return (
      <Text size="caption" color="muted">
        The run did not say whether it helped.
      </Text>
    );
  const wrong = m.feedback === 'wrong';
  return (
    <Stack direction="horizontal" align="start" gap="snug">
      <Stack shrink style={{ paddingTop: 2 }}>
        <Icon
          name={wrong ? 'thumbs-down' : 'thumbs-up'}
          size="xs"
          color={wrong ? 'status-error' : 'status-healthy'}
        />
      </Stack>
      <Text
        size="caption"
        preserveWhitespace
        style={{ overflowWrap: 'anywhere', lineHeight: 1.5, minWidth: 0 }}
      >
        {wrong ? 'The run said that it is wrong' : 'The run said that it helped'}
        {m.feedback_reason && `: “${visible(m.feedback_reason)}”`}
      </Text>
    </Stack>
  );
}

function Given({ memory: m }: { memory: GivenMemory }) {
  // A memory that a run got was in use then, so any other state came later.
  const since = [
    m.changed_since && 'Changed since',
    m.state !== 'active' && `${STATE_WORDS[m.state]} since`,
  ].filter((words) => typeof words === 'string');
  return (
    <Stack gap="snug" padding="comfortable" minWidth="none">
      <MemoryText memory={m} />
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
          {ownerWords(m)}
        </Text>
        {since.map((words) => (
          <Badge key={words} variant="muted" size="sm">
            {words}
          </Badge>
        ))}
      </Stack>
      <Feedback memory={m} />
    </Stack>
  );
}

/** Where the memories of the owner are kept and decided on. */
const ownerHref = (m: { repository?: string }, slug: string) =>
  m.repository
    ? APP_ROUTES.memory.repository(m.repository)
    : `${APP_ROUTES.agents.detail(slug)}?tab=memory`;

function Proposal({ memory: m, slug }: { memory: Memory; slug: string }) {
  return (
    <Stack gap="snug" padding="comfortable" minWidth="none">
      <MemoryText memory={m} />
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Badge variant={m.state === 'proposed' ? 'pending' : 'muted'} size="sm">
          {STATE_WORDS[m.state]}
        </Badge>
        <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
          {ownerWords(m)}
        </Text>
        <Anchor asChild size="sm">
          <Link href={ownerHref(m, slug)} prefetch={false}>
            {m.state === 'proposed' ? 'Decide on it' : 'Open its list'}
          </Link>
        </Anchor>
      </Stack>
    </Stack>
  );
}

/** A column where each group has 320px, else one. */
const GROUPS = 'repeat(auto-fit, minmax(min(100%, 320px), 1fr))';

function Group({ title, children }: { title: string; children: ReactNode[] }) {
  if (!children.length) return null;
  return (
    <Stack gap="snug" role="region" aria-label={title} minWidth="none">
      <Heading variant="label" asChild>
        <Stack role="heading" aria-level={3}>
          {title}
        </Stack>
      </Heading>
      <Card>
        <List separator>
          {children.map((child, i) => (
            <ListItem key={i}>{child}</ListItem>
          ))}
        </List>
      </Card>
    </Stack>
  );
}

/** "2, 1 helped", or what is left to say of a run that got none. */
function memoriesWords(data: RunMemoriesResponse | null | undefined): string {
  const got = data?.memories ?? [];
  if (!got.length) return '1 proposed';
  // A memory that changed while the run worked is there in each version that the run read.
  const memories = new Set(got.map((m) => m.id)).size;
  const helped = got.filter((m) => m.feedback === 'helped').length;
  const wrong = got.filter((m) => m.feedback === 'wrong').length;
  return [`${memories}`, helped > 0 && `${helped} helped`, wrong > 0 && `${wrong} wrong`]
    .filter(Boolean)
    .join(', ');
}

/** Nothing for a run that got no memory and proposed none. */
export function RailMemories({ runId, slug }: { runId: string; slug: string }) {
  const { data, reload } = useRunRead<RunMemoriesResponse>(ApiRoute.runs.memories(runId));
  const atStart = data?.memories.filter((m) => m.given === 'start') ?? [];
  const found = data?.memories.filter((m) => m.given === 'recall') ?? [];
  const proposal = data?.proposal ?? null;
  const facts = [
    atStart.length > 0 && `Started with ${count(atStart.length)}`,
    found.length > 0 && `Found ${count(found.length)} by searching`,
    proposal && 'Proposed a memory',
  ].filter((fact) => typeof fact === 'string');
  const [main, ...rest] = facts;
  if (!main) return null;
  return (
    <SetupRow label="Memories" value={memoriesWords(data)}>
      <RailMore
        label={main}
        title="Memories of this run"
        description="Each as the run got it."
        notes={
          rest.length > 0 && (
            <Stack gap="tight" paddingTop="snug">
              {rest.map((fact) => (
                <Text key={fact} size="caption" color="muted">
                  {fact}
                </Text>
              ))}
            </Stack>
          )
        }
        // The run may have said more since the last read.
        onOpen={() => void reload()}
        wide
      >
        {/* The groups stand side by side where there is room; one alone takes the width. */}
        <Grid gap="relaxed" style={{ gridTemplateColumns: GROUPS, alignItems: 'start' }}>
          <Group title="Started with">
            {atStart.map((m) => (
              <Given key={`${m.id} ${m.version}`} memory={m} />
            ))}
          </Group>
          <Group title="Found by searching">
            {found.map((m) => (
              <Given key={`${m.id} ${m.version}`} memory={m} />
            ))}
          </Group>
          <Group title="Proposed by this run">
            {proposal ? [<Proposal key={proposal.id} memory={proposal} slug={slug} />] : []}
          </Group>
        </Grid>
      </RailMore>
    </SetupRow>
  );
}
