/** @tier 3 — dashboard-shell-scoped. Promote to src/components/ if a second feature needs this. */
import { Stack } from '@keelgate/hades';

/** The widest a page grows (DESIGN.md `--ds-page-width`); on a wider screen it is centred. */
const PAGE_WIDTH = 1400;

/**
 * The one content gutter for every dashboard page: 16 px on every side (DESIGN.md `main`), fluid up
 * to the page width and centred beyond it. Pages and feature layouts set no outer padding or width
 * of their own.
 */
export function PageGutter({ children }: { children: React.ReactNode }) {
  return (
    <Stack padding="comfortable">
      <Stack minWidth="none" style={{ width: '100%', maxWidth: PAGE_WIDTH, marginInline: 'auto' }}>
        {children}
      </Stack>
    </Stack>
  );
}
