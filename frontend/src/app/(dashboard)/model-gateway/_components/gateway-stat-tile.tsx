/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Card, CardContent, SectionLabel, Heading, Icon, Stack } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';

export interface GatewayStatTileProps {
  icon: IconName;
  label: string;
  /** The one figure the tile is about. */
  value: string;
  /** What qualifies it: a comparison, a split or a caveat. */
  children?: React.ReactNode;
}

/** A figure with its label and one supporting line. No ring, bar or fill. */
export function GatewayStatTile({ icon, label, value, children }: GatewayStatTileProps) {
  return (
    <Card column>
      <CardContent padded grow>
        <Stack gap="cozy">
          <Stack direction="horizontal" align="center" justify="between" gap="snug">
            <SectionLabel>{label}</SectionLabel>
            <Icon name={icon} size="xs" color="subtle" />
          </Stack>
          <Heading variant="metric">{value}</Heading>
          {children}
        </Stack>
      </CardContent>
    </Card>
  );
}
