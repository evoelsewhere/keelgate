/**
 * @tier 3 — budgets-page-scoped. The opening of one tab of the Budgets page: a section heading
 * and one line of what the tab is for. The page title above the tabs is the only `h1`.
 */
import { Heading, Stack, Text } from '@keelgate/hades';

export function TabIntro({ title, description }: { title: string; description: string }) {
  return (
    <Stack gap="tight" maxWidth="prose">
      <Heading variant="section">{title}</Heading>
      <Text size="supporting" color="muted">
        {description}
      </Text>
    </Stack>
  );
}
