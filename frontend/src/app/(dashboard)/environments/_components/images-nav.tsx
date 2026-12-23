'use client';

/** @tier 3 — environments-scoped. Goes between the sandbox images and the team's own services. */

import NextLink from 'next/link';
import { Button, Stack } from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';

const SECTIONS = [
  { href: APP_ROUTES.sandboxImages, label: 'Sandbox images' },
  { href: APP_ROUTES.teamServices, label: 'Your services' },
] as const;

export function ImagesNav({ current }: { current: (typeof SECTIONS)[number]['href'] }) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  return (
    <Stack
      role="navigation"
      direction="horizontal"
      gap="tight"
      wrap
      aria-label="What a sandbox runs"
    >
      {SECTIONS.map(({ href, label }) => (
        <Button key={href} size={size} variant={href === current ? 'secondary' : 'ghost'} asChild>
          <NextLink href={href} {...(href === current && { 'aria-current': 'page' as const })}>
            {label}
          </NextLink>
        </Button>
      ))}
    </Stack>
  );
}
