'use client';

/** @tier 3 — catalogs/plugins-scoped. What the plugin page's sections are made of. */

import { Anchor, Card, Stack, StatusDot, Text, type StatusDotProps } from '@keelgate/hades';

export const WRAP = { overflowWrap: 'anywhere' } as const;

export const sectionId = (id: string) => `plugin-${id}`;

/** A heading, a sentence where one is needed, and the content. */
export function Section({
  id,
  title,
  note,
  children,
}: {
  id: string;
  title: string;
  note?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <Stack
      id={sectionId(id)}
      role="region"
      aria-labelledby={`${sectionId(id)}-title`}
      gap="cozy"
      align="stretch"
      minWidth="none"
    >
      <Stack gap="tight">
        <Text id={`${sectionId(id)}-title`} weight="strong" role="heading">
          {title}
        </Text>
        {note && (
          <Text size="supporting" color="muted">
            {note}
          </Text>
        )}
      </Stack>
      {children}
    </Stack>
  );
}

/** A link to a file of the plugin, which opens in the page's file browser. */
export function FileLink({
  path,
  onOpen,
  children,
}: {
  path: string;
  onOpen: (path: string) => void;
  children?: React.ReactNode;
}) {
  return (
    <Text size="caption" style={WRAP}>
      <Anchor
        href={`?file=${encodeURIComponent(path)}`}
        onClick={(event) => {
          event.preventDefault();
          onOpen(path);
        }}
      >
        {children ?? path}
      </Anchor>
    </Text>
  );
}

/** One card of rows divided by hairlines. */
export function Rows({ children }: { children: React.ReactNode }) {
  return (
    <Card column divide>
      {children}
    </Card>
  );
}

export function Row({ children, label }: { children: React.ReactNode; label?: string }) {
  return (
    <Stack
      gap="snug"
      paddingInline="comfortable"
      paddingBlock="cozy"
      align="stretch"
      minWidth="none"
      {...(label && { role: 'group', 'aria-label': label })}
    >
      {children}
    </Stack>
  );
}

/** A status as a small dot with its words. */
export function State({
  dot,
  children,
}: {
  dot: StatusDotProps['status'];
  children: React.ReactNode;
}) {
  return (
    <Stack direction="horizontal" align="baseline" gap="tight" minWidth="none">
      <Stack shrink>
        <StatusDot status={dot} size="sm" aria-hidden />
      </Stack>
      <Text as="span" size="supporting">
        {children}
      </Text>
    </Stack>
  );
}
