'use client';

/**
 * @tier 3 — run-page-scoped. The composer a live run floats over the foot of its thread: what the
 * agent is doing now with the button that ends the run, the messages waiting for its next step, and
 * the message field with Send or Stop.
 */

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import Link from 'next/link';
import {
  Button,
  ConfirmDialog,
  EMPTY_MENTION_VALUE,
  Icon,
  SETTLE_EASING,
  Stack,
  Text,
  type MentionFieldValue,
} from '@keelgate/hades';
import { PermissionHint } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { Composer as MessageComposer } from '../../../../../_components/composer';
import { sendBlocker, trimmed } from '../../../../../_lib/tags';
import { useTagSearch } from '../../../../../_lib/use-tag-search';
import { carryDraft } from '../../../../../chat/_lib/hand-over';
import { useRunContext } from '../_context/run-context';
import { useRunLayout } from '../_lib/run-layout';
import { ENDED, type RunView } from '../_lib/run-view';
import { columnStyle, COMPOSER_MOVE_MS, EDGE, NOWRAP, RING } from '../_lib/run-styles';

/** The composer's frame, which a new chat's composer shares. */
export const BOX = {
  boxShadow: RING,
  borderRadius: 10,
  background: 'var(--color-surface)',
} as const;

/** Send and Stop share one square: 32px, or 40px on a phone where it is a touch target. */
const actionStyle = (phone: boolean) =>
  ({
    width: phone ? 40 : 32,
    height: phone ? 40 : 32,
    borderRadius: 8,
    flexShrink: 0,
    padding: 0,
    border: 'none',
  }) as const;

/** The accent square that sends the message, muted until there is something to send. */
export function SendButton({ ready, onClick }: { ready: boolean; onClick: () => void }) {
  const phone = useRunLayout() === 'phone';
  return (
    <Button
      disabled={!ready}
      aria-label="Send"
      onClick={onClick}
      style={{
        ...actionStyle(phone),
        background: ready ? 'var(--color-accent)' : 'var(--color-surface-overlay)',
        color: ready ? 'var(--color-accent-foreground)' : 'var(--color-subtle)',
      }}
    >
      <Icon name="arrow-up" size="xs" label="" />
    </Button>
  );
}

function StopIcon() {
  return (
    <svg width="12" height="12" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
      <rect x="4" y="4" width="16" height="16" rx="2" />
    </svg>
  );
}

/** Messages sent while the agent works, waiting for its next step. */
function Pending({ run }: { run: RunView }) {
  return (
    <Stack gap="tight" style={{ padding: '8px 0', boxShadow: EDGE.bottom }}>
      {run.queued.map((q) => (
        <Stack
          key={q.id}
          direction="horizontal"
          align="center"
          gap="snug"
          style={{ padding: '0 14px' }}
        >
          <Icon name="clock" size="2xs" color="subtle" label="" />
          <Text size="supporting" color="muted" truncate style={{ flex: 1, minWidth: 0 }}>
            {q.text}
          </Text>
          <Text size="caption" color="subtle" style={NOWRAP}>
            Next step
          </Text>
        </Stack>
      ))}
    </Stack>
  );
}

/**
 * The composer offers only what the API does: one message, read at the agent's next step while it
 * works, and Stop, which ends the turn. A strip on top says what the agent is doing now.
 */
