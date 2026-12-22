import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Text } from '@keelgate/hades';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import {
  TABLE_BREAKPOINT,
  WIDE_BREAKPOINT,
  useFitsTable,
  useIsWide,
  useMinWidth,
} from './use-media-query';

function Probe() {
  return <Text>{useIsWide() ? 'wide' : 'narrow'}</Text>;
}

function TableProbe() {
  return <Text>{useFitsTable() ? 'table' : 'cards'}</Text>;
}

afterEach(() => vi.restoreAllMocks());

describe('useIsWide', () => {
  it('is false on a phone and true from the table breakpoint up', () => {
    setViewportWidth(VIEWPORT.phone);
    const { unmount } = render(<Probe />);
    expect(screen.getByText('narrow')).toBeInTheDocument();
    unmount();
    setViewportWidth(WIDE_BREAKPOINT);
    render(<Probe />);
    expect(screen.getByText('wide')).toBeInTheDocument();
  });

  it('keeps a tablet in portrait on cards and gives a table to iPad Air landscape and up', () => {
    setViewportWidth(VIEWPORT.tablet);
    const portrait = render(<TableProbe />);
    expect(screen.getByText('cards')).toBeInTheDocument();
    portrait.unmount();
    setViewportWidth(TABLE_BREAKPOINT);
    render(<TableProbe />);
    expect(screen.getByText('table')).toBeInTheDocument();
  });

  it('reads as wide where the runtime has no matchMedia', () => {
    const original = window.matchMedia;
    // @ts-expect-error: the point is a runtime without the API
    window.matchMedia = undefined;
    function Width() {
      return <Text>{useMinWidth(1280) ? 'yes' : 'no'}</Text>;
    }
    render(<Width />);
    expect(screen.getByText('yes')).toBeInTheDocument();
    window.matchMedia = original;
  });
});
