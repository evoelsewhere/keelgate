'use client';

/**
 * @tier 3 — dashboard-scoped. What the widgets are made of: the loading, failed and empty states of
 * a widget's body, a row that opens a page, and a row of a ranking.
 */

import type { ReactNode } from 'react';
import { Button, Icon, List, ListItem, Progress, Skeleton, Stack, Text } from '@keelgate/hades';
import { RowLink, TimeAgo } from '@keelgate/components';
import { shortRelativeTime } from '../../agents/_types';
import { useResource } from '../_hooks/use-resource';

export function WidgetLoading({ rows = 4 }: { rows?: number }) {
  return (
    <Stack gap="cozy" role="status" aria-label="Loading" aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <Stack key={i} justify="center" style={{ height: 32 }}>
          <Skeleton shape="block" width="full" size="md" />
        </Stack>
      ))}
    </Stack>
  );
}

/** One line in the middle of the widget: nothing to show, which is not an error. */
export function WidgetEmpty({ children }: { children: ReactNode }) {
  return (
    <Stack align="center" justify="center" grow style={{ minHeight: 96 }}>
      <Text size="supporting" color="muted" align="center">
        {children}
      </Text>
    </Stack>
  );
}

export function WidgetFailed({
  what,
  code,
  onRetry,
}: {
  /** What did not load, as the start of a sentence: "Spend". */
  what: string;
  code: number;
  onRetry: () => void;
}) {
  const refused = code === 403;
  return (
    <Stack align="center" justify="center" gap="cozy" grow role="alert" style={{ minHeight: 96 }}>
      <Text size="supporting" color="muted" align="center">
        {refused ? `Your role does not include this: ${what}` : `${what} did not load`}
      </Text>
      {!refused && (
        <Button size="xs" variant="outline" onClick={onRetry}>
          <Icon name="refresh-cw" size="2xs" />
          Try again
        </Button>
      )}
    </Stack>
  );
}

/** A widget's body over one URL, once it is read. */
export function Loaded<T>({
  url,
  what,
  rows,
  children,
}: {
  url: string;
  what: string;
  rows?: number;
  children: (data: T) => ReactNode;
}) {
  const { resource, retry } = useResource<T>(url);
  if (resource.status === 'loading') return <WidgetLoading {...(rows !== undefined && { rows })} />;
  if (resource.status === 'failed')
    return <WidgetFailed what={what} code={resource.code} onRetry={retry} />;
  return <>{children(resource.data)}</>;
}

/** Rows that open a page reach past the widget's text, so that text lines up with its title. */
export function LinkRows({ children }: { children: ReactNode }) {
  return (
    <Stack align="stretch" style={{ marginInline: -8 }}>
      <List>{children}</List>
    </Stack>
  );
}

/** One entry that opens a page: a mark, its title, one line of facts and how long ago it was. */
export function LinkRow({
  leading,
  title,
  detail,
  href,
  at,
  known = true,
}: {
  leading: ReactNode;
  title: string;
  detail: ReactNode;
  href: string;
  at?: string | undefined;
  /** False for a run without a title, which reads muted. */
  known?: boolean;
}) {
  return (
    <ListItem>
      <Stack
        direction="horizontal"
        align="center"
        gap="cozy"
        position="relative"
        paddingBlock="snug"
        paddingInline="snug"
        minWidth="none"
      >
        <Stack shrink>{leading}</Stack>
        <Stack gap="none" grow minWidth="none">
          <RowLink
            href={href}
            weight={known ? 'emphasis' : 'regular'}
            color={known ? 'foreground' : 'subtle'}
          >
            {title}
          </RowLink>
          <Text size="caption" color="muted" truncate>
            {detail}
          </Text>
        </Stack>
        {at !== undefined && (
          <Stack shrink>
            <Text size="caption" color="subtle" tabular>
              <TimeAgo at={at} format={shortRelativeTime} />
            </Text>
          </Stack>
        )}
      </Stack>
    </ListItem>
  );
}

/** One row of a ranking: its name, its value, and a bar for its part of the largest. */
export function RankRow({
  leading,
  name,
  value,
  share,
}: {
  leading?: ReactNode;
  name: string;
  value: string;
  /** From 0 to 1, against the largest row. */
  share: number;
}) {
  return (
    <ListItem>
      <Stack gap="tight" paddingBlock="tight" align="stretch">
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          {leading}
          <Stack grow minWidth="none">
            <Text size="supporting" truncate title={name}>
              {name}
            </Text>
          </Stack>
          <Text size="supporting" tabular>
            {value}
          </Text>
        </Stack>
        <Progress value={Math.round(share * 100)} label={`${name}: ${value}`} size="hairline" />
      </Stack>
    </ListItem>
  );
}