export function Composer({
  run,
  enterFrom,
  onWriting,
}: {
  run: RunView;
  enterFrom?: DOMRect;
  /** Told whether the field holds a message that was not sent. */
  onWriting?: (writing: boolean) => void;
}) {
  const {
    addHumanMessage,
    interruptRun,
    canSteer,
    isStarting,
    isPending,
    stopError,
    refusedAsEnded,
    returned = null,
    agentType,
  } = useRunContext();
  const phone = useRunLayout() === 'phone';
  // The refusal of an ended run can come after the page took its composer away.
  const [draft, setDraft] = useState<MentionFieldValue>(
    (refusedAsEnded && returned?.draft) || EMPTY_MENTION_VALUE,
  );
  const [problem, setProblem] = useState<string | null>(null);
  const [focused, setFocused] = useState(false);
  // A message the run refused comes back into the field, before anything typed since.
  const [seenReturned, setSeenReturned] = useState(returned);
  if (returned !== seenReturned) {
    setSeenReturned(returned);
    if (returned) {
      setDraft(after(returned.draft, draft));
      setProblem(returned.error);
    }
  }
  // The list of things to tag is for those who may start runs of this agent.
  const search = useTagSearch(agentType?.can_run ? agentType.id : undefined, run.id);
  const text = draft.text;
  const writing = !!text.trim();
  useEffect(() => onWriting?.(writing), [onWriting, writing]);

  // A composer handed over by the chat page moves here from where that page's composer stood.
  const frameRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = frameRef.current;
    if (!el || !enterFrom || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const to = el.getBoundingClientRect();
    const shift = `translate(${enterFrom.left - to.left}px, ${enterFrom.bottom - to.bottom}px)`;
    // The chat page's composer is narrower, so this one grows to its width on the way.
    const move = el.animate(
      [
        { transform: shift, width: `${enterFrom.width}px` },
        { transform: 'none', width: `${to.width}px` },
      ],
      { duration: COMPOSER_MOVE_MS, easing: SETTLE_EASING },
    );
    return () => move.cancel();
  }, [enterFrom]);

  const closed = refusedAsEnded || (run.state !== undefined && ENDED.has(run.state));
  const allowed = canSteer !== false;
  const ready = writing && allowed && !isStarting && !closed;
  const working = run.state === 'active';
  const waiting = run.state === 'idle';
  const name = run.agent.name;
  const send = () => {
    if (!ready) return;
    const message = trimmed(draft);
    const blocker = sendBlocker(message);
    setProblem(blocker);
    if (blocker) return;
    if (message.mentions.length > 0) addHumanMessage(message.text, message);
    else addHumanMessage(message.text);
    setDraft(EMPTY_MENTION_VALUE);
  };

  // Opening a waiting run on a wide screen puts the cursor in the reply. Only the first state the
  // page learns counts, so a run that starts to wait later does not take the focus from the reader.
  const opened = useRef(false);
  useEffect(() => {
    if (opened.current || run.state === undefined) return;
    opened.current = true;
    if (run.state === 'idle' && allowed && !phone) {
      frameRef.current?.querySelector<HTMLElement>('[role="textbox"]')?.focus();
    }
  }, [run.state, allowed, phone]);

  const stop = working && !writing && !closed;
  const action = stop ? (
    <PermissionHint allowed={allowed} action="stop this run">
      <Button
        // A phone has no room for the line that says what Stop does, so its name says it.
        aria-label={phone ? 'Stop ends its current turn' : 'Stop'}
        disabled={!allowed}
        onClick={interruptRun}
        style={{
          ...actionStyle(phone),
          background: 'var(--color-foreground)',
          color: 'var(--color-background)',
        }}
      >
        <StopIcon />
      </Button>
    </PermissionHint>
  ) : (
    <SendButton ready={ready} onClick={send} />
  );
  const field = {
    value: draft,
    onChange: (next: MentionFieldValue) => {
      setDraft(next);
      // An edit answers what was said about the text.
      if (next.text !== draft.text) setProblem(null);
    },
    onSubmit: send,
    'aria-label': `Message ${name}`,
    disabled: !allowed,
    // A composer handed over keeps the focus the chat page's composer had.
    autoFocus: !!enterFrom,
    // A phone's field is one line until it is used.
    minRows: phone ? (focused || text ? 2 : 1) : 3,
    maxRows: phone ? 8 : 14,
    onFocus: () => setFocused(true),
    onBlur: () => setFocused(false),
    placeholder: !allowed
      ? 'You cannot message this run'
      : closed
        ? 'This run has ended'
        : // A phone's one line holds the name and no more.
          isStarting || (working && phone)
          ? `Message ${name}`
          : working
            ? `Message ${name}. It reads this at its next step.`
            : `Reply to ${name}`,
  };

  return (
    <Stack style={{ padding: phone ? '0 12px 12px' : '0 32px 22px' }}>
      <Stack style={columnStyle()}>
        <Stack ref={frameRef} overflow="hidden" style={BOX}>
          <Strip
            run={run}
            draft={draft}
            closed={closed}
            allowed={allowed}
            isStarting={isStarting}
            isPending={isPending}
            waiting={waiting}
          />
          {run.queued.length > 0 && <Pending run={run} />}
          <MessageComposer
            {...field}
            search={search}
            phone={phone}
            compact={phone}
            error={problem ?? (phone ? stopError : null)}
            end={
              phone ? (
                action
              ) : (
                <>
                  <Text
                    size="caption"
                    color={stopError ? 'status-error' : 'subtle'}
                    style={{ marginRight: 8 }}
                  >
                    {stopError ??
                      (stop ? 'Stop ends its current turn' : 'Shift+Enter for a new line')}
                  </Text>
                  {action}
                </>
              )
            }
          />
        </Stack>
      </Stack>
    </Stack>
  );
}

