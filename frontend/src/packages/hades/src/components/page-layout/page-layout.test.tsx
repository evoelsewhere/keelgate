import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { PageLayout } from './page-layout';

/**
 * The responsive behaviour under test: when a `mobileDrawer` is supplied, the
 * fixed `<aside>` sidebar is hidden below `md` (the drawer takes over), and the
 * drawer slot is rendered. Without a drawer, the sidebar stays visible at all
 * widths. The drawer slot is inert unless a `sidebar` is also provided.
 */
describe('PageLayout', () => {
  it('renders its children', () => {
    render(<PageLayout>main content</PageLayout>);
    expect(screen.getByText('main content')).toBeInTheDocument();
  });

  it('keeps the fixed sidebar visible when no mobileDrawer is provided', () => {
    render(<PageLayout sidebar="SIDEBAR">main</PageLayout>);
    const aside = screen.getByRole('complementary');
    expect(aside).toHaveClass('flex');
    expect(aside).not.toHaveClass('hidden');
  });

  it('hides the fixed sidebar below md and renders the drawer when a mobileDrawer is provided', () => {
    render(
      <PageLayout sidebar="SIDEBAR" mobileDrawer="DRAWER">
        main
      </PageLayout>,
    );
    const aside = screen.getByRole('complementary');
    // `hidden md:flex` — sidebar collapses on mobile, reappears at md+
    expect(aside).toHaveClass('hidden');
    expect(aside).toHaveClass('md:flex');
    expect(screen.getByText('DRAWER')).toBeInTheDocument();
  });

  it('does not render the mobileDrawer slot when there is no sidebar', () => {
    render(<PageLayout mobileDrawer="DRAWER">main</PageLayout>);
    expect(screen.queryByText('DRAWER')).not.toBeInTheDocument();
  });

  it('is an icon rail from md, and full width from lg', () => {
    render(<PageLayout sidebar="SIDEBAR">main</PageLayout>);
    const aside = screen.getByRole('complementary');
    expect(aside).toHaveClass('md:w-14', 'lg:w-60');
    expect(aside).not.toHaveAttribute('data-collapsed');
  });

  it('stays the icon rail at lg when the viewer folded it, so the first paint has the right width', () => {
    render(
      <PageLayout sidebar="SIDEBAR" sidebarCollapsed>
        main
      </PageLayout>,
    );
    const aside = screen.getByRole('complementary');
    expect(aside).toHaveClass('lg:w-14');
    expect(aside).not.toHaveClass('lg:w-60');
    expect(aside).toHaveAttribute('data-collapsed', 'true');
  });

  it('has the width the viewer dragged it to, and tells the caller once a drag ends', () => {
    const onChange = vi.fn();
    const onFold = vi.fn();
    const { rerender } = render(
      <PageLayout
        sidebar="SIDEBAR"
        sidebarWidth={300}
        onSidebarWidthChange={onChange}
        onSidebarFold={onFold}
      >
        main
      </PageLayout>,
    );
    const aside = screen.getByRole('complementary');
    expect(aside).toHaveClass('lg:w-(--sidebar-width)', 'transition-[width]');
    expect(aside.style.getPropertyValue('--sidebar-width')).toBe('300px');
    const handle = screen.getByRole('separator', { name: 'Sidebar width' });
    fireEvent.pointerDown(handle, { button: 0, clientX: 300 });
    fireEvent.pointerMove(handle, { clientX: 340 });
    expect(aside.style.getPropertyValue('--sidebar-width')).toBe('340px');
    expect(aside).not.toHaveClass('transition-[width]');
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.pointerUp(handle);
    expect(onChange.mock.calls).toEqual([[340]]);
    fireEvent.pointerDown(handle, { button: 0, clientX: 300 });
    fireEvent.pointerMove(handle, { clientX: 60 });
    expect(onFold).toHaveBeenCalledTimes(1);

    rerender(
      <PageLayout
        sidebar="SIDEBAR"
        sidebarWidth={300}
        sidebarCollapsed
        onSidebarWidthChange={onChange}
      >
        main
      </PageLayout>,
    );
    expect(screen.queryByRole('separator')).not.toBeInTheDocument();
  });

  it('parts the sidebar from the sheet by tone, with no rule between them', () => {
    const { container } = render(
      <PageLayout sidebar="SIDEBAR" sidebarHeader="BRAND" header="HEADER">
        main
      </PageLayout>,
    );
    expect(container.firstElementChild).toHaveClass('bg-canvas');
    expect(screen.getByRole('complementary').className).not.toMatch(/border|shadow/);
    expect(screen.getByText('BRAND').className).not.toMatch(/border|shadow-/);
    const sheet = container.querySelector('[data-slot="page-layout-sheet"]');
    expect(sheet).toHaveClass('bg-surface', 'md:rounded-lg');
    expect(sheet).toContainElement(screen.getByText('HEADER'));
    expect(sheet).toContainElement(screen.getByRole('main'));
  });

  it('draws a hairline under the header only while the page is scrolled beneath it', () => {
    render(
      <PageLayout header="HEADER">
        <div data-testid="inner">main</div>
      </PageLayout>,
    );
    const header = screen.getByText('HEADER');
    const main = screen.getByRole('main');
    expect(header).not.toHaveAttribute('data-scrolled');

    fireEvent.scroll(screen.getByTestId('inner'), { target: { scrollTop: 40 } });
    expect(header).not.toHaveAttribute('data-scrolled');

    fireEvent.scroll(main, { target: { scrollTop: 40 } });
    expect(header).toHaveAttribute('data-scrolled', 'true');

    fireEvent.scroll(main, { target: { scrollTop: 0 } });
    expect(header).not.toHaveAttribute('data-scrolled');
  });

  it('scrolls the sidebar without drawing a scrollbar, so the rail keeps its width', () => {
    render(<PageLayout sidebar={<a href="#x">SIDEBAR</a>}>main</PageLayout>);
    const scroller = screen.getByText('SIDEBAR').parentElement;
    expect(scroller).toHaveClass('overflow-y-auto', '[scrollbar-width:none]');
  });

  it('gives the sidebar header and the page header the same height at every width', () => {
    render(
      <PageLayout sidebar="SIDEBAR" sidebarHeader="BRAND" header="HEADER">
        main
      </PageLayout>,
    );
    expect(screen.getByText('BRAND')).toHaveClass('h-12');
    expect(screen.getByText('HEADER')).toHaveClass('h-12');
  });
});
