'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { Button, Icon, Show, Stack, StatusDot, Text, TruncatingBadge } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { NAV_GROUPS } from '../_utils';
import { useNavBadges } from './nav-badges';
import { useSession } from './permissions-provider';
import { SidebarFoldButton } from './sidebar-fold-button';
import { useSidebarState } from './sidebar-state';

/**
 * Per-section header content: `title` renders on the left of the top bar.
 * Every section of the console is listed: one that is not falls back to a plain "Dashboard" title,
 * which names no page.
 */
interface SectionHeader {
  title: string;
  /** Where the section title leads from one of its detail pages. */
  href?: string;
}

/**
 * Takes the bar's 24 px padding back, less the 4 px of the button's focus ring, so that the button
 * stands by the logo and not by the page's name.
 */
const BESIDE_RAIL = -20;

const SECTIONS: Record<string, SectionHeader> = {
  dashboard: { title: 'Dashboard' },
  runs: { title: 'Runs' },
  agents: { title: 'Agents' },
  triggers: { title: 'Triggers' },
  events: { title: 'Events' },
  environments: { title: 'Environments' },
  connections: { title: 'Connections' },
  profile: { title: 'Profile' },
  policy: { title: 'Policy' },
  settings: { title: 'Platform' },
  'model-gateway': { title: 'Model Gateway' },
  // A server's detail page sits under the Integrations page's MCP servers tab.
  'mcp-gateway': { title: 'MCP servers', href: APP_ROUTES.integrations.tab('mcp-servers') },
  integrations: { title: 'Integrations', href: APP_ROUTES.integrations.list },
  chat: { title: 'Chat' },
  catalogs: { title: 'Catalogs', href: APP_ROUTES.catalogs.root },
};

/** Pages with no navigation entry, named as their headings are. */
const HEADED: Record<string, string> = {
  [APP_ROUTES.sandboxImages]: 'Sandbox images',
  [APP_ROUTES.teamServices]: 'Your services',
};

/** The navigation label of a page that has an entry, such as Policy › Grants. */
function navLabelFor(pathname: string): string | undefined {
  for (const group of NAV_GROUPS) {
    for (const item of group.items) {
      if (item.href === pathname) return item.label;
      const child = item.children?.find((c) => c.href === pathname);
      if (child) return child.label;
    }
  }
  return undefined;
}

/**
 * The top bar. From the left: the navigation button (below `md`) or, beside the icon rail, the button
 * that unfolds the sidebar, the breadcrumb, and on the right
 * what is live in this tenant, the tenant and the version. The theme switch is in the account menu. The breadcrumb takes
 * the space that is left and ends in an ellipsis; the section crumb steps aside below `sm` so the
 * page's own name is what stays at 360 px.
 */
export function DashboardHeader({ version = 'dev' }: { version?: string }) {
  const pathname = usePathname();
  const { toggle, isOpen, mode, hasFixedSidebar } = useSidebarState();
  const { tenants = [], tenantId } = useSession();
  const badges = useNavBadges();

  const segments = pathname.split('/').filter(Boolean);
  const section = segments[0] ?? '';
  // A section with no SECTIONS entry falls back to a plain title; header.title is not optional-chained.
  const header = SECTIONS[section] ?? { title: 'Dashboard' };
  const isDetail = segments.length > 1;
  const slug = segments[segments.length - 1];
  const pageLabel = isDetail ? navLabelFor(pathname) : undefined;
  // The Policy entry opens the section's overview page and carries the section's own name, which
  // would read Policy › Policy.
  const navLabel = pageLabel === header.title ? 'Overview' : pageLabel;
  // GitHub's return pages end in `created` or a setup id, neither of which names the page.
  const returning = section === 'integrations' && segments[1] === 'github' && segments.length > 2;
  // A preview's id says nothing to a person.
  const preview = section === 'catalogs' && segments[1] === 'drafts' && segments.length > 2;
  const pageName = returning
    ? 'Connect GitHub'
    : preview
      ? 'Preview'
      : (HEADED[pathname] ?? navLabel);

  const tenantName = tenants.find((t) => t.active)?.displayName ?? tenantId;
  const failed = badges['runs-attention'];
  const running = badges['runs-running'];

  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      height="full"
      grow
      minWidth="none"
      gap="snug"
    >
      <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
        {/* Hamburger — only visible below md, where the sidebar is a drawer */}
        <Show below="md">
          <Button
            variant="ghost"
            size="icon"
            aria-label={isOpen ? 'Close navigation' : 'Open navigation'}
            aria-expanded={isOpen}
            onClick={toggle}
          >
            <Icon name="menu" />
          </Button>
        </Show>
        {/* The rail is as wide as the logo, so the button that unfolds it stands beside it, here. */}
        {mode === 'rail' && hasFixedSidebar && (
          <Show above="md">
            <Stack style={{ marginLeft: BESIDE_RAIL }}>
              <SidebarFoldButton />
            </Stack>
          </Show>
        )}

        {isDetail ? (
          // Detail: breadcrumb trail (section › item).
          <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
            <Show above="sm">
              <Stack direction="horizontal" align="center" gap="snug" shrink>
                <Text asChild={!!header.href} as="span" size="supporting" color="muted" truncate>
                  {header.href ? <Link href={header.href}>{header.title}</Link> : header.title}
                </Text>
                <Icon name="chevron-right" size="xs" color="subtle" />
              </Stack>
            </Show>
            <Text as="span" size="supporting" weight="emphasis" mono={!pageName} truncate>
              {pageName ?? slug}
            </Text>
          </Stack>
        ) : (
          // Section root: title.
          <Text as="span" size="supporting" weight="emphasis" truncate>
            {header.title}
          </Text>
        )}
      </Stack>

      <Stack direction="horizontal" align="center" gap="snug" shrink>
        {(failed || running) && (
          <Button variant="ghost" size="sm" asChild>
            <Link
              href={APP_ROUTES.runs}
              aria-label={[failed?.label, running?.label].filter(Boolean).join(', ')}
            >
              {failed && (
                <>
                  <StatusDot status="error" size="sm" />
                  <Text as="span" size="caption" color="muted">
                    {failed.count}
                    <Show above="sm" display="inline">
                      {' '}
                      failed
                    </Show>
                  </Text>
                </>
              )}
              {running && (
                <>
                  <StatusDot status="pending" size="sm" pulse />
                  <Text as="span" size="caption" color="muted">
                    {running.count}
                    <Show above="sm" display="inline">
                      {' '}
                      running
                    </Show>
                  </Text>
                </>
              )}
            </Link>
          </Button>
        )}
        {tenantName && (
          <Show above="sm">
            <Stack direction="horizontal" minWidth="none" style={{ maxWidth: 160 }}>
              <TruncatingBadge label={tenantName} variant="outline" textColor="muted" />
            </Stack>
          </Show>
        )}
        <Show above="lg">
          <Text as="span" size="caption" color="subtle" mono>
            {version}
          </Text>
        </Show>
      </Stack>
    </Stack>
  );
}
