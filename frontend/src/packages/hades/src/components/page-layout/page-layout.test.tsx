import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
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

  it('draws its edges as hairline shadows, not borders', () => {
    render(
      <PageLayout sidebar="SIDEBAR" sidebarHeader="BRAND" header="HEADER">
        main
      </PageLayout>,
    );
    const aside = screen.getByRole('complementary');
    expect(aside.className).toContain('shadow-[1px_0_0_0_var(--color-border-subtle)]');
    expect(aside.className).not.toContain('border-r');
    expect(screen.getByText('HEADER').className).toContain(
      'shadow-[0_1px_0_0_var(--color-border-subtle)]',
    );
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
    expect(screen.getByText('BRAND')).toHaveClass('h-14', 'md:h-16');
    expect(screen.getByText('HEADER')).toHaveClass('h-14', 'md:h-16');
  });
});
