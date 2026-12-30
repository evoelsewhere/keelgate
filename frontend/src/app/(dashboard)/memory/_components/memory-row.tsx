'use client';

/**
 * @tier 3 · memory-scoped. One memory in its list: its content, where it comes from, what runs said
 * about it, and what the reader may do with it.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Badge,
  Button,
  Callout,
  List,
  ListItem,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime, TimeAgo, useTimeZone } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { Memory } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { visible } from '../../catalogs/_utils/visible';
import {
  STATE_WORDS,
  TRUST_WORDS,
  UNDECIDED_WORDS,
  endedBy,
  isOfRun,
  isSuggested,
  memoryName,
  standing,
  whoIs,
} from '../_lib/memory-words';
import { MemoryText, OutsideWarning } from './memory-text';

export type MemoryAction = 'accept' | 'edit' | 'reject' | 'confirm' | 'retire' | 'restore';

const LABEL: Record<MemoryAction, string> = {
  accept: 'Accept',
  edit: 'Edit',
  reject: 'Reject',
  confirm: 'Still true',
  retire: 'Retire',
  restore: 'Restore',
};

/** What can be done with a memory, by where it stands. */
function actionsOf(m: Memory): MemoryAction[] {
  switch (m.state) {
    case 'proposed':
      return m.undecided ? ['reject'] : ['accept', 'edit', 'reject'];
    case 'active':
      // The advice brings its own two.
      return m.advice ? ['edit'] : ['edit', 'confirm', 'retire'];
    default:
      return ['restore'];
  }
}

/** "run 2b4e8c1d", a link where the agent of the run is known. */
function RunLink({ runId, slug }: { runId: string; slug: string | undefined }) {
  const label = `run ${runId.slice(0, 8)}`;
  if (!slug) return <>{label}</>;
  return (
    <Anchor asChild size="inherit">
      <Link href={APP_ROUTES.agents.run(slug, runId)} prefetch={false}>
        {label}
      </Link>
    </Anchor>
  );
}

function Fact({ children }: { children: ReactNode }) {
  return (
    <Text as="span" size="caption" color="muted" tabular style={{ lineHeight: 1.5 }}>
      {children}
    </Text>
  );
}

/** Who wrote the memory and what it came from, then its end and its use. */
function Facts({ memory: m }: { memory: Memory }) {
  const timeZone = useTimeZone();
  const run = m.run_id && <RunLink runId={m.run_id} slug={m.run_agent} />;
  const suggested = isSuggested(m);
  return (
    <Stack direction="horizontal" gap="comfortable" wrap style={{ rowGap: 4 }}>
      {m.state === 'proposed' ? (
        <Fact>
          {suggested ? 'Suggested by the nightly tidying' : TRUST_WORDS[m.trust]}
          {run && <>, {run}</>}
        </Fact>
      ) : (
        <Fact>
          {suggested ? 'Suggested by' : 'Written by'} {whoIs(m.author)}
          {(suggested || m.trust !== 'person') &&
            m.decided_by &&
            m.state === 'active' &&
            !isOfRun(m) && <>, accepted by {whoIs(m.decided_by)}</>}
          {run && <>, from {run}</>}
        </Fact>
      )}
      {m.state === 'proposed' && (
        <Fact>
          Proposed <TimeAgo at={m.created_at} />
        </Fact>
      )}
      {m.state === 'proposed' && !m.undecided && <Fact>{standing(m, timeZone)}</Fact>}
      {m.state === 'active' && (
        <Fact>
          {m.expired ? 'Ended' : 'Ends'} <LocalTime at={m.expires_at} />
        </Fact>
      )}
      {(m.state === 'retired' || m.state === 'rejected') && (
        <Fact>
          {m.state === 'retired' ? 'Retired' : 'Rejected'}
          {m.decided_by && ` ${endedBy(m.decided_by)}`}
          {m.decided_at && (
            <>
              {' '}
              on <LocalTime at={m.decided_at} />
            </>
          )}
        </Fact>
      )}
      {m.state !== 'proposed' && (
        <Fact>{m.runs ? `Given to ${plural(m.runs, 'run', 'runs')}` : 'No run got it yet'}</Fact>
      )}
      {m.left_out && <Fact>No run starts with it, since others come first</Fact>}
      {m.helped > 0 && <Fact>Helped {m.helped}</Fact>}
      {m.wrong > 0 && <Fact>Wrong {m.wrong}</Fact>}
    </Stack>
  );
}

/** What runs found instead, in their own words. */
function Wrongs({ memory: m }: { memory: Memory }) {
  return (
    <Callout variant="warning">
      <Stack gap="snug">
        <Text size="supporting" weight="emphasis">
          {plural(m.wrong, 'run says', 'runs say')} that this is wrong
        </Text>
        <List gap="snug">
          {m.wrongs.map((reason, i) => (
            <ListItem key={i}>
              <Text
                size="caption"
                color="muted"
                preserveWhitespace
                style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}
              >
                “{visible(reason)}”
              </Text>
            </ListItem>
          ))}
        </List>
        {m.wrong > m.wrongs.length && m.wrongs.length > 0 && (
          <Text size="caption" color="muted">
            The latest {m.wrongs.length} are shown.
          </Text>
        )}
      </Stack>
    </Callout>
  );
}

