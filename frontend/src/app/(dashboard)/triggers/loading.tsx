import {
  Card,
  CardContent,
  Grid,
  Show,
  Skeleton,
  Stack,
  TableRoot,
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from '@keelgate/hades';

/**
 * The Triggers page loads sources, triggers, deliveries and agent types in one
 * server pass, so the skeleton stands in for the whole surface: the header, the
 * KPI strip, and the trigger list beneath it, as a table from 768px up and as
 * cards below, the way the page itself lays out.
 */
export default function TriggersLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading triggers" aria-busy="true">
      <Stack direction={{ base: 'vertical', md: 'horizontal' }} justify="between" gap="comfortable">
        <Stack gap="tight">
          <Skeleton shape="line" width="half" size="lg" />
          <Skeleton shape="line" width="three-quarters" size="xs" />
        </Stack>
        <Skeleton shape="block" width="quarter" size="sm" />
      </Stack>

      {/* The KPI strip. */}
      <Grid cols={{ base: 2, md: 3, xl: 5 }} gap={{ base: 'snug', md: 'comfortable' }}>
        {Array.from({ length: 5 }).map((_, i) => (
          <Card key={i} inset border="subtle">
            <CardContent padded compact>
              <Stack gap="tight">
                <Skeleton shape="line" width="half" size="xs" />
                <Skeleton shape="line" width="quarter" size="lg" />
              </Stack>
            </CardContent>
          </Card>
        ))}
      </Grid>

      <Show above="md">
        <Card column>
          <CardContent flush>
            <TableRoot>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>
                      <Skeleton shape="line" width="half" size="xs" />
                    </TableHead>
                    <TableHead>
                      <Skeleton shape="line" width="half" size="xs" />
                    </TableHead>
                    <TableHead>
                      <Skeleton shape="line" width="half" size="xs" />
                    </TableHead>
                    <TableHead>
                      <Skeleton shape="line" width="half" size="xs" />
                    </TableHead>
                    <TableHead srOnly>Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {Array.from({ length: 8 }).map((_, i) => (
                    <TableRow key={i}>
                      <TableCell>
                        <Skeleton shape="line" width="three-quarters" size="sm" />
                      </TableCell>
                      <TableCell>
                        <Skeleton shape="line" width="half" size="sm" />
                      </TableCell>
                      <TableCell>
                        <Skeleton shape="line" width="full" size="sm" />
                      </TableCell>
                      <TableCell>
                        <Skeleton shape="line" width="half" size="sm" />
                      </TableCell>
                      <TableCell>
                        <Skeleton shape="circle" size="xs" />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableRoot>
          </CardContent>
        </Card>
      </Show>

      <Show below="md">
        <Stack gap="snug">
          {Array.from({ length: 4 }).map((_, i) => (
            <Card key={i}>
              <Stack padding="comfortable" gap="snug">
                <Skeleton shape="line" width="three-quarters" size="sm" />
                <Skeleton shape="line" width="half" size="xs" />
                <Skeleton shape="block" width="full" size="sm" />
              </Stack>
            </Card>
          ))}
        </Stack>
      </Show>
    </Stack>
  );
}
