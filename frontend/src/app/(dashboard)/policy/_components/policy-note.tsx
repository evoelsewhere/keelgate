/** @tier 3 — policy-scoped. A quiet explainer under a page header: what this list is and how it differs from its neighbours. */

import type { ReactNode } from 'react';
import { Card, CardContent, Icon, Stack } from '@keelgate/hades';

export function PolicyNote({ children }: { children: ReactNode }) {
  return (
    <Card subtle>
      <CardContent padded compact>
        <Stack direction="horizontal" align="start" gap="cozy" minWidth="none">
          <Icon name="info" size="xs" color="subtle" label="" />
          <Stack grow gap="snug" minWidth="none">
            {children}
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
