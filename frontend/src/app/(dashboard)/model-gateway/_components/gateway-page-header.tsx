/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Heading, Stack, Text } from '@keelgate/hades';

export interface GatewayPageHeaderProps {
  title: string;
  description?: string;
  /** Next to the title, for example an Operational dot or a role badge. */
  badge?: React.ReactNode;
  /** The page's primary actions. Sit to the right from 768 px, under the title below it. */
  actions?: React.ReactNode;
}

/**
 * The one header every Model Gateway page opens with: a title, one line of description and the
 * page's actions. It is a column on phones so the actions never squeeze the title, and a row from
 * the `md` breakpoint.
 */
export function GatewayPageHeader({ title, description, badge, actions }: GatewayPageHeaderProps) {
  return (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      align="start"
      justify="between"
      gap="comfortable"
    >
      <Stack gap="tight" minWidth="none">
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Heading variant="title">{title}</Heading>
          {badge}
        </Stack>
        {description ? (
          <Text size="supporting" color="muted">
            {description}
          </Text>
        ) : null}
      </Stack>
      {actions ? (
        <Stack direction="horizontal" align="center" gap="snug" wrap shrink>
          {actions}
        </Stack>
      ) : null}
    </Stack>
  );
}
