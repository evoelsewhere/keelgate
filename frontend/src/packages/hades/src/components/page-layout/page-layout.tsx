import * as React from 'react';
import { cn } from '../../utils';

// ── Props ─────────────────────────────────────────────────────────────────────

export interface PageLayoutProps {
  /** Fixed-width left sidebar (optional — omit for full-width layouts). */
  sidebar?: React.ReactNode;
  /**
   * Optional content pinned to the top of the sidebar shell, rendered as a
   * semantic `<header>`. Intended for branding, logo rows, and similar
   * persistent sidebar header content.
   *
   * Has no effect when `sidebar` is not provided.
   */
  sidebarHeader?: React.ReactNode;
  /**
   * Optional content pinned to the bottom of the sidebar shell, rendered as a
   * semantic `<footer>`. Intended for user identity rows, logout buttons, and
   * similar persistent sidebar footer content.
   *
   * Has no effect when `sidebar` is not provided.
   */
  sidebarFooter?: React.ReactNode;
  /** Fixed top header bar (optional). */
  header?: React.ReactNode;
  /**
   * Mobile sidebar drawer overlay (optional). When provided, the fixed sidebar
   * `<aside>` is hidden on viewports narrower than `md` (768 px) and this slot
   * is rendered in its place. Use a slide-in Radix Dialog drawer that wraps the
   * same sidebar content.
   *
   * Has no effect when `sidebar` is not provided.
   */
  mobileDrawer?: React.ReactNode;
  /**
   * Folds the sidebar to an icon rail at `lg` and above. From `md` to `lg` the sidebar is the
   * rail whatever this says, and below `md` it is the drawer. Set from stored state, so the width
   * is right on the first paint.
   */
  sidebarCollapsed?: boolean;
  /** Main scrollable content. */
  children: React.ReactNode;
  className?: string;
}

// ── Component ─────────────────────────────────────────────────────────────────

/**
 * PageLayout
 *
 * Top-level page shell that enforces the three-zone layout: a fixed sidebar,
 * a fixed header bar, and a scrollable main content area. Compose with
 * `Section` for internal content grouping.
 *
 * The sidebar stands on the canvas; the header and the content share one sheet
 * that lies on it, so the change of tone parts them and no rule crosses the page.
 * Below `md` the sheet fills the screen. The header draws a hairline only while
 * content is scrolled beneath it.
 *
 * Sidebar and header are both optional: omit the sidebar for full-width
 * canvas layouts; omit the header for minimal shells.
 *
 * ```tsx
 * // Full shell — sidebar + sidebar header + sidebar footer + header + scrollable main
 * <PageLayout
 *   sidebarHeader={<BrandRow />}
 *   sidebar={<SidebarNav />}
 *   sidebarFooter={<UserRow />}
 *   header={<Header />}
 * >
 *   <Section heading="Overview">…</Section>
 * </PageLayout>
 *
 * // No sidebar — full-width canvas (e.g. AI chat, doc editor)
 * <PageLayout header={<Header />}>
 *   <Section>…</Section>
 * </PageLayout>
 *
 * // Bare shell — just the scrollable main area
 * <PageLayout>
 *   <Section>…</Section>
 * </PageLayout>
 * ```
 */
const PageLayout = ({
  sidebar,
  sidebarHeader,
  sidebarFooter,
  header,
  mobileDrawer,
  sidebarCollapsed = false,
  children,
  className,
}: PageLayoutProps) => {
  const [scrolled, setScrolled] = React.useState(false);
  return (
    <div
      data-slot="page-layout"
      className={cn('flex h-dvh w-full overflow-hidden bg-canvas', className)}
    >
      {/* Mobile drawer overlay — only rendered on viewports narrower than md when provided */}
      {sidebar && mobileDrawer}

      {sidebar && (
        <aside
          data-slot="page-layout-sidebar"
          data-collapsed={sidebarCollapsed || undefined}
          className={cn(
            // The block padding is the sheet's margin, so the logo and the header share a line.
            'h-full shrink-0 flex-col md:py-2',
            // A rail from md; full width from lg unless folded.
            'w-60 md:w-14 transition-[width] duration-200 motion-reduce:transition-none',
            sidebarCollapsed ? 'lg:w-14' : 'lg:w-60',
            // Hide the fixed sidebar on mobile; the drawer takes over below md
            mobileDrawer ? 'hidden md:flex' : 'flex',
          )}
        >
          {sidebarHeader && <header className="h-12 shrink-0">{sidebarHeader}</header>}
          {/* The menu is built to fit without scrolling. On a window too short for it, it scrolls
            with no scrollbar drawn (nothing to take width from the rail's icons); every link stays
            reachable with the wheel, touch and the keyboard, which scrolls to the focused link. */}
          <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden [scrollbar-width:none]">
            {sidebar}
          </div>
          {sidebarFooter && <footer className="shrink-0">{sidebarFooter}</footer>}
        </aside>
      )}
      <div
        data-slot="page-layout-sheet"
        className={cn(
          'flex min-w-0 flex-1 flex-col overflow-hidden bg-surface',
          'md:my-2 md:mr-2 md:rounded-lg md:shadow-sm',
          !sidebar && 'md:ml-2',
        )}
      >
        {header && (
          <header
            data-scrolled={scrolled || undefined}
            className={cn(
              // Above the content, which would otherwise cover the hairline.
              'relative z-10 flex h-12 shrink-0 items-center px-4 transition-shadow duration-150 md:px-6',
              scrolled && 'shadow-[0_1px_0_0_var(--color-border-subtle)]',
            )}
          >
            {header}
          </header>
        )}
        <main
          className="min-w-0 flex-1 overflow-y-auto"
          onScroll={(e) => {
            // A list or menu inside the page scrolls on its own; React hands its event up as well.
            if (e.target === e.currentTarget) setScrolled(e.currentTarget.scrollTop > 0);
          }}
        >
          {children}
        </main>
      </div>
    </div>
  );
};

PageLayout.displayName = 'PageLayout';

export { PageLayout };
