'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The rows of the sidebar: a group of places, full width or in the
 * icon rail, plus its loading and empty states. `dashboard-sidebar.tsx` decides what is shown.
 */

import { Fragment, useId, type ReactNode } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Button,
  Icon,
  NavItem,
  Skeleton,
  Stack,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import type { NavGroup } from '../_utils/nav-entries';
import type { ActiveNav, ResolvedGroup, ResolvedPlace } from '../_utils/nav-layout';

export interface RowContext {
  rail: boolean;
  active: ActiveNav | null;
  /** Called when a link is followed: the drawer closes itself with it. */
  onNavigate?: () => void;
  /** What stands under a place, by its id. */
  under?: Record<string, ReactNode>;
  /** A count beside a place, by its id, with what it counts. */
  counts?: Record<string, { count: number; label: string }>;
}

/** The link of one place. Prefetched on a mouse or focus reaching it, never on render or touch. */
function PlaceLink({ place, ctx }: { place: ResolvedPlace; ctx: RowContext }) {
  const router = useRouter();
  const { active, rail, onNavigate } = ctx;
  const current = active?.place.id === place.id;
  // `page` is for the page the link leads to; on another page of the place it only holds it.
  const count = ctx.counts?.[place.id];
  const own = current && active.exact && active.page.href === place.href;
  return (
    <NavItem
      state={current ? 'active' : 'default'}
      aria-current={own ? 'page' : current ? 'true' : undefined}
      icon={<Icon name={place.icon} />}
      iconSize="lg"
      collapsed={rail}
      {...(count && { badge: count.count, badgeLabel: count.label })}
      asChild
    >
      {/* Prefetched when a mouse or focus reaches the link, not when it renders: every page load
          would otherwise fetch every route twice. Touch is left out on purpose: iOS fires
          synthetic mouse and touch events before the click, and work in them can make Safari
          drop the tap, so links needed a long press. */}
      <Link
        href={place.href}
        prefetch={false}
        onClick={onNavigate}
        onPointerEnter={(e) => {
          if (e.pointerType === 'mouse') router.prefetch(place.href);
        }}
        onFocus={() => router.prefetch(place.href)}
      >
        {place.label}
      </Link>
    </NavItem>
  );
}

function Place({ place, ctx }: { place: ResolvedPlace; ctx: RowContext }) {
  if (!ctx.rail) return <PlaceLink place={place} ctx={ctx} />;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Stack>
          <PlaceLink place={place} ctx={ctx} />
        </Stack>
      </TooltipTrigger>
      <TooltipContent side="right">{place.label}</TooltipContent>
    </Tooltip>
  );
}

export function PlaceGroup({ group, ctx }: { group: ResolvedGroup; ctx: RowContext }) {
  const headingId = useId();
  const heading = group.label !== undefined && !ctx.rail;
  return (
    <Stack
      gap="none"
      role="group"
      {...(heading ? { 'aria-labelledby': headingId } : { 'aria-label': group.label ?? 'Start' })}
    >
      {heading && (
        <Stack paddingInline="cozy" paddingBlock="tight">
          <Text
            id={headingId}
            size="micro"
            weight="emphasis"
            color="subtle"
            style={{ lineHeight: '16px' }}
          >
            {group.label}
          </Text>
        </Stack>
      )}
      {group.places.map((place) => (
        <Fragment key={place.id}>
          <Place place={place} ctx={ctx} />
          {ctx.under?.[place.id]}
        </Fragment>
      ))}
    </Stack>
  );
}

// ── Loading and empty ─────────────────────────────────────────────────────────

/** What the sidebar shows until the session says which places the viewer may open. */
export function NavSkeleton({ rail, groups }: { rail: boolean; groups: readonly NavGroup[] }) {
  return (
    <Stack gap="cozy" role="status" aria-busy="true" aria-label="Loading navigation">
      {groups.map((group) => (
        <Stack key={group.id} gap="none" align={rail ? 'center' : undefined}>
          {!rail && group.label !== undefined && (
            <Stack paddingInline="cozy" paddingBlock="snug">
              <Skeleton width="third" size="xs" />
            </Stack>
          )}
          {group.places.map((place, i) => (
            <Stack
              key={place.id}
              direction="horizontal"
              align="center"
              gap="snug"
              paddingInline={rail ? 'none' : 'cozy'}
              style={{ height: 32 }}
            >
              <Stack style={{ width: 16 }}>
                <Skeleton shape="block" size="sm" width="full" />
              </Stack>
              {!rail && (
                <Stack grow>
                  <Skeleton size="sm" width={i % 2 === 0 ? 'half' : 'two-thirds'} />
                </Stack>
              )}
            </Stack>
          ))}
        </Stack>
      ))}
    </Stack>
  );
}

/** The viewer holds no scope that opens any page of the console. */
export function NavEmpty({ rail }: { rail: boolean }) {
  if (rail) {
    return (
      <Stack
        align="center"
        paddingBlock="comfortable"
        role="status"
        aria-label="No pages available"
      >
        <Icon name="lock" color="subtle" />
      </Stack>
    );
  }
  return (
    <Stack gap="snug" align="start" paddingInline="cozy" paddingBlock="comfortable" role="status">
      <Icon name="lock" color="subtle" />
      <Text size="supporting" weight="emphasis">
        No pages to open
      </Text>
      <Text size="caption" color="muted">
        Your account holds no access to the console yet. Ask an administrator for a role.
      </Text>
    </Stack>
  );
}

/** What the viewer may open could not be read, which says nothing about their access. */
export function NavUnread({ rail, onRetry }: { rail: boolean; onRetry?: () => void }) {
  if (rail) {
    return (
      <Stack align="center" paddingBlock="comfortable" role="status">
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Your permissions did not load. Try again"
          title="Your permissions did not load. Try again"
          onClick={onRetry}
        >
          <Icon name="triangle-alert" color="status-degraded" label="" />
        </Button>
      </Stack>
    );
  }
  return (
    <Stack gap="snug" align="start" paddingInline="cozy" paddingBlock="comfortable" role="status">
      <Icon name="triangle-alert" color="status-degraded" />
      <Text size="supporting" weight="emphasis">
        Your permissions did not load
      </Text>
      <Text size="caption" color="muted">
        The console could not read what you may open. It tries again by itself.
      </Text>
      <Button size="sm" variant="outline" onClick={onRetry}>
        Try again
      </Button>
    </Stack>
  );
}
