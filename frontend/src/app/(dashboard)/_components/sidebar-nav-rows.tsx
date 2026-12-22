'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The rows of the sidebar: a group, an item with or without
 * children, and the same in the icon rail, plus its loading and empty states. `dashboard-sidebar.tsx`
 * decides what is shown; these draw it.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Button,
  Icon,
  NavBranch,
  NavItem,
  NavRow,
  NavSection,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Skeleton,
  Stack,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import type { NavChild } from '../_utils/nav-entries';
import type { ActiveNav, ResolvedGroup, ResolvedItem } from '../_utils/nav-layout';
import type { NavBadge, NavBadges } from './nav-badges';

// ── Shared ────────────────────────────────────────────────────────────────────

export interface RowContext {
  active: ActiveNav;
  badges: NavBadges;
  /** Called when a link is followed: the drawer closes itself with it. */
  onNavigate?: () => void;
  isGroupOpen: (groupId: string) => boolean;
  onGroupOpenChange: (groupId: string, open: boolean) => void;
  isBranchOpen: (itemId: string) => boolean;
  onBranchOpenChange: (itemId: string, open: boolean) => void;
}

type LinkEntry = Pick<NavChild, 'id' | 'label' | 'href' | 'wip'>;

function badgeProps(badge: NavBadge | undefined) {
  return badge
    ? { badge: badge.count, badgeTone: badge.tone, badgeLabel: badge.label }
    : { badge: undefined };
}

/** The link of one entry. Prefetched on a mouse or focus reaching it, never on render or touch. */
function EntryLink({
  entry,
  icon,
  size,
  current,
  badge,
  collapsed,
  onNavigate,
}: {
  entry: LinkEntry;
  icon?: ReactNode;
  size?: 'md' | 'sm';
  current: boolean;
  badge?: NavBadge;
  collapsed?: boolean;
  onNavigate?: () => void;
}) {
  const router = useRouter();
  if (entry.wip) {
    return (
      <NavItem
        state="disabled"
        size={size}
        icon={icon}
        collapsed={collapsed}
        {...badgeProps(badge)}
      >
        {entry.label}
      </NavItem>
    );
  }
  return (
    <NavItem
      state={current ? 'active' : 'default'}
      aria-current={current ? 'page' : undefined}
      size={size}
      icon={icon}
      collapsed={collapsed}
      {...badgeProps(badge)}
      asChild
    >
      {/* Prefetched when a mouse or focus reaches the link, not when it renders: every page load
          would otherwise fetch every route twice. Touch is left out on purpose: iOS fires
          synthetic mouse and touch events before the click, and work in them can make Safari
          drop the tap, so links needed a long press. */}
      <Link
        href={entry.href}
        prefetch={false}
        onClick={onNavigate}
        onPointerEnter={(e) => {
          if (e.pointerType === 'mouse') router.prefetch(entry.href);
        }}
        onFocus={() => router.prefetch(entry.href)}
      >
        {entry.label}
      </Link>
    </NavItem>
  );
}

// ── Full width ────────────────────────────────────────────────────────────────

function SidebarChild({ child, ctx }: { child: NavChild; ctx: RowContext }) {
  return (
    <NavRow>
      <EntryLink
        entry={child}
        size="sm"
        current={ctx.active.childId === child.id}
        badge={child.badgeKey ? ctx.badges[child.badgeKey] : undefined}
        onNavigate={ctx.onNavigate}
      />
    </NavRow>
  );
}

function SidebarItem({ item, ctx }: { item: ResolvedItem; ctx: RowContext }) {
  const link = (
    <EntryLink
      entry={item}
      icon={<Icon name={item.icon} />}
      current={ctx.active.itemId === item.id && ctx.active.childId === null}
      badge={item.badgeKey ? ctx.badges[item.badgeKey] : undefined}
      onNavigate={ctx.onNavigate}
    />
  );

  if (item.children.length === 0) return <NavRow>{link}</NavRow>;

  const open = ctx.isBranchOpen(item.id);
  return (
    <NavBranch
      open={open}
      onOpenChange={(next) => ctx.onBranchOpenChange(item.id, next)}
      row={
        <NavRow
          action={
            <Button
              variant="muted"
              size="icon-sm"
              aria-label={`${open ? 'Hide' : 'Show'} ${item.label} pages`}
              aria-expanded={open}
              onClick={() => ctx.onBranchOpenChange(item.id, !open)}
            >
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" />
            </Button>
          }
        >
          {link}
        </NavRow>
      }
    >
      {item.children.map((child) => (
        <SidebarChild key={child.id} child={child} ctx={ctx} />
      ))}
    </NavBranch>
  );
}

