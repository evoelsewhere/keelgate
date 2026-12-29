/** @tier 3 — profile-scoped. One part of the profile, and what it shows when it did not load. */
import { Card, CardContent, Stack, Text } from '@keelgate/hades';

export function SectionTitle({ children }: { children: React.ReactNode }) {
  return (
    <Text as="span" size="body" weight="strong" role="heading" aria-level={2}>
      {children}
    </Text>
  );
}

/** A part of the profile: its heading and space around it, no box (DESIGN.md, the shell). */
export function Section({
  title,
  description,
  action,
  children,
}: {
  title: string;
  description?: string;
  /** A link or button beside the heading. */
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <Card plain>
      <CardContent padded>
        <Stack gap="cozy" minWidth="none">
          <Stack gap="tight">
            <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
              <SectionTitle>{title}</SectionTitle>
              {action}
            </Stack>
            {description !== undefined && (
              <Text size="supporting" color="muted">
                {description}
              </Text>
            )}
          </Stack>
          {children}
        </Stack>
      </CardContent>
    </Card>
  );
}

/** A section's part did not load: one line, and the way to read it again. */
export function Unavailable({ children }: { children: React.ReactNode }) {
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap role="alert">
      {children}
    </Stack>
  );
}
