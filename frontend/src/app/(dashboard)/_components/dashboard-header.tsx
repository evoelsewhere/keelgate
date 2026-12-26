'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { Button, Icon, Show, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { decodeParam } from '../catalogs/_types';
import { JumpToButton } from './jump-to';
import { NeedYou } from './need-you';
import { PlacePages } from './place-pages';
import { SidebarFoldButton } from './sidebar-fold-button';
import { useSidebarState } from './sidebar-state';
import { useNav } from './use-nav';

/**
 * Takes the bar's 24 px padding back, less the 4 px of the button's focus ring, so that the button
 * stands by the logo and not by the page's name.
 */
const BESIDE_RAIL = -20;

/** The name of a page beneath another: what its heading says, where the address does not. */
function detailName(pathname: string): { text: string; known: boolean } {
  // GitHub's return pages end in `created` or a setup id, neither of which names the page.
  if (pathname.startsWith(`${APP_ROUTES.integrations.list}/github/`))
    return { text: 'Connect GitHub', known: true };
  // A preview's id says nothing to a person.
  if (pathname.startsWith(`${APP_ROUTES.catalogs.root}/drafts/`))
    return { text: 'Preview', known: true };
  // Nor does a factory's.
  if (pathname.startsWith(`${APP_ROUTES.factories.list}/`)) return { text: 'Factory', known: true };
  return { text: decodeParam(pathname.split('/').at(-1) ?? ''), known: false };
}

/** Where the viewer is, as far as the page's own heading does not say it. */
function Whereabouts() {
  const pathname = usePathname();
  const { active } = useNav();
  if (active === null) return null;
  const { place, page, exact } = active;

  if (!exact) {
    // The first page of a place carries the place's name, as `Agents`; the others their own.
    const up = page.id === place.pages[0]?.id ? place : page;
    const name = detailName(pathname);
    return (
      <>
        <Show above="sm">
          <Stack direction="horizontal" align="center" gap="snug" shrink>
            <Text asChild as="span" size="supporting" color="muted" truncate>
              <Link href={up.href}>{up.label}</Link>
            </Text>
            <Icon name="chevron-right" size="xs" color="subtle" />
          </Stack>
        </Show>
        <Text as="span" size="supporting" weight="emphasis" mono={!name.known} truncate>
          {name.text}
        </Text>
      </>
    );
  }

  // A place that is one page says its name in the heading right below.
  if (place.pages.length < 2) return null;
  // Triggers, Environments and others are also what their first page is called; beside the pages the
  // name would stand there twice. On a phone the pages are in a row of their own.
  const sameName = place.pages[0]?.label === place.label;
  const name = (
    <Stack shrink>
      <Text as="span" size="supporting" weight="emphasis">
        {place.label}
      </Text>
    </Stack>
  );
  return (
    <>
      {sameName ? <Show below="md">{name}</Show> : name}
      <Show above="md">
        <Stack height="header" minWidth="none">
          <PlacePages />
        </Stack>
      </Show>
    </>
  );
}

/**
 * The top bar. From the left: the navigation button (below `md`) or, beside the icon rail, the button
 * that unfolds the sidebar; the place with its pages, or the way back from a detail page; and on the
 * right what needs the viewer, and on a phone the search. On a phone the pages are a row under the
 * bar (`PlacePagesRow`).
 */
export function DashboardHeader() {
  const { toggle, isOpen, mode, hasFixedSidebar } = useSidebarState();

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
        <Whereabouts />
      </Stack>

      <Stack direction="horizontal" align="center" gap="tight" shrink>
        <NeedYou />
        <Show below="md">
          <JumpToButton form="icon" />
        </Show>
      </Stack>
    </Stack>
  );
}