/** A returned message with what was typed since it was sent on the lines after it. */
function after(returned: MentionFieldValue, typed: MentionFieldValue): MentionFieldValue {
  if (!typed.text) return returned;
  const shift = returned.text.length + 1;
  return {
    text: `${returned.text}\n${typed.text}`,
    mentions: [
      ...returned.mentions,
      ...typed.mentions.map((tag) => ({ ...tag, start: tag.start + shift })),
    ],
  };
}

/** The line over the field: what the agent is doing, or why a message would not reach it. */
function Strip({
  run,
  draft,
  closed,
  allowed,
  isStarting,
  isPending,
  waiting,
}: {
  run: RunView;
  draft: MentionFieldValue;
  closed: boolean;
  allowed: boolean;
  isStarting: boolean;
  isPending: boolean;
  waiting: boolean;
}) {
  const working = run.state === 'active';
  const state = closed
    ? { icon: 'circle-alert' as const, tone: 'status-error' as const, text: 'This run has ended.' }
    : !allowed
      ? {
          icon: 'lock' as const,
          tone: 'subtle' as const,
          text: 'You do not have permission to message this run.',
        }
      : run.state === 'pending'
        ? { icon: 'clock' as const, tone: 'subtle' as const, text: 'Waiting in the queue' }
        : isStarting
          ? { icon: 'loader' as const, tone: 'accent' as const, text: 'Starting the sandbox' }
          : working || isPending
            ? {
                icon: 'loader' as const,
                tone: 'accent' as const,
                text: run.activity ?? (isPending ? 'Sending' : 'Thinking'),
              }
            : waiting && run.handedTo
              ? {
                  icon: 'arrow-right' as const,
                  tone: 'subtle' as const,
                  text: `Handed on to ${run.handedTo}. A reply goes to ${run.agent.name}.`,
                }
              : waiting
                ? {
                    icon: 'pause' as const,
                    tone: 'status-degraded' as const,
                    text: `${run.agent.name} is waiting for your reply`,
                  }
                : null;
  if (!state) return null;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      style={{
        padding: '7px 10px 7px 14px',
        boxShadow: EDGE.bottom,
        background: 'var(--color-surface-elevated)',
      }}
    >
      <Icon
        name={state.icon}
        size="2xs"
        color={state.tone}
        label=""
        spin={state.icon === 'loader'}
      />
      <Text size="caption" color="muted" truncate role="status" style={{ flex: 1, minWidth: 0 }}>
        {state.text}
      </Text>
      {closed ? (
        <Button size="sm" variant="outline" asChild>
          <Link href={APP_ROUTES.chatWith(run.agent.slug)} onNavigate={() => carryDraft(draft)}>
            New run
          </Link>
        </Button>
      ) : (
        allowed && <EndRun queued={run.state === 'pending'} />
      )}
    </Stack>
  );
}

/** Ends the run at once, where Stop ends only the turn. A run that left the queue may have a sandbox to lose, so it asks. */
function EndRun({ queued }: { queued: boolean }) {
  const { endRun, isEnding } = useRunContext();
  const [asking, setAsking] = useState(false);
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        disabled={isEnding}
        onClick={queued ? endRun : () => setAsking(true)}
      >
        {isEnding ? 'Ending…' : 'End run'}
      </Button>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        title="End this run?"
        description="The agent stops, and its sandbox goes with every file that was not pushed or sent. The run stays in the list with what it did, and takes no more messages."
        confirmLabel="End run"
        onConfirm={() => {
          setAsking(false);
          endRun();
        }}
      />
    </>
  );
}
