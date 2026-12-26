'use client';

import * as React from 'react';
import { cn } from '../../utils';

export interface ResizeHandleProps {
  /** What the handle changes, such as "Sidebar width". */
  label: string;
  /** The pane's width in pixels. */
  value: number;
  min: number;
  max: number;
  /** The width a double click brings back. */
  defaultValue?: number;
  /** Which side of the handle the pane is on. */
  pane?: 'start' | 'end';
  /** Called while the pointer moves. `value` should follow it. */
  onChange: (width: number) => void;
  /** Called with the width to keep: at the end of a drag and after each key. */
  onCommit?: (width: number) => void;
  /** Called when a person drags well below `min`, for a pane that can fold. The drag ends there. */
  onCollapse?: () => void;
  className?: string;
}

/** How far one arrow key moves the edge, and how far with Shift. */
const STEP = 8;
const BIG_STEP = 40;
/** How far below the least width a drag folds the pane. */
const FOLD_BEYOND = 64;

/**
 * ResizeHandle
 *
 * The edge between two panes that a person drags to change the width of one. It fills the height of
 * the closest positioned parent, and stands on its edge. The line shows on hover, on focus and
 * during a drag; the area that takes the pointer is wider than the line.
 *
 * It is a focusable separator: the arrow keys move it, Home and End go to the limits, and a double
 * click or Enter brings the default width back.
 */
const ResizeHandle = ({
  label,
  value,
  min,
  max,
  defaultValue,
  pane = 'start',
  onChange,
  onCommit,
  onCollapse,
  className,
}: ResizeHandleProps) => {
  const drag = React.useRef<{ x: number; width: number; last: number } | null>(null);
  const [dragging, setDragging] = React.useState(false);
  const clamp = (width: number) => Math.round(Math.min(max, Math.max(min, width)));
  const direction = pane === 'start' ? 1 : -1;

  const set = (width: number) => {
    const next = clamp(width);
    onChange(next);
    onCommit?.(next);
  };

  const end = (commit: boolean) => {
    const at = drag.current;
    if (!at) return;
    drag.current = null;
    setDragging(false);
    if (commit) onCommit?.(at.last);
  };

  const onKeyDown = (event: React.KeyboardEvent) => {
    const step = event.shiftKey ? BIG_STEP : STEP;
    const width =
      event.key === 'ArrowRight'
        ? value + step * direction
        : event.key === 'ArrowLeft'
          ? value - step * direction
          : event.key === 'Home'
            ? min
            : event.key === 'End'
              ? max
              : event.key === 'Enter'
                ? defaultValue
                : undefined;
    if (width === undefined) return;
    event.preventDefault();
    set(width);
  };

  return (
    <div
      role="separator"
      tabIndex={0}
      aria-label={label}
      aria-orientation="vertical"
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      data-slot="resize-handle"
      data-dragging={dragging || undefined}
      className={cn(
        'group/resize absolute inset-y-0 z-20 w-3 cursor-col-resize touch-none outline-none',
        pane === 'start' ? '-right-1.5' : '-left-1.5',
        className,
      )}
      onPointerDown={(event) => {
        if (event.button !== 0) return;
        // Keeps the text of both panes from being selected.
        event.preventDefault();
        event.currentTarget.focus({ preventScroll: true });
        event.currentTarget.setPointerCapture?.(event.pointerId);
        drag.current = { x: event.clientX, width: value, last: value };
        setDragging(true);
      }}
      onPointerMove={(event) => {
        const at = drag.current;
        if (!at) return;
        const wanted = at.width + (event.clientX - at.x) * direction;
        if (onCollapse && wanted < min - FOLD_BEYOND) {
          end(false);
          onChange(at.width);
          onCollapse();
          return;
        }
        at.last = clamp(wanted);
        onChange(at.last);
      }}
      onPointerUp={() => end(true)}
      onPointerCancel={() => end(true)}
      onLostPointerCapture={() => end(true)}
      onDoubleClick={() => defaultValue !== undefined && set(defaultValue)}
      onKeyDown={onKeyDown}
    >
      <div
        aria-hidden
        className={cn(
          'absolute inset-y-0 left-1/2 w-0.5 -translate-x-1/2 rounded-full bg-transparent',
          'transition-colors duration-150 motion-reduce:transition-none',
          'group-hover/resize:bg-border group-focus-visible/resize:bg-accent',
          'group-data-dragging/resize:bg-accent',
        )}
      />
    </div>
  );
};

ResizeHandle.displayName = 'ResizeHandle';

export { ResizeHandle };
