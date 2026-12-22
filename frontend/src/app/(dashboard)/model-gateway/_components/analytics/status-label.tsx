/**
 * @tier 3 — model-gateway-scoped. A status as a small dot followed by plain text, the only place
 * DESIGN.md allows status colour. Use it where a `Badge` status variant would tint a whole chip.
 * @promote-to-tier-2 if: a second feature area needs it (`StatusBadge` is the tinted equivalent).
 */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { StatusDotProps } from '@keelgate/hades';

export interface StatusLabelProps {
  status: NonNullable<StatusDotProps['status']>;
  children: React.ReactNode;
  /** Render the text in the mono face, for a figure such as a rate. */
  mono?: boolean;
}

export function StatusLabel({ status, children, mono = false }: StatusLabelProps) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <StatusDot status={status} size="sm" aria-hidden />
      <Text as="span" size="caption" color="muted" mono={mono} tabular={mono} truncate>
        {children}
      </Text>
    </Stack>
  );
}
