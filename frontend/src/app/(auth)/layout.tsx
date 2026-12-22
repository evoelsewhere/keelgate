import 'server-only';

import { Stack } from '@keelgate/hades';

/**
 * Auth layout — centered, no chrome.
 *
 * Covers the login, callback, and error routes under (auth)/.
 * Vertically and horizontally centres its children against the full viewport; the page is the
 * plain Hades background (DESIGN.md: no gradients or patterns). The root layout already supplies
 * <body> and global providers, so this layout only adds the centering wrapper. `min-h-dvh` keeps
 * the card centred on a phone whose browser bars come and go, and the padding keeps it off the
 * edge at 360 px.
 */
export default function AuthLayout({ children }: { children: React.ReactNode }) {
  return (
    <Stack asChild align="center" justify="center" padding="comfortable">
      <main className="min-h-dvh">{children}</main>
    </Stack>
  );
}
