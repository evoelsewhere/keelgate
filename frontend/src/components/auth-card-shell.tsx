'use client';

/**
 * @tier 2 — keelgate-domain-aware: the brand lockup and product tagline. Used by: login, sign-in callback.
 * The sign-in card shared by the login, already-signed-in and tenant picker
 * screens: a brand panel on the left, a title, content and a footer on the right.
 * The panel is hidden on small screens, where the logo moves into the form column.
 * The logo and product name come from the effective brand.
 */
import type { ReactNode } from 'react';
import { BrandLogo, Card, CardFooter, Heading, Show, Stack, Text } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';

/** The brand panel is a recessed surface (DESIGN.md: no gradients), divided from the form by a hairline shadow. */
const PANEL_SURFACE = {
  backgroundColor: 'var(--color-background)',
  boxShadow: '1px 0 0 0 var(--color-border-subtle)',
} as const;

interface AuthCardShellProps {
  title: string;
  description?: string;
  /** The strip under the form side. */
  footer: ReactNode;
  children?: ReactNode;
}

export function AuthCardShell({ title, description, footer, children }: AuthCardShellProps) {
  const brand = useBrand();
  return (
    <Card style={{ width: '100%', maxWidth: 740, overflow: 'hidden' }}>
      <Stack direction="horizontal" gap="none" align="stretch">
        <Show above="md">
          <Stack
            align="center"
            justify="center"
            padding="loose"
            style={{
              width: 330,
              height: '100%',
              minHeight: 400,
              ...PANEL_SURFACE,
            }}
          >
            <Stack align="center" gap="relaxed" textAlign="center">
              <Heading variant="title">
                <BrandLogo
                  dark={brand.logo.dark}
                  light={brand.logo.light}
                  size={40}
                  title={brand.productName}
                />
              </Heading>
              <Stack style={{ textWrap: 'balance' }}>
                <Heading variant="section">Build and run your agent factory.</Heading>
              </Stack>
            </Stack>
          </Stack>
        </Show>

        <Stack grow style={{ minWidth: 0 }}>
          <Stack grow align="center" justify="center" padding="loose">
            <Stack gap="relaxed" style={{ width: '100%', maxWidth: 305 }}>
              <Show below="md">
                <Heading variant="title">
                  <BrandLogo
                    dark={brand.logo.dark}
                    light={brand.logo.light}
                    size={34}
                    title={brand.productName}
                  />
                </Heading>
              </Show>
              <Stack gap="snug">
                <Heading variant="section">{title}</Heading>
                {description && (
                  <Text size="supporting" color="muted">
                    {description}
                  </Text>
                )}
              </Stack>
              {children}
            </Stack>
          </Stack>

          {/* CardFooter already applies border-t border-border-subtle */}
          <CardFooter compact justify="center">
            {footer}
          </CardFooter>
        </Stack>
      </Stack>
    </Card>
  );
}
