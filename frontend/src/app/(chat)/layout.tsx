import { Stack } from '@keelgate/hades';
import { PermissionsProvider } from '@keelgate/app/(dashboard)/_components/permissions-provider';

/**
 * The chat page and the run page fill the viewport. The session supplies the viewer's name and
 * scopes. The height is the dynamic viewport's, so the bottom of the page stays in view on a
 * phone whose browser bars come and go, and the page's own panes scroll, not the page.
 */
export default function ChatLayout({ children }: { children: React.ReactNode }) {
  return (
    <PermissionsProvider>
      <Stack
        overflow="hidden"
        minWidth="none"
        style={{ height: '100dvh', background: 'var(--color-background)' }}
      >
        {children}
      </Stack>
    </PermissionsProvider>
  );
}