/** What the nightly tidying thinks of a memory in use, with the two answers a person can give. */
function Advice({
  memory: m,
  busy,
  onAction,
}: {
  memory: Memory;
  busy: boolean;
  onAction?: ((action: MemoryAction) => void) | undefined;
}) {
  return (
    <Callout variant="warning">
      <Stack gap="snug">
        <Text size="supporting" weight="emphasis">
          The nightly tidying suggests to retire this
        </Text>
        <Text
          size="caption"
          color="muted"
          preserveWhitespace
          style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}
        >
          {visible(m.advice ?? '')}
        </Text>
        {onAction && (
          <Stack direction="horizontal" gap="snug">
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              aria-label={`Retire: ${memoryName(m.text)}`}
              onClick={() => onAction('retire')}
            >
              Retire
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              aria-label={`Keep: ${memoryName(m.text)}`}
              onClick={() => onAction('confirm')}
            >
              Keep
            </Button>
          </Stack>
        )}
      </Stack>
    </Callout>
  );
}

function Column({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="snug" minWidth="none" style={{ flex: '1 1 0' }}>
      <Text size="caption" color="muted">
        {title}
      </Text>
      {children}
    </Stack>
  );
}

/**
 * A proposal beside the memories that it was written from. It cannot be accepted once one of them is retired. A rejected
 * one is still a proposal: to restore it is to accept it.
 */
function Replacement({ memory: m, replaced }: { memory: Memory; replaced: Memory[] }) {
  const gone = replaced.some((old) => old.state !== 'active');
  const which = replaced.length === 1 ? 'this one' : `these ${replaced.length}`;
  const retires =
    m.state === 'rejected' ? `Restoring it would retire ${which}` : `Retires ${which}`;
  return (
    <Stack direction={{ base: 'vertical', lg: 'horizontal' }} gap="relaxed" minWidth="none">
      <Column title="New text">
        <MemoryText memory={m} />
      </Column>
      <Column title={gone || m.undecided ? 'Written in place of' : retires}>
        <List gap="cozy">
          {replaced.map((old) => (
            <ListItem key={old.id}>
              <Text
                size="supporting"
                color="muted"
                preserveWhitespace
                style={{ overflowWrap: 'anywhere' }}
              >
                {visible(old.text)}
              </Text>
              {old.state !== 'active' && (
                <Badge variant="muted" size="sm">
                  {STATE_WORDS[old.state]} since
                </Badge>
              )}
            </ListItem>
          ))}
        </List>
        {gone && !m.undecided && (
          <Text size="caption" color="muted">
            It cannot come into use, since its text would bring back what is retired. Write what is
            still true yourself.
          </Text>
        )}
      </Column>
    </Stack>
  );
}

export function MemoryRow({
  memory: m,
  replaced,
  problem,
  busy,
  onAction,
}: {
  memory: Memory;
  /** The memories that this one was written in place of. */
  replaced: Memory[];
  /** Why the last action on this memory did not work. */
  problem?: string | undefined;
  busy: boolean;
  /** Absent when the reader may only read. */
  onAction?: (action: MemoryAction) => void;
}) {
  const proposal = m.state === 'proposed' || m.state === 'rejected';
  const waits = m.state === 'proposed' && !m.undecided;
  return (
    <Stack gap="cozy" padding="comfortable" minWidth="none">
      {(m.state === 'rejected' || m.undecided) && (
        <Stack direction="horizontal">
          <Badge variant="muted" size="sm">
            {m.undecided ? UNDECIDED_WORDS : STATE_WORDS.rejected}
          </Badge>
        </Stack>
      )}
      {proposal && replaced.length > 0 ? (
        <Replacement memory={m} replaced={replaced} />
      ) : (
        <MemoryText memory={m} />
      )}
      <Facts memory={m} />
      {waits && m.trust === 'outside' && <OutsideWarning suggested={isSuggested(m)} />}
      {m.state === 'active' && m.advice && <Advice memory={m} busy={busy} onAction={onAction} />}
      {m.wrong > 0 && <Wrongs memory={m} />}
      {onAction && (
        <Stack direction="horizontal" gap="snug" wrap>
          {actionsOf(m).map((action, i) => {
            const label = waits && action === 'edit' ? 'Edit and accept' : LABEL[action];
            return (
              <Button
                key={action}
                variant={i === 0 ? 'outline' : 'ghost'}
                size="sm"
                disabled={busy}
                aria-label={`${label}: ${memoryName(m.text)}`}
                onClick={() => onAction(action)}
              >
                {label}
              </Button>
            );
          })}
        </Stack>
      )}
      {problem && <Alert variant="error">{problem}</Alert>}
    </Stack>
  );
}
