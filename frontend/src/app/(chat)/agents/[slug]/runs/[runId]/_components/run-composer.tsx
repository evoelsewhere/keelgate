'use client';

/**
 * @tier 3 — run-page-scoped. The composer a live run floats over the foot of its thread: what the
 * agent is doing now, the messages waiting for its next step, and the message field with Send or Stop.
 */

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { Button, Icon, SETTLE_EASING, Stack, Text, Textarea } from '@keelgate/hades';
import { PermissionHint } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useRunContext } from '../_context/run-context';
import { useRunLayout } from '../_lib/run-layout';
import type { RunView } from '../_lib/run-view';
import { COMPOSER_MOVE_MS, EDGE, NOWRAP, READING_WIDTH, RING } from '../_lib/run-styles';

/** The composer's frame, which a new chat's composer shares. */
export const BOX = {
  boxShadow: RING,
  borderRadius: 10,
  background: 'var(--color-surface)',
} as const;

/**
 * The message field inside the frame: the frame carries the border and padding. A phone's field is
 * 16px, the size below which iOS Safari zooms the page when a field takes focus.
 */
export const fieldStyle = (phone: boolean) =>
  ({
    fontSize: phone ? 16 : 14,
    lineHeight: 1.6,
    width: '100%',
    padding: 0,
    borderRadius: 0,
  }) as const;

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
export function Composer({ run, enterFrom }: { run: RunView; enterFrom?: DOMRect }) {
  const { addHumanMessage, interruptRun, canSteer, isStarting, isPending, stopError, closedDraft } =
    useRunContext();
  const phone = useRunLayout() === 'phone';
  const [text, setText] = useState(closedDraft ?? '');
  const [focused, setFocused] = useState(false);
  // A message the run refused comes back into the field.
  const [seenDraft, setSeenDraft] = useState(closedDraft);
  if (closedDraft !== seenDraft) {
    setSeenDraft(closedDraft);
    if (closedDraft) setText(closedDraft);
  }

  // A composer handed over by the chat page moves here from where that page's composer stood.
  const frameRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = frameRef.current;
    if (!el || !enterFrom || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const to = el.getBoundingClientRect();
    const shift = `translate(${enterFrom.left - to.left}px, ${enterFrom.bottom - to.bottom}px)`;
    const move = el.animate([{ transform: shift }, { transform: 'none' }], {
      duration: COMPOSER_MOVE_MS,
      easing: SETTLE_EASING,
    });
    return () => move.cancel();
  }, [enterFrom]);

  const closed = !!closedDraft;
  const allowed = canSteer !== false;
  const ready = !!text.trim() && allowed && !isStarting && !closed;
  const working = run.state === 'active';
  const waiting = run.state === 'idle';
  const name = run.agent.name;
  const send = () => {
    if (!ready) return;
    addHumanMessage(text.trim());
    setText('');
  };

  // Opening a waiting run on a wide screen puts the cursor in the reply. Only the first state the
  // page learns counts, so a run that starts to wait later does not take the focus from the reader.
  const fieldRef = useRef<HTMLTextAreaElement>(null);
  const opened = useRef(false);
  useEffect(() => {
    if (opened.current || run.state === undefined) return;
    opened.current = true;
    if (run.state === 'idle' && allowed && !phone) fieldRef.current?.focus();
  }, [run.state, allowed, phone]);

  const stop = working && !text.trim() && !closed;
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
  const field = (
    <Textarea
      ref={fieldRef}
      variant="bare"
      autoResize
      // A phone's field is one line until it is used.
      rows={phone ? (focused || text ? 2 : 1) : 3}
      maxRows={phone ? 8 : 14}
      // A composer handed over keeps the focus the chat page's composer had.
      autoFocus={!!enterFrom}
      value={text}
      disabled={!allowed}
      aria-label={`Message ${name}`}
      onChange={(e) => setText(e.target.value)}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
          e.preventDefault();
          send();
        }
      }}
      placeholder={
        !allowed
          ? 'You cannot message this run'
          : // A phone's one line holds the name and no more.
            isStarting || (working && phone)
            ? `Message ${name}`
            : working
              ? `Message ${name}. It reads this at its next step.`
              : `Reply to ${name}`
      }
      style={fieldStyle(phone)}
    />
  );

  return (
    <Stack style={{ padding: phone ? '0 12px 12px' : '0 32px 22px' }}>
      <Stack style={{ maxWidth: READING_WIDTH, width: '100%', margin: '0 auto' }}>
        <Stack ref={frameRef} overflow="hidden" style={BOX}>
          <Strip
            run={run}
            closed={closed}
            allowed={allowed}
            isStarting={isStarting}
            isPending={isPending}
            waiting={waiting}
          />
          {run.queued.length > 0 && <Pending run={run} />}
          {phone ? (
            <Stack gap="tight" style={{ padding: '10px 10px 10px 14px' }}>
              {stopError && (
                <Text size="caption" color="status-error">
                  {stopError}
                </Text>
              )}
              <Stack direction="horizontal" align="end" gap="snug">
                <Stack grow minWidth="none">
                  {field}
                </Stack>
                {action}
              </Stack>
            </Stack>
          ) : (
            <Stack gap="snug" style={{ padding: '14px 10px 10px 14px' }}>
              {field}
              <Stack direction="horizontal" align="center" gap="snug">
                <Text
                  size="caption"
                  color={stopError ? 'status-error' : 'subtle'}
                  style={{ flex: 1 }}
                >
                  {stopError ??
                    (stop ? 'Stop ends its current turn' : 'Shift+Enter for a new line')}
                </Text>
                {action}
              </Stack>
            </Stack>
          )}
        </Stack>
      </Stack>
    </Stack>
  );
}

/** The line over the field: what the agent is doing, or why a message would not reach it. */
function Strip({
  run,
  closed,
  allowed,
  isStarting,
  isPending,
  waiting,
}: {
  run: RunView;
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
      : isStarting
        ? { icon: 'loader' as const, tone: 'accent' as const, text: 'Starting the sandbox' }
        : working || isPending
          ? {
              icon: 'loader' as const,
              tone: 'accent' as const,
              text: run.activity ?? (isPending ? 'Sending' : 'Thinking'),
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
      {closed && (
        <Button size="sm" variant="outline" asChild>
          <Link href={APP_ROUTES.chatWith(run.agent.slug)}>New run</Link>
        </Button>
      )}
    </Stack>
  );
}
