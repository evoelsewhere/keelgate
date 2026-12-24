'use client';

/**
 * @tier 2 — keelgate-domain-aware: draws an agent from its slug. Used by: agents, runs, the run page,
 * chat, triggers.
 *
 * A small object character, still by default: plain SVG from `agent-avatar-stills.json`, so it
 * renders on the server and costs nothing to repeat in a table. `live` or the pointer over it swaps
 * in the moving one from `open-bot-avatar/dom`, loaded the first time anything moves. Under
 * `prefers-reduced-motion` it stays still.
 *
 * The avatar is identity. Its pose may echo a state, never replace the status text or dot beside it.
 */
import { useEffect, useRef, useState } from 'react';
import { Stack } from '@keelgate/hades';
import type { MountedAvatar } from 'open-bot-avatar/dom';
import { agentAvatarLook, type AgentAvatarLook, type AgentAvatarState } from './agent-avatar-look';
import stills from './agent-avatar-stills.json';
import { useMediaQuery } from './use-media-query';

export interface AgentAvatarProps {
  /** The agent's slug, which decides its shape and colour. */
  slug: string;
  /** Width and height in pixels. */
  size: number;
  state?: AgentAvatarState;
  /** Moves without being pointed at. Only for one avatar on a page, where something is happening. */
  live?: boolean;
  /** Accessible name. Empty, the default, marks it decorative beside the agent's visible name. */
  label?: string;
}

interface StillEye {
  d?: string;
  x?: number;
  y?: number;
  w?: number;
  h?: number;
  r?: number;
}
interface StillPose {
  root: string;
  parts: { m: string; d?: string; evenOdd?: boolean; eye?: StillEye }[];
}

function Still({ look, state }: { look: AgentAvatarLook; state: AgentAvatarState }) {
  const poses: Record<string, StillPose> = stills[look.shape];
  const pose = poses[state] ?? poses.idle!;
  return (
    // The size is a style, as a nav item or a button sets the size of the icons in it by class.
    <svg
      viewBox="0 0 100 100"
      style={{ width: '100%', height: '100%' }}
      overflow="visible"
      aria-hidden
    >
      <g transform={pose.root} fill={`var(${look.color})`}>
        {pose.parts.map(({ m, d, evenOdd, eye }, i) =>
          eye ? (
            <g key={i} transform={m} fill="var(--color-avatar-ink)">
              {eye.d ? (
                <path d={eye.d} />
              ) : (
                <rect x={eye.x} y={eye.y} width={eye.w} height={eye.h} rx={eye.r} />
              )}
            </g>
          ) : (
            <path key={i} transform={m} d={d} fillRule={evenOdd ? 'evenodd' : undefined} />
          ),
        )}
      </g>
    </svg>
  );
}

/** Below this the body's volume is a pixel or two, which reads as a blurred edge. */
const VOLUME_FROM = 28;

/** The moving avatar, over the still one until `onPainted` says it has drawn its first frame. */
function Moving({
  look,
  state,
  happy,
  size,
  onPainted,
}: {
  look: AgentAvatarLook;
  state: AgentAvatarState;
  happy: boolean;
  size: number;
  onPainted: (painted: boolean) => void;
}) {
  const host = useRef<HTMLDivElement>(null);
  const avatar = useRef<MountedAvatar | null>(null);
  const pose = useRef({ state, happy });

  useEffect(() => {
    pose.current = { state, happy };
    avatar.current?.update({ state, mood: happy ? 'happy' : 'neutral' });
  }, [state, happy]);

  useEffect(() => {
    const el = host.current;
    // The renderer pauses an avatar scrolled out of view with this; without it, stay still.
    if (!el || typeof IntersectionObserver === 'undefined') return;
    let gone = false;
    let frame = 0;
    // The renderer tints a working avatar's ribbons from a hex value, so it gets the token's value.
    const colors = () => {
      const css = getComputedStyle(el);
      return {
        color: css.getPropertyValue(look.color).trim(),
        eyeColor: css.getPropertyValue('--color-avatar-ink').trim(),
      };
    };
    const theme = new MutationObserver(() => avatar.current?.update(colors()));
    void Promise.all([import('open-bot-avatar'), import('open-bot-avatar/dom')])
      .then(([{ getExample }, { mountAvatar }]) => {
        const definition = getExample(look.shape);
        if (gone || !definition) return;
        avatar.current = mountAvatar(el, {
          definition,
          ...colors(),
          state: pose.current.state,
          mood: pose.current.happy ? 'happy' : 'neutral',
          label: '',
          ...(size < VOLUME_FROM && { depth: 0 }),
        });
        theme.observe(document.documentElement, { attributeFilter: ['data-theme'] });
        // The first frame draws on the next tick; the still leaves on the one after.
        frame = requestAnimationFrame(() => {
          frame = requestAnimationFrame(() => onPainted(true));
        });
      })
      // The chunk did not load: the still one stays.
      .catch(() => {});
    return () => {
      gone = true;
      cancelAnimationFrame(frame);
      theme.disconnect();
      avatar.current?.destroy();
      avatar.current = null;
      onPainted(false);
    };
  }, [look.shape, look.color, size, onPainted]);

  return <Stack ref={host} position="absolute" style={{ inset: 0 }} />;
}

export function AgentAvatar({
  slug,
  size,
  state = 'idle',
  live = false,
  label = '',
}: AgentAvatarProps) {
  const look = agentAvatarLook(slug);
  const reduced = useMediaQuery('(prefers-reduced-motion: reduce)');
  const [pointed, setPointed] = useState(false);
  const [painted, setPainted] = useState(false);
  return (
    <Stack
      data-slot="agent-avatar"
      data-state={state}
      position="relative"
      shrink
      style={{ width: size, height: size }}
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
      onMouseEnter={() => setPointed(true)}
      onMouseLeave={() => setPointed(false)}
    >
      <Stack style={{ width: '100%', height: '100%', visibility: painted ? 'hidden' : 'visible' }}>
        <Still look={look} state={state} />
      </Stack>
      {(live || pointed) && !reduced && (
        <Moving look={look} state={state} happy={pointed} size={size} onPainted={setPainted} />
      )}
    </Stack>
  );
}
