import { Card, CardContent, CardHeader, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the skill page: the header, the description, SKILL.md and the column of cards. */
export default function SkillLoading() {
  const card = (rows: number) => (
    <Card key={rows} column>
      <CardHeader>
        <Skeleton shape="line" width="third" size="sm" />
      </CardHeader>
      <CardContent padded>
        <Stack gap="snug">
          {Array.from({ length: rows }, (_, i) => (
            <Skeleton key={i} shape="line" width="three-quarters" size="sm" />
          ))}
        </Stack>
      </CardContent>
    </Card>
  );

  return (
    <Stack gap="comfortable" role="status" aria-label="Loading the skill">
      <Stack gap="snug">
        <Skeleton shape="line" width="third" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Stack gap="tight">
        <Skeleton shape="line" width="two-thirds" size="sm" />
        <Skeleton shape="line" width="half" size="sm" />
      </Stack>
      <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="comfortable">
        <Stack grow minWidth="none">
          {card(8)}
        </Stack>
        <Stack
          gap="comfortable"
          minWidth={{ base: 'none', xl: 'detail-panel' }}
          maxWidth={{ base: 'full', xl: 'detail-panel' }}
        >
          {[2, 3].map(card)}
        </Stack>
      </Stack>
    </Stack>
  );
}
