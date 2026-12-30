'use client';

/**
 * @tier 3 · memory-scoped. The memories of one agent or repository: the proposals that wait for a
 * person, those in use, those that ended, the proposals that nobody decided in time, and the retired
 * ones. Used by the agent's Memory tab and the Memory page.
 */

import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Callout,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  EmptyState,
  Icon,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { Memory, MemoryChange, MemoryListResponse, MemoryOwner } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { useWaitingProposals } from '../../_components/waiting-proposals';
import { TabSection } from '../../agents/_components/tab-section';
import { useRead } from '../../agents/_hooks/use-read';
import { daysToConfirm, groupsOf, inUseWords, replacedBy } from '../_lib/memory-words';
import { changeMemory, isStale, isUndecided, memoryFailure } from '../_services/memories-api';
import { MemoryEditor } from './memory-editor';
import { MemoryRow, type MemoryAction } from './memory-row';

/** The request of an action that needs no form. */
const changeFor = (m: Memory, action: Exclude<MemoryAction, 'edit'>): MemoryChange => ({
  version: m.version,
  ...(action === 'confirm' ? { expires_in_days: daysToConfirm(m) } : { decision: action }),
});

function Loading() {
  return (
    <Card>
      <Stack gap="none" role="status" aria-label="Loading memories" aria-busy="true">
        {Array.from({ length: 3 }, (_, i) => (
          <Stack key={i} justify="center" gap="snug" padding="comfortable" style={{ height: 104 }}>
            <Skeleton shape="line" width="two-thirds" size="sm" />
            <Skeleton shape="line" width="half" size="xs" />
            <Skeleton shape="line" width="third" size="xs" />
          </Stack>
        ))}
      </Stack>
    </Card>
  );
}

const STALE = 'Somebody else changed this memory. It is shown as it is now, so look at it again.';

interface MemoryListProps {
  owner: MemoryOwner;
  /** Whose later runs start with the memories, such as "this agent". */
  noun: string;
  /** What the reader needs to change them, completing "You need". */
  permission: string;
}

