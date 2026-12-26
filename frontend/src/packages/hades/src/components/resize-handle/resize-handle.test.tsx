import { useState } from 'react';
import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { ResizeHandle, type ResizeHandleProps } from './resize-handle';

function Pane(props: Partial<ResizeHandleProps>) {
  const [width, setWidth] = useState(240);
  return (
    <ResizeHandle
      label="Width"
      value={width}
      min={200}
      max={400}
      defaultValue={240}
      {...props}
      onChange={(next) => {
        setWidth(next);
        props.onChange?.(next);
      }}
    />
  );
}

const handle = () => screen.getByRole('separator', { name: 'Width' });
const width = () => Number(handle().getAttribute('aria-valuenow'));
const drag = (from: number, ...to: number[]) => {
  fireEvent.pointerDown(handle(), { button: 0, clientX: from });
  to.forEach((clientX) => fireEvent.pointerMove(handle(), { clientX }));
};

describe('ResizeHandle', () => {
  it('follows the pointer within its limits, and keeps the width once at the end', () => {
    const onCommit = vi.fn();
    render(<Pane onCommit={onCommit} />);
    drag(500, 530);
    expect(width()).toBe(270);
    fireEvent.pointerMove(handle(), { clientX: 900 });
    expect(width()).toBe(400);
    expect(onCommit).not.toHaveBeenCalled();
    fireEvent.pointerUp(handle());
    fireEvent.lostPointerCapture(handle());
    expect(onCommit.mock.calls).toEqual([[400]]);
    fireEvent.pointerMove(handle(), { clientX: 500 });
    expect(width()).toBe(400);
  });

  it('grows the other way for a pane after it', () => {
    render(<Pane pane="end" />);
    drag(500, 470);
    expect(width()).toBe(270);
    fireEvent.pointerUp(handle());
    fireEvent.keyDown(handle(), { key: 'ArrowRight' });
    expect(width()).toBe(262);
  });

  it('moves by the keyboard', () => {
    const onCommit = vi.fn();
    render(<Pane onCommit={onCommit} />);
    for (const [key, shiftKey, want] of [
      ['ArrowRight', false, 248],
      ['ArrowRight', true, 288],
      ['ArrowLeft', false, 280],
      ['End', false, 400],
      ['Home', false, 200],
      ['Enter', false, 240],
    ] as const) {
      fireEvent.keyDown(handle(), { key, shiftKey });
      expect(width()).toBe(want);
      expect(onCommit).toHaveBeenLastCalledWith(want);
    }
    fireEvent.keyDown(handle(), { key: 'a' });
    expect(onCommit).toHaveBeenCalledTimes(6);
  });

  it('brings the default back on a double click', () => {
    render(<Pane />);
    fireEvent.keyDown(handle(), { key: 'End' });
    fireEvent.doubleClick(handle());
    expect(width()).toBe(240);
  });

  it('folds once when it is dragged far below the least width, and keeps the width from before', () => {
    const onCollapse = vi.fn();
    const onCommit = vi.fn();
    render(<Pane onCollapse={onCollapse} onCommit={onCommit} />);
    drag(500, 430);
    expect(width()).toBe(200);
    expect(onCollapse).not.toHaveBeenCalled();
    fireEvent.pointerMove(handle(), { clientX: 380 });
    fireEvent.pointerMove(handle(), { clientX: 300 });
    fireEvent.pointerUp(handle());
    expect(onCollapse).toHaveBeenCalledTimes(1);
    expect(onCommit).not.toHaveBeenCalled();
    expect(width()).toBe(240);
  });
});
