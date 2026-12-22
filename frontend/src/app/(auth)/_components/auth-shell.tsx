/**
 * @tier 3 — sign-in-scoped: the one layout of the sign-in, tenant choice, switch refused and
 * consent pages, under `(auth)/` and `auth/`. The logo above one card, on the plain page
 * background. The logo and product name come from the effective brand.
 */
'use client';

import type { ReactNode } from 'react';
import { BrandLogo, Card, Heading, Stack, Text } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';

interface AuthShellProps {
  title: string;
  description?: string;
  /** Stands beside the title, such as the mark of the client asking for access. */
  mark?: ReactNode;
  /** Shows the product's one-line slogan under the logo. The sign-in page only. */
  slogan?: boolean;
  /** The consent card is 480 px wide; every other card is 400 px. */
  wide?: boolean;
  /** A quiet line at the foot of the card. */
  footer?: ReactNode;
  children?: ReactNode;
}

/** The card starts 18% down the screen (the logo takes the 56 px above it), never closer than 32 px. */
const PAGE_PADDING = {
  width: '100%',
  paddingTop: 'max(32px, calc(18vh - 56px))',
  paddingBottom: 32,
} as const;

/** 20 px of padding on a phone, 24 px from a tablet up. */
const CARD_PADDING = { padding: 'clamp(20px, 5vw, 24px)' } as const;

export function AuthShell({
  title,
  description,
  mark,
  slogan = false,
  wide = false,
  footer,
  children,
}: AuthShellProps) {
  const brand = useBrand();
  return (
    <Stack align="center" gap="relaxed" paddingInline="comfortable" style={PAGE_PADDING}>
      <Stack align="center" gap="snug" textAlign="center">
        <Heading variant="title">
          <BrandLogo
            dark={brand.logo.dark}
            light={brand.logo.light}
            size={32}
            title={brand.productName}
          />
        </Heading>
        {slogan && (
          <Text size="supporting" color="muted">
            Build and run your agent factory.
          </Text>
        )}
      </Stack>
      <Stack style={{ width: '100%', maxWidth: wide ? 480 : 400 }}>
        <Card>
          <Stack gap="relaxed" style={CARD_PADDING}>
            {/* A long tenant or client name breaks inside the card. */}
            <Stack
              direction="horizontal"
              align="start"
              gap="cozy"
              style={{ overflowWrap: 'anywhere' }}
            >
              {mark}
              <Stack gap="snug" grow minWidth="none">
                <Heading variant="section">{title}</Heading>
                {description !== undefined && (
                  <Text size="supporting" color="muted">
                    {description}
                  </Text>
                )}
              </Stack>
            </Stack>
            {children}
            {footer}
          </Stack>
        </Card>
      </Stack>
    </Stack>
  );
}
