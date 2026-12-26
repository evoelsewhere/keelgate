'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The pages of the place the viewer is on, as links: in the top
 * bar, and on a phone in a row of their own under it.
 */

import { useEffect, useRef, type MouseEvent } from 'react';
import Link from 'next/link';
import { Button, Navigation, Stack } from '@keelgate/hades';
import type { NavPage } from '../_utils/nav-entries';
import { splitHref } from '../_utils/nav-layout';
import { useNav } from './use-nav';

/**
 * Pages that share one address differ in the `tab` query alone and are in the browser already, so
 * going from one to the other changes the address without asking the server for the page. The rest of
 * the query, such as a period, stays. Next passes the change on to `useSearchParams`.
 */
function switchInPlace(event: MouseEvent, href: string) {
  const { path, tab } = splitHref(href);
  const opensElsewhere =
    event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0;
  if (opensElsewhere || path !== window.location.pathname) return;
  event.preventDefault();
  const params = new URLSearchParams(window.location.search);
  if (params.get('tab') === tab) return;
  if (tab === null) params.delete('tab');
  else params.set('tab', tab);
  const query = params.toString();
  window.history.pushState(null, '', query ? `${path}?${query}` : path);
}

function PageLink({ page, current }: { page: NavPage; current: boolean }) {
  return (
    <Stack
      height="full"
      justify="center"
      shrink
      // The mark sits on the bar's hairline, as the underline of a tab does.
      style={current ? { boxShadow: 'inset 0 -2px 0 0 var(--color-accent)' } : undefined}
    >
      <Button variant={current ? 'ghost' : 'muted'} size="sm" asChild>
        <Link
          href={page.href}
          prefetch={false}
          aria-current={current ? 'page' : undefined}
          onClick={(event) => switchInPlace(event, page.href)}
        >
          {page.label}
        </Link>
      </Button>
    </Stack>
  );
}

const isListed = (page: NavPage) => !page.unlisted;

/** The links, or nothing where the place is one page or the viewer is on a page beneath one. */
export function PlacePages() {
  const { active } = useNav();
  const row = useRef<HTMLDivElement>(null);
  const currentId = active?.page.id;

  // On a narrow bar the row scrolls sideways; the page the viewer is on stays in sight.
  useEffect(() => {
    const strip = row.current;
    const link = strip?.querySelector<HTMLElement>('[aria-current=page]');
    if (!strip || !link) return;
    const past = link.getBoundingClientRect().right - strip.getBoundingClientRect().right;
    const short = strip.getBoundingClientRect().left - link.getBoundingClientRect().left;
    if (past > 0) strip.scrollLeft += past;
    else if (short > 0) strip.scrollLeft -= short;
  }, [currentId]);

  if (!active?.exact || active.place.pages.filter(isListed).length < 2) return null;
  return (
    <Stack
      ref={row}
      height="full"
      overflow="auto"
      minWidth="none"
      style={{ scrollbarWidth: 'none' }}
    >
      <Stack asChild direction="horizontal" gap="none" height="full">
        <Navigation aria-label={`${active.place.label} pages`}>
          {active.place.pages.filter(isListed).map((page) => (
            <PageLink key={page.id} page={page} current={page.id === currentId} />
          ))}
        </Navigation>
      </Stack>
    </Stack>
  );
}

/** The row under the top bar on a phone, where the bar has no room for the links. */
export function PlacePagesRow() {
  const { active } = useNav();
  if (!active?.exact || active.place.pages.filter(isListed).length < 2) return null;
  return (
    <Stack
      paddingInline="tight"
      style={{
        height: 44,
        position: 'sticky',
        top: 0,
        zIndex: 20,
        backgroundColor: 'var(--color-surface)',
        boxShadow: '0 1px 0 0 var(--color-border-subtle)',
      }}
    >
      <PlacePages />
    </Stack>
  );
}
