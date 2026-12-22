/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Stack, Text } from '@keelgate/hades';

/** A titled group of rows in a detail modal. Groups are told apart by space, not by rules. */
export function DetailSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <Stack gap="tight" paddingBlock="cozy" paddingInline="comfortable">
      <Stack paddingBottom="tight">
        <Text size="caption" weight="strong" transform="uppercase" color="subtle">
          {title}
        </Text>
      </Stack>
      {children}
    </Stack>
  );
}

/** A label and its value. The value drops under the label when the row is too narrow for both. */
export function DetailRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="snug"
      wrap
      paddingBlock="tight"
    >
      <Text size="caption" color="muted">
        {label}
      </Text>
      {children}
    </Stack>
  );
}
