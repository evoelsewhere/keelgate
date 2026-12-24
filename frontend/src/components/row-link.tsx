/**
 * @tier 2 — App-level shared (no keelgate domain knowledge). Used by: dashboard, runs.
 *
 * The link of a row or card that opens as a whole. Its hit area is stretched over the nearest
 * `position="relative"` parent, so the row opens in a new tab like any link and holds one tab stop.
 * A control beside it goes in `AboveRowLink`, which keeps its own click.
 *
 * @promote-to-tier-1 if: a surface outside the dashboard needs it; Hades candidate, which needs
 * human approval before any Hades change.
 */
import type { ReactNode } from 'react';
import Link from 'next/link';
import { Stack, Text, type TextProps } from '@keelgate/hades';

export interface RowLinkProps {
  href: string;
  children: string;
  size?: TextProps['size'];
  weight?: TextProps['weight'];
  color?: TextProps['color'];
  /** Lines before the text ends in an ellipsis. */
  lines?: 1 | 2;
}

const HIT_AREA =
  "text-inherit no-underline after:absolute after:inset-0 after:rounded-md after:content-[''] hover:after:bg-foreground/[0.03] focus-visible:outline-none focus-visible:after:shadow-[inset_0_0_0_2px_var(--color-accent)]";

const CLAMP_2 = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
  overflowWrap: 'anywhere',
} as const;

export function RowLink({
  href,
  children,
  size = 'supporting',
  weight = 'emphasis',
  color = 'foreground',
  lines = 1,
}: RowLinkProps) {
  return (
    <Text
      size={size}
      weight={weight}
      color={color}
      title={children}
      {...(lines === 1 ? { truncate: true } : { style: CLAMP_2 })}
    >
      <Link href={href} className={HIT_AREA}>
        {children}
      </Link>
    </Text>
  );
}

/** Controls on a row that a `RowLink` covers, such as chips with links of their own. */
export function AboveRowLink({ children }: { children: ReactNode }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      minWidth="none"
      style={{ position: 'relative', zIndex: 1 }}
    >
      {children}
    </Stack>
  );
}
