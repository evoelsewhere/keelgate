'use client';

/**
 * @tier 3: factories-scoped. How the work goes through a factory: lanes with their steps, the lines between them, and
 * the tickets where they are. The layout comes from `flow-layout`; this draws it, scales it and leads the keyboard.
 */

import {
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type RefObject,
} from 'react';
import { Stack, Text } from '@keelgate/hades';
import type { FactoryTicket } from '@keelgate/shared/api';
import {
  layoutFlow,
  lengthOf,
  NOTE_SIZE,
  pathOf,
  type EdgeKind,
  type FlowInput,
  type FlowLayout,
  type PlacedNode,
} from '../../_lib/flow-layout';
import { isMoving } from '../../_lib/factory-words';
import { arrivals, edgesOfWay, wayOf, type FlowModel } from '../../_lib/flow-model';
import { FlowNodeButton, nodeLabel } from './flow-node';
import { EDGE_COLOR, runAlong, tint } from './tones';

/** Around the drawing, which leaves room for the badges at the upper edge. */
const MARGIN = 18;
/** Below this the names cannot be read, so the frame scrolls instead. */
export const FIT_MIN = 0.75;
/** The light on a line: its length, and how far it comes in a second. */
const LIGHT = { length: 28, speed: 130 };
export const ZOOM = { min: 0.4, max: 1.6, step: 0.1 };

/** "fit" fills the frame as well as it can. */
export type Zoom = number | 'fit';

export interface DrawnFlow {
  layout: FlowLayout;
  scale: number;
}

/** The drawing for a frame of this width: stretched when it is narrower, scaled down when it is wider. */
export function fitFlow(input: FlowInput, frame: number, zoom: Zoom): DrawnFlow {
  const room = Math.max(0, frame - 2 * MARGIN);
  const natural = layoutFlow(input);
  if (natural.width <= room) {
    return { layout: layoutFlow(input, room), scale: zoom === 'fit' ? 1 : zoom };
  }
  const fitted = Math.max(FIT_MIN, room / natural.width);
  return { layout: natural, scale: zoom === 'fit' ? fitted : zoom };
}

/** The width of an element, 0 until it is on the page. */
export function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  // Before the first paint, so that nothing stands in for the drawing for a moment.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setWidth(el.clientWidth);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

/** How wide an end of the frame fades. */
const FADE = 48;

/** Fades each side of a frame that has more of the drawing beyond it, as no scrollbar is drawn on a tablet. */
function useFadedEnds(ref: RefObject<HTMLElement | null>, drawn: number) {
  useLayoutEffect(() => {
    const frame = ref.current;
    if (!frame) return;
    const fade = () => {
      const before = frame.scrollLeft > 1;
      const after = frame.scrollLeft + frame.clientWidth < frame.scrollWidth - 1;
      const start = before ? `transparent, black ${FADE}px` : 'black';
      const end = after ? `black calc(100% - ${FADE}px), transparent` : 'black';
      frame.style.maskImage = before || after ? `linear-gradient(to right, ${start}, ${end})` : '';
    };
    fade();
    frame.addEventListener('scroll', fade, { passive: true });
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(fade);
    observer?.observe(frame);
    return () => {
      frame.removeEventListener('scroll', fade);
      observer?.disconnect();
    };
  }, [ref, drawn]);
}

type Direction = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown';

/** The nearest node in a direction. What stands off to the side counts as further away. */
export function neighbour(nodes: PlacedNode[], from: string, key: string): PlacedNode | null {
  const here = nodes.find((n) => n.id === from);
  if (!here) return null;
  const center = (n: PlacedNode) => ({ x: n.x + n.w / 2, y: n.y + n.h / 2 });
  const a = center(here);
  let best: { node: PlacedNode; far: number } | null = null;
  for (const node of nodes) {
    const b = center(node);
    const [dx, dy] = [b.x - a.x, b.y - a.y];
    const [along, aside] = (
      {
        ArrowLeft: [-dx, dy],
        ArrowRight: [dx, dy],
        ArrowUp: [-dy, dx],
        ArrowDown: [dy, dx],
      } as Record<Direction, [number, number]>
    )[key as Direction] ?? [0, 0];
    if (along < 20) continue;
    const far = along + 2.5 * Math.abs(aside);
    if (!best || far < best.far) best = { node, far };
  }
  return best?.node ?? null;
}