export function SidebarGroup({ group, ctx }: { group: ResolvedGroup; ctx: RowContext }) {
  const badge = group.badgeKey ? ctx.badges[group.badgeKey] : undefined;
  return (
    <NavSection
      label={group.label}
      open={ctx.isGroupOpen(group.id)}
      onOpenChange={(open) => ctx.onGroupOpenChange(group.id, open)}
      badge={badge?.count}
      badgeTone={badge?.tone}
      badgeLabel={badge?.label}
    >
      {group.items.map((item) => (
        <SidebarItem key={item.id} item={item} ctx={ctx} />
      ))}
    </NavSection>
  );
}

// ── Icon rail ─────────────────────────────────────────────────────────────────

/** What the rail's tooltip says: the label, and the figure when there is one. */
function tipText(label: string, badge: NavBadge | undefined) {
  return badge ? `${label} · ${badge.label}` : label;
}

function RailItem({ item, ctx }: { item: ResolvedItem; ctx: RowContext }) {
  const badge = item.badgeKey ? ctx.badges[item.badgeKey] : undefined;
  const current = ctx.active.itemId === item.id;

  if (item.children.length === 0) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <Stack>
            <EntryLink
              entry={item}
              icon={<Icon name={item.icon} />}
              current={current && ctx.active.childId === null}
              badge={badge}
              collapsed
              onNavigate={ctx.onNavigate}
            />
          </Stack>
        </TooltipTrigger>
        <TooltipContent side="right">{tipText(item.label, badge)}</TooltipContent>
      </Tooltip>
    );
  }

  // An item with children opens a flyout beside the rail: its own page first, then its children.
  return (
    <Popover>
      <Tooltip>
        <TooltipTrigger asChild>
          <PopoverTrigger asChild>
            <NavItem
              collapsed
              state={current ? 'active' : 'default'}
              icon={<Icon name={item.icon} />}
              aria-haspopup="menu"
              {...badgeProps(badge)}
            >
              {item.label}
            </NavItem>
          </PopoverTrigger>
        </TooltipTrigger>
        <TooltipContent side="right">{tipText(item.label, badge)}</TooltipContent>
      </Tooltip>
      <PopoverContent side="right" align="start" sideOffset={12} aria-label={`${item.label} pages`}>
        <Stack gap="none">
          <EntryLink
            entry={item}
            size="sm"
            current={current && ctx.active.childId === null}
            onNavigate={ctx.onNavigate}
          />
          {item.children.map((child) => (
            <EntryLink
              key={child.id}
              entry={child}
              size="sm"
              current={ctx.active.childId === child.id}
              onNavigate={ctx.onNavigate}
            />
          ))}
        </Stack>
      </PopoverContent>
    </Popover>
  );
}

export function RailGroup({ group, ctx }: { group: ResolvedGroup; ctx: RowContext }) {
  return (
    <NavSection label={group.label} open rail onOpenChange={() => {}}>
      {group.items.map((item) => (
        <RailItem key={item.id} item={item} ctx={ctx} />
      ))}
    </NavSection>
  );
}

// ── Loading and empty ─────────────────────────────────────────────────────────

/**
 * What the sidebar shows until the session says which pages the viewer may open. It follows the
 * saved group order and folding, so the shape does not jump when the real rows arrive.
 */
export function NavSkeleton({
  rail,
  groups,
}: {
  rail: boolean;
  groups: { id: string; rows: number; open: boolean }[];
}) {
  return (
    <Stack gap="snug" role="status" aria-busy="true" aria-label="Loading navigation">
      {groups.map((group) => (
        <Stack key={group.id} gap="tight" align={rail ? 'center' : undefined}>
          {!rail && (
            <Stack paddingInline="cozy" paddingBlock="tight">
              <Skeleton width="third" size="xs" />
            </Stack>
          )}
          {group.open &&
            Array.from({ length: rail ? Math.min(group.rows, 3) : group.rows }, (_, i) =>
              rail ? (
                <Skeleton key={i} shape="block" size="md" width="quarter" />
              ) : (
                <Stack
                  key={i}
                  direction="horizontal"
                  align="center"
                  gap="snug"
                  paddingInline="cozy"
                >
                  <Skeleton shape="block" size="sm" width="quarter" />
                  <Skeleton size="sm" width={i % 2 === 0 ? 'half' : 'two-thirds'} />
                </Stack>
              ),
            )}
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
