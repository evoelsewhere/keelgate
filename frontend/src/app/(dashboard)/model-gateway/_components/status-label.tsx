/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { StatusDotProps } from '@keelgate/hades';

export interface StatusLabelProps {
  status: NonNullable<StatusDotProps['status']>;
  children: string;
  size?: 'caption' | 'supporting';
  /** The label in the muted colour, for a state that is not the one to look at. */
  muted?: boolean;
}

/**
 * A state as a small dot and its name. The colour lives only in the dot, so a row of them reads in
 * greyscale too, and the name is always there for anyone who cannot tell the colours apart.
 */
export function StatusLabel({
  status,
  children,
  size = 'supporting',
  muted = false,
}: StatusLabelProps) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <StatusDot status={status} size="sm" aria-hidden />
      <Text as="span" size={size} color={muted ? 'muted' : 'foreground'} truncate>
        {children}
      </Text>
    </Stack>
  );
}
