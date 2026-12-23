import { afterEach, describe, it, expect, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { Tabs, TabsList, TabsTrigger, TabsContent } from './tabs';

function renderTabs(props: { size?: 'default' | 'compact'; fill?: boolean } = {}) {
  return render(
    <Tabs defaultValue="one" {...props}>
      <TabsList>
        <TabsTrigger value="one">One</TabsTrigger>
        <TabsTrigger value="two">Two</TabsTrigger>
      </TabsList>
      <TabsContent value="one">First panel</TabsContent>
      <TabsContent value="two">Second panel</TabsContent>
    </Tabs>,
  );
}

function Strip({ value }: { value: string }) {
  return (
    <Tabs value={value}>
      <TabsList>
        <TabsTrigger value="one">One</TabsTrigger>
        <TabsTrigger value="two">Two</TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

describe('Tabs', () => {
  it('renders the active panel only', () => {
    renderTabs();
    expect(screen.getByText('First panel')).toBeInTheDocument();
    expect(screen.queryByText('Second panel')).not.toBeInTheDocument();
  });

  it('keeps default sizing when size is not set', () => {
    renderTabs();
    expect(screen.getByRole('tablist')).not.toHaveClass('px-[18px]');
    const trigger = screen.getByRole('tab', { name: 'One' });
    expect(trigger).toHaveClass('text-sm', 'px-4', 'pb-2.5', 'pt-2');
    expect(trigger).not.toHaveClass('h-[38px]');
  });

  it('insets the list and tightens the gap when size is compact', () => {
    renderTabs({ size: 'compact' });
    expect(screen.getByRole('tablist')).toHaveClass('px-[18px]', 'gap-[2px]');
  });

  it('renders 38px, 13px triggers with an accent underline when size is compact', () => {
    renderTabs({ size: 'compact' });
    const trigger = screen.getByRole('tab', { name: 'One' });
    expect(trigger).toHaveClass(
      'h-[38px]',
      'text-[13px]',
      'font-medium',
      'border-b-2',
      'border-transparent',
      'data-[state=active]:font-semibold',
      'data-[state=active]:border-accent',
    );
    expect(trigger).not.toHaveClass('text-sm');
  });

  it('scrolls the strip, and nothing else, to show an active tab that is out of view', async () => {
    const rect = (left: number, right: number) => ({ left, right }) as DOMRect;
    const { rerender } = render(<Strip value="one" />);
    const list = screen.getByRole('tablist');
    expect(list).toHaveClass('overflow-x-auto');
    list.getBoundingClientRect = () => rect(0, 200);
    screen.getByRole('tab', { name: 'One' }).getBoundingClientRect = () =>
      rect(0 - list.scrollLeft, 120 - list.scrollLeft);
    screen.getByRole('tab', { name: 'Two' }).getBoundingClientRect = () =>
      rect(180 - list.scrollLeft, 300 - list.scrollLeft);

    rerender(<Strip value="two" />);
    // The end of the strip fades over 24px, which the tab stays clear of.
    await waitFor(() => expect(list.scrollLeft).toBe(124));
    rerender(<Strip value="one" />);
    await waitFor(() => expect(list.scrollLeft).toBe(0));
  });

  describe('on a narrow screen', () => {
    afterEach(() => {
      vi.unstubAllGlobals();
    });

    it('shows the active tab again when the strip narrows, and fades what is beyond it', () => {
      const resized: (() => void)[] = [];
      vi.stubGlobal(
        'ResizeObserver',
        class {
          constructor(callback: () => void) {
            resized.push(callback);
          }
          observe() {}
          disconnect() {}
        },
      );
      render(<Strip value="two" />);
      const list = screen.getByRole('tablist');
      expect(list.style.maskImage).toBe('');

      const rect = (left: number, right: number) => ({ left, right }) as DOMRect;
      Object.defineProperties(list, {
        clientWidth: { value: 200 },
        scrollWidth: { value: 400 },
      });
      list.getBoundingClientRect = () => rect(0, 200);
      screen.getByRole('tab', { name: 'Two' }).getBoundingClientRect = () =>
        rect(150 - list.scrollLeft, 270 - list.scrollLeft);
      resized.forEach((callback) => callback());

      expect(list.scrollLeft).toBe(94);
      expect(list.style.maskImage).toContain('transparent');
    });
  });

  it('does not fill by default', () => {
    const { container } = renderTabs();
    expect(container.firstElementChild).not.toHaveClass('flex-1');
    expect(screen.getByRole('tabpanel')).not.toHaveClass('overflow-y-auto');
  });

  it('makes the root a filling column and scrolls the active panel when fill is set', () => {
    const { container } = renderTabs({ fill: true });
    expect(container.firstElementChild).toHaveClass('flex', 'flex-col', 'flex-1', 'min-h-0');
    expect(screen.getByRole('tabpanel')).toHaveClass('flex-1', 'min-h-0', 'overflow-y-auto');
  });
});
