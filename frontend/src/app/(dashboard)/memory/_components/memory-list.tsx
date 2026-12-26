'use client';

/**
 * @tier 3 · memory-scoped. The memories of one agent or repository: the proposals that wait for a
 * person, those in use, those that ended, and the retired ones. Used by the agent's Memory tab and
 * the Memory page.
 */

import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
  Alert,
  Button,
  Callout,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  EmptyState,
  Heading,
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
import { useRead } from '../../agents/_hooks/use-read';
import { DEFAULT_DAYS, groupsOf } from '../_lib/memory-words';
import { changeMemory, memoryFailure } from '../_services/memories-api';
import { MemoryEditor } from './memory-editor';
import { MemoryRow, type MemoryAction } from './memory-row';

/** The request of each action that needs no form. */
const CHANGE: Record<Exclude<MemoryAction, 'edit'>, Omit<MemoryChange, 'version'>> = {
  accept: { decision: 'accept' },
  reject: { decision: 'reject' },
  retire: { decision: 'retire' },
  restore: { decision: 'restore' },
  confirm: { expires_in_days: DEFAULT_DAYS },
};

function Section({
  title,
  aside,
  action,
  children,
}: {
  title: string;
  aside?: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Stack gap="snug" role="region" aria-label={title} minWidth="none">
      <Stack direction="horizontal" align="center" justify="between" gap="comfortable">
        <Stack gap="tight" minWidth="none">
          <Heading variant="label" asChild>
            <Stack role="heading" aria-level={2}>
              {title}
            </Stack>
          </Heading>
          {aside && (
            <Text size="supporting" color="muted" tabular>
              {aside}
            </Text>
          )}
        </Stack>
        {action && <Stack shrink>{action}</Stack>}
      </Stack>
      {children}
    </Stack>
  );
}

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
  /** The agent's slug, for the links to its runs. */
  slug?: string;
  /** Whose later runs start with the memories, such as "this agent". */
  noun: string;
  /** What the reader needs to change them, completing "You need". */
  permission: string;
}

export function MemoryList({ owner, slug, noun, permission }: MemoryListProps) {
  const { data, error, loading, reload, retry } = useRead<MemoryListResponse>(
    ApiRoute.memories.list(owner),
  );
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

  const { waiting, inUse, ended, retired } = groupsOf(data.memories);

  /** What a saved memory is now, as a sentence. */
  function outcome(m: Memory): string {
    if (m.state === 'rejected') return 'Rejected. You find it under the retired ones.';
    if (m.state === 'retired') return 'Retired. Runs no longer start with it.';
    return `Saved. Runs of ${noun} start with it until ${fmtDate(m.expires_at, timeZone)}.`;
  }

  async function act(m: Memory, action: MemoryAction) {
    if (busy) return;
    setDone(null);
    setProblem(null);
    if (action === 'edit') return setEditing(m);
    setBusy(true);
    const res = await changeMemory(m.id, { version: m.version, ...CHANGE[action] });
    if (res.ok) {
      await reload();
      setDone(outcome(res.data));
    } else {
      // A 409 also says that there is no room, and then the memory is as the reader saw it.
      const now = (res.status === 409 ? await reload() : null)?.memories.find((x) => x.id === m.id);
      const changed = now && (now.version !== m.version || now.state !== m.state);
      setProblem({ id: m.id, message: changed ? STALE : memoryFailure(res) });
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
              {...(slug && { slug })}
              {...(data.can_write && { onAction: (action) => void act(m, action) })}
            />
          </ListItem>
        ))}
      </List>
    </Card>
  );

  const add = data.can_write && (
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
    !(showRetired ? data.memories : [...waiting, ...inUse, ...ended]).some(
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
        {!data.can_write && (
          <Text size="caption" color="muted">
            You can read these memories. To change them you need {permission}.
          </Text>
        )}

        {waiting.length > 0 && (
          <Section
            title="Proposals"
            aside="Runs proposed these. No run gets one before a person accepts it."
          >
            {rows(waiting)}
          </Section>
        )}

        {nothing ? (
          <EmptyState
            icon="library"
            title={retired.length ? 'No memories in use' : 'No memories yet'}
            description={`A memory is a short note that later runs of ${noun} start with, so that they need not find it out again.`}
            action={add}
          />
        ) : (
          <Section
            title="In use"
            aside={`${inUse.length} of ${data.max_active} at most`}
            action={add}
          >
            {inUse.length > 0 ? (
              rows(inUse)
            ) : (
              <Text size="supporting" color="muted">
                None. Runs of {noun} start without memories.
              </Text>
            )}
          </Section>
        )}

        {ended.length > 0 && (
          <Section
            title="Ended"
            aside="Their time is up, so no run gets them until somebody says that they are still true."
          >
            {rows(ended)}
          </Section>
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
              setDone(outcome(m));
              void reload();
            }}
          />
        )}
      </Stack>
    </Stack>
  );
}