function Lines({
  layout,
  way,
  moving,
}: {
  layout: FlowLayout;
  /** The lines on which the tickets at work came. */
  moving: Set<string>;
  /** The lines of a followed ticket, or null when none is followed. */
  way: Set<string> | null;
}) {
  const id = useId().replaceAll(':', '');
  const kinds: EdgeKind[] = ['start', 'next', 'back'];
  const arrow = (name: string, color: string) => (
    <marker
      key={name}
      id={`${id}-${name}`}
      viewBox="0 0 8 8"
      refX="6.5"
      refY="4"
      markerWidth="7"
      markerHeight="7"
      markerUnits="userSpaceOnUse"
      style={{ overflow: 'visible' }}
      orient="auto"
    >
      <path
        d="M0 0 6.5 4 0 8"
        fill="none"
        stroke={color}
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </marker>
  );
  return (
    <svg
      aria-hidden
      width={layout.width}
      height={layout.height}
      style={{ position: 'absolute', inset: 0, overflow: 'visible', pointerEvents: 'none' }}
    >
      <defs>
        {kinds.map((kind) => arrow(kind, EDGE_COLOR[kind]))}
        {arrow('way', 'var(--color-accent)')}
      </defs>
      {layout.edges.map((e) => (
        <path
          key={e.id}
          data-edge={e.id}
          d={pathOf(e.drawn)}
          fill="none"
          stroke={EDGE_COLOR[e.kind]}
          strokeWidth="1.5"
          {...(e.kind !== 'next' && { strokeDasharray: '5 4' })}
          {...(!e.joins && { markerEnd: `url(#${id}-${e.kind})` })}
          opacity={way ? 0.25 : 1}
        />
      ))}
      {way &&
        layout.edges
          .filter((e) => way.has(e.id))
          .map((e) => (
            <path
              key={e.id}
              data-way={e.id}
              d={pathOf(e.points)}
              fill="none"
              stroke="var(--color-accent)"
              strokeWidth="2.25"
              markerEnd={`url(#${id}-way)`}
            />
          ))}
      {layout.edges
        .filter((e) => moving.has(e.id) && (!way || way.has(e.id)))
        .map((e) => {
          const length = Math.max(1, lengthOf(e.points));
          const dash = Math.min(60, (LIGHT.length / length) * 100);
          return (
            <path
              key={e.id}
              data-moving={e.id}
              d={pathOf(e.points)}
              fill="none"
              stroke={way ? 'var(--color-background)' : 'var(--color-accent)'}
              strokeWidth={way ? 1.25 : 3}
              strokeLinecap="round"
              pathLength={100}
              strokeDasharray={`${dash} 100`}
              style={runAlong(dash, Math.max(1.6, (length + LIGHT.length) / LIGHT.speed))}
            />
          );
        })}
    </svg>
  );
}

export interface FlowDiagramProps {
  model: FlowModel;
  drawn: DrawnFlow;
  /** The tickets in work at each step. */
  atWork: ReadonlyMap<string, FactoryTicket[]>;
  selected: string | null;
  onSelect: (id: string | null) => void;
  followed: FactoryTicket | null;
}

