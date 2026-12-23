/** @tier 3 — environments-scoped. A few words on why an image cannot start a sandbox. */

import { forwardRef } from 'react';
import { Stack, StatusDot, Text } from '@keelgate/hades';
import { imageWarning } from '../_lib/environment-words';

export const ImageWarning = forwardRef<HTMLDivElement, { problem: string }>(function ImageWarning(
  { problem, ...props },
  ref,
) {
  return (
    <Stack ref={ref} direction="horizontal" align="center" gap="tight" title={problem} {...props}>
      <StatusDot status="error" size="sm" />
      <Text as="span" size="caption" color="muted">
        {imageWarning(problem)}
      </Text>
    </Stack>
  );
});
