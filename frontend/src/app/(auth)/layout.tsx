import 'server-only';

import { Stack } from '@keelgate/hades';

/**
 * Auth layout — centered, no chrome.
 *
 * Covers the login and consent routes under (auth)/. The page is the plain Hades background
 * (DESIGN.md: no gradients or patterns) and each page's `AuthShell` places the logo and the card.
 * `min-h-dvh` keeps the page full on a phone whose browser bars come and go.
 */
export default function AuthLayout({ children }: { children: React.ReactNode }) {
  return (
    <Stack asChild align="center">
      <main className="min-h-dvh">{children}</main>
    </Stack>
  );
}