export function FlowDiagram({
  model,
  drawn: { layout, scale },
  atWork,
  selected,
  onSelect,
  followed,
}: FlowDiagramProps) {
  const canvas = useRef<HTMLDivElement>(null);
  const way = useMemo(() => {
    if (!followed) return null;
    const steps = wayOf(followed);
    return { steps: new Set(steps), edges: edgesOfWay(model, steps) };
  }, [model, followed]);
  const moving = useMemo(
    () => arrivals(model, [...atWork.values()].flat().filter(isMoving)),
    [model, atWork],
  );
  const placed = new Map(layout.nodes.map((n) => [n.id, n]));
  useFadedEnds(canvas, layout.width * scale);

  const move = (event: KeyboardEvent<HTMLDivElement>) => {
    const from = (event.target as HTMLElement).dataset['node'];
    const to = from ? neighbour(layout.nodes, from, event.key) : null;
    if (!to) return;
    event.preventDefault();
    canvas.current?.querySelector<HTMLElement>(`[data-node="${CSS.escape(to.id)}"]`)?.focus();
  };

  return (
    <Stack
      ref={canvas}
      role="group"
      aria-label="Diagram of the flow"
      onKeyDown={move}
      // A click beside the nodes closes the panel, which may stand on some of them.
      onClick={(event) => {
        if (selected && !(event.target as HTMLElement).closest('[data-node]')) onSelect(null);
      }}
      style={{
        overflow: 'auto',
        // Two hairlines every 22 px, as faint as a border.
        backgroundColor: 'var(--color-background)',
        backgroundImage: `linear-gradient(${tint('var(--color-foreground)', 4)} 1px, transparent 1px), linear-gradient(90deg, ${tint('var(--color-foreground)', 4)} 1px, transparent 1px)`,
        backgroundSize: '22px 22px',
      }}
    >
      <Stack
        shrink
        style={{
          position: 'relative',
          width: layout.width * scale + 2 * MARGIN,
          height: layout.height * scale + 2 * MARGIN,
          marginInline: 'auto',
        }}
      >
        <Stack
          style={{
            position: 'absolute',
            left: MARGIN,
            top: MARGIN,
            width: layout.width,
            height: layout.height,
            transform: `scale(${scale})`,
            transformOrigin: '0 0',
          }}
        >
          {layout.lanes.map((lane) => (
            <Stack
              key={`${lane.x}/${lane.y}`}
              style={{
                position: 'absolute',
                left: lane.x,
                top: lane.y,
                width: lane.w,
                height: lane.h,
                borderRadius: 12,
                border: '1px solid var(--color-border-subtle)',
                background: tint('var(--color-surface)', 88),
              }}
            />
          ))}
          <Lines layout={layout} way={way?.edges ?? null} moving={moving} />
          {layout.lanes.map(
            (lane) =>
              lane.title && (
                <Text
                  key={`${lane.title.x}/${lane.title.y}`}
                  as="span"
                  mono
                  color="muted"
                  style={{
                    position: 'absolute',
                    left: lane.title.x,
                    top: lane.title.y,
                    fontSize: 12,
                    lineHeight: '18px',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {lane.title.text}
                </Text>
              ),
          )}
          {layout.notes.map((note) => {
            // Its ground stays opaque, or the line would run through the words.
            const quiet = way !== null && !note.edges.some((e) => way.edges.has(e));
            const color = EDGE_COLOR[note.kind];
            return (
              <Stack
                key={note.edges.join()}
                aria-hidden
                align="center"
                justify="center"
                style={{
                  position: 'absolute',
                  left: note.x,
                  top: note.y,
                  width: note.w,
                  height: note.h,
                  borderRadius: 10,
                  border: `1px solid ${tint(color, quiet ? 30 : 65, 'var(--color-background)')}`,
                  background: 'var(--color-background)',
                  color: quiet ? 'var(--color-muted)' : color,
                }}
              >
                <Text
                  as="span"
                  mono
                  style={{
                    fontSize: NOTE_SIZE,
                    lineHeight: 1,
                    color: 'inherit',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {note.text}
                </Text>
              </Stack>
            );
          })}
          {model.nodes.map((node) => {
            const tickets = atWork.get(node.id) ?? [];
            return (
              <FlowNodeButton
                key={node.id}
                node={node}
                placed={placed.get(node.id)!}
                label={nodeLabel(model, node, tickets)}
                tickets={tickets}
                selected={selected === node.id}
                dimmed={way !== null && !way.steps.has(node.id)}
                onSelect={() => onSelect(selected === node.id ? null : node.id)}
              />
            );
          })}
        </Stack>
      </Stack>
    </Stack>
  );
}