export function MemoryList({ owner, noun, permission }: MemoryListProps) {
  const { data, error, loading, reload, retry } = useRead<MemoryListResponse>(
    ApiRoute.memories.list(owner),
  );
  const { reload: countWaiting } = useWaitingProposals();
  const timeZone = useTimeZone();
  const [editing, setEditing] = useState<Memory | 'new' | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<string | null>(null);
  const [problem, setProblem] = useState<{ id: string; message: string } | null>(null);
  const [showRetired, setShowRetired] = useState(false);
  const status = useRef<HTMLDivElement>(null);

  // The button that was pressed goes with its row. The words that say what happened take its place,
  // so that the next Tab starts in the list and not at the top of the page.
  useEffect(() => {
    if (done && document.activeElement === document.body)
      status.current?.focus({ preventScroll: true });
  }, [done, data]);

  if (loading) return <Loading />;
  if (!data)
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Memories did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Button variant="outline" size="sm" onClick={retry}>
              Try again
            </Button>
          }
        />
      </Stack>
    );

  const { waiting, undecided, inUse, ended, retired } = groupsOf(data.memories);

  /** What a saved memory is now, as a sentence. Only the list knows whether a run has a place for it. */
  function outcome(m: Memory, list: MemoryListResponse | null): string {
    if (m.state === 'rejected') return 'Rejected. You find it under the retired ones.';
    if (m.state === 'retired') return 'Retired. Runs no longer start with it.';
    const until = fmtDate(m.expires_at, timeZone);
    return list?.memories.find(({ id }) => id === m.id)?.left_out
      ? `Saved, in use until ${until}. No run of ${noun} starts with it, since others come first. Runs find it by searching.`
      : `Saved. Runs of ${noun} start with it until ${until}.`;
  }

  async function act(m: Memory, action: MemoryAction) {
    if (busy) return;
    setDone(null);
    setProblem(null);
    if (action === 'edit') return setEditing(m);
    setBusy(true);
    const res = await changeMemory(m.id, changeFor(m, action));
    if (res.ok) {
      void countWaiting();
      setDone(outcome(res.data, await reload()));
    } else {
      const stale = isStale(res);
      if (stale || isUndecided(res)) await reload();
      setProblem({ id: m.id, message: stale ? STALE : memoryFailure(res) });
    }
    setBusy(false);
  }

  const rows = (memories: Memory[]) => (
    <Card>
      <List separator>
        {memories.map((m) => (
          <ListItem key={m.id}>
            <MemoryRow
              memory={m}
              busy={busy}
              problem={problem?.id === m.id ? problem.message : undefined}
              replaced={replacedBy(m, data.memories)}
              {...(data.can_write && { onAction: (action) => void act(m, action) })}
            />
          </ListItem>
        ))}
      </List>
    </Card>
  );

  const add = data.can_write && data.reaches_runs && (
    <Button
      variant="outline"
      size="sm"
      onClick={() => {
        setDone(null);
        setProblem(null);
        setEditing('new');
      }}
    >
      <Icon name="plus" size="xs" />
      Add
    </Button>
  );
  // A row that is not drawn cannot say what went wrong.
  const hidden =
    problem &&
    !(showRetired ? data.memories : [...waiting, ...inUse, ...ended, ...undecided]).some(
      (m) => m.id === problem.id,
    );
  const nothing = waiting.length + inUse.length + ended.length === 0;

  return (
    <Stack gap="none" minWidth="none">
      {/* Always there, so that a screen reader hears its words change. */}
      <Stack
        ref={status}
        role="status"
        tabIndex={-1}
        style={{ outline: 'none' }}
        {...(done && { paddingBottom: 'comfortable' as const })}
      >
        {done && (
          <Callout variant="success">
            <Text size="supporting">{done}</Text>
          </Callout>
        )}
      </Stack>
      <Stack gap="relaxed" minWidth="none">
        {hidden && <Alert variant="error">{problem.message}</Alert>}
        {error && <Alert variant="error">{`This may be out of date. ${error}`}</Alert>}
        {!data.reaches_runs && (
          <Callout variant="warning">
            <Text size="supporting">
              No run gets these memories: runs know only repositories on the GitHub host of this
              platform. You can retire them, and not add others or bring one back.
            </Text>
          </Callout>
        )}
        {!data.can_write && (
          <Text size="caption" color="muted">
            You can read these memories. To change them you need {permission}.
          </Text>
        )}

        {waiting.length > 0 && (
          <TabSection
            title="Proposals"
            aside="These need a person first: somebody unknown had a part in the run, or the nightly tidying suggests them."
          >
            {rows(waiting)}
          </TabSection>
        )}

        {nothing ? (
          <EmptyState
            icon="library"
            title={retired.length + undecided.length ? 'No memories in use' : 'No memories yet'}
            description={`A memory is a short note that later runs of ${noun} start with, so that they need not find it out again.`}
            action={add}
          />
        ) : (
          <TabSection
            title="In use"
            aside={inUseWords(data, inUse, 'agent_type_id' in owner)}
            action={add}
          >
            {inUse.length > 0 ? (
              rows(inUse)
            ) : (
              <Text size="supporting" color="muted">
                None. Runs of {noun} start without memories.
              </Text>
            )}
          </TabSection>
        )}

        {ended.length > 0 && (
          <TabSection
            title="Ended"
            aside="Their time is up, so no run gets them until somebody says that they are still true."
          >
            {rows(ended)}
          </TabSection>
        )}

        {undecided.length > 0 && (
          <TabSection
            title="Not decided"
            aside="These proposals waited too long to be accepted. Runs may propose the same again."
          >
            {rows(undecided)}
          </TabSection>
        )}

        {retired.length > 0 && (
          <Collapsible open={showRetired} onOpenChange={setShowRetired}>
            <Stack gap="snug">
              <Stack direction="horizontal">
                <CollapsibleTrigger asChild>
                  <Button variant="ghost" size="sm">
                    Retired and rejected ({retired.length})
                    <Icon name={showRetired ? 'chevron-up' : 'chevron-down'} size="2xs" />
                  </Button>
                </CollapsibleTrigger>
              </Stack>
              <CollapsibleContent>{rows(retired)}</CollapsibleContent>
            </Stack>
          </Collapsible>
        )}

        {editing && (
          <MemoryEditor
            owner={owner}
            maxText={data.max_text}
            {...(editing !== 'new' && {
              memory: editing,
              onStale: async () =>
                (await reload())?.memories.find((m) => m.id === editing.id) ?? null,
            })}
            onClose={() => setEditing(null)}
            onSaved={(m) => {
              setEditing(null);
              void countWaiting();
              void reload().then((list) => setDone(outcome(m, list)));
            }}
          />
        )}
      </Stack>
    </Stack>
  );
}
