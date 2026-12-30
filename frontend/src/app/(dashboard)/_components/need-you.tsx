'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The one figure of the top bar: how much needs a person, which is
 * runs that wait for a reply or failed in the last 24 hours, and memory proposals that the person may
 * decide on. It opens a list of the runs, with one line for the proposals.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';
import {
  Button,
  Icon,
  NavItem,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Show,
  Skeleton,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { AgentAvatar, RUN_AVATAR_STATE, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { RunsPageResponse, RunWithAttribution } from '@keelgate/shared/api';
import { runTitle, shortElapsed } from '../agents/_types';
import { toDecide } from '../memory/_lib/memory-words';
import { isWaiting, useLiveWork } from './live-work';
import { useWaitingProposals } from './waiting-proposals';

const DAY_MS = 86_400_000;
/** Of each kind; the links under the list lead to the rest. */
const ROWS = 5;

const runsUrl = (state: string) =>
  `${ApiRoute.runs.list()}?${new URLSearchParams({ state, limit: String(ROWS) }).toString()}`;

async function readRuns(state: string): Promise<RunWithAttribution[]> {
  const res = await fetch(runsUrl(state));
  if (!res.ok) throw new Error(`runs answered ${res.status}`);
  return ((await res.json()) as RunsPageResponse).data;
}

const endedAt = (run: RunWithAttribution) => run.completed_at ?? run.updated_at;

function NeedRow({
  run,
  now,
  onOpen,
}: {
  run: RunWithAttribution;
  now: number;
  onOpen: () => void;
}) {
  const slug = run.agent_slug ?? run.agent_type_id;
  const waiting = isWaiting(run);
  const since = waiting ? run.updated_at : endedAt(run);
  return (
    <NavItem
      icon={<AgentAvatar slug={slug} size={24} state={RUN_AVATAR_STATE[run.state]} />}
      asChild
    >
      <Link href={APP_ROUTES.agents.run(slug, run.id)} prefetch={false} onClick={onOpen}>
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Stack gap="tight" grow minWidth="none">
            <Text as="span" size="supporting" weight="emphasis" truncate>
              {runTitle({ summary: run.summary ?? null, state: run.state }).text}
            </Text>
            <Text as="span" size="micro" color="subtle" truncate>
              {`${run.agent_name ?? slug} ${waiting ? 'waits for a reply' : 'failed'}`}
            </Text>
          </Stack>
          <StatusDot status={waiting ? 'degraded' : 'error'} size="sm" />
          <Text as="span" size="micro" color="subtle" tabular>
            {shortElapsed(now - Date.parse(since))}
          </Text>
        </Stack>
      </Link>
    </NavItem>
  );
}

/** Read when the list opens, so a page that nobody opens it on asks for nothing. */
function NeedList({ onOpen }: { onOpen: () => void }) {
  const now = useNow();
  const [runs, setRuns] = useState<RunWithAttribution[] | 'failed' | null>(null);
  useEffect(() => {
    let gone = false;
    Promise.all([readRuns('idle'), readRuns('failed')]).then(
      ([waiting, failed]) => {
        const recent = failed.filter((run) => Date.now() - Date.parse(endedAt(run)) < DAY_MS);
        if (!gone) setRuns([...waiting, ...recent]);
      },
      () => {
        if (!gone) setRuns('failed');
      },
    );
    return () => {
      gone = true;
    };
  }, []);

  if (runs === null) {
    return (
      <Stack gap="snug" padding="snug" role="status" aria-label="Loading runs" aria-busy="true">
        <Skeleton shape="block" size="md" width="full" />
        <Skeleton shape="block" size="md" width="full" />
      </Stack>
    );
  }
  if (runs === 'failed' || runs.length === 0) {
    return (
      <Stack padding="snug" role={runs === 'failed' ? 'alert' : 'status'}>
        <Text size="supporting" color="muted">
          {runs === 'failed' ? 'The runs did not load. Open the list below.' : 'Nothing needs you.'}
        </Text>
      </Stack>
    );
  }
  return (
    <Stack gap="none">
      {runs.map((run) => (
        <NeedRow key={run.id} run={run} now={now} onOpen={onOpen} />
      ))}
    </Stack>
  );
}

function ProposalsRow({
  proposals,
  onOpen,
}: {
  proposals: NonNullable<ReturnType<typeof toDecide>>;
  onOpen: () => void;
}) {
  return (
    <NavItem
      // As wide as an agent's avatar, so that the words line up with those of the runs.
      icon={
        <Stack align="center" justify="center" style={{ width: 24, height: 24 }}>
          <Icon name="library" size="sm" color="muted" />
        </Stack>
      }
      asChild
    >
      <Link href={proposals.href} prefetch={false} onClick={onOpen}>
        <Stack gap="tight" minWidth="none">
          <Text as="span" size="supporting" weight="emphasis" truncate>
            {proposals.title}
          </Text>
          <Text as="span" size="micro" color="subtle" truncate>
            {proposals.detail}
          </Text>
        </Stack>
      </Link>
    </NavItem>
  );
}

const runs = (n: number, does: string, do_: string) =>
  n === 1 ? `1 run ${does}` : `${n} runs ${do_}`;

export function NeedYou() {
  const { counts } = useLiveWork();
  const [open, setOpen] = useState(false);
  const { waiting = 0, failed = 0 } = counts ?? {};
  const proposals = toDecide(useWaitingProposals().data);
  const ofRuns = waiting + failed;
  const total = ofRuns + (proposals?.count ?? 0);
  if (total === 0) return null;

  const said = [
    waiting > 0 && runs(waiting, 'waits for a reply', 'wait for a reply'),
    failed > 0 && `${runs(failed, 'failed', 'failed')} in the last 24 hours`,
    proposals?.title,
  ].filter(Boolean);
  const close = () => setOpen(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" aria-label={said.join(', ')}>
          <StatusDot status={failed > 0 ? 'error' : 'degraded'} size="sm" />
          <Text as="span" size="caption" color="muted" tabular>
            {total}
            <Show above="sm" display="inline">
              {total === 1 ? ' needs you' : ' need you'}
            </Show>
          </Text>
        </Button>
      </PopoverTrigger>
      <PopoverContent wide align="end" aria-label="What needs you" style={{ outline: 'none' }}>
        <Stack gap="snug">
          <Stack gap="none">
            {ofRuns > 0 && <NeedList onOpen={close} />}
            {proposals && <ProposalsRow proposals={proposals} onOpen={close} />}
          </Stack>
          {ofRuns > 0 && (
            <Stack direction="horizontal" gap="tight" wrap>
              {waiting > 0 && (
                <Button variant="muted" size="xs" asChild>
                  <Link href={`${APP_ROUTES.runs}?quick=waiting`} onClick={close}>
                    All waiting
                  </Link>
                </Button>
              )}
              {failed > 0 && (
                <Button variant="muted" size="xs" asChild>
                  <Link href={`${APP_ROUTES.runs}?quick=failed`} onClick={close}>
                    All failed
                  </Link>
                </Button>
              )}
            </Stack>
          )}
        </Stack>
      </PopoverContent>
    </Popover>
  );
}
