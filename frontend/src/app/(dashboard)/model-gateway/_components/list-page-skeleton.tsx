/**
 * @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this.
 *
 * The loading state of a Model Gateway list page: header, optional stat tiles and tabs, a toolbar,
 * then a table from 768 px up and a stack of cards below it. It mirrors `GatewayPageHeader`,
 * `NarrowRecordList` and the page tables so nothing moves when the data arrives. A server
 * component: the breakpoint switch is CSS (`Show`), so it renders the right layout on first paint.
 */
import {
  Card,
  CardContent,
  Grid,
  Show,
  Skeleton,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRoot,
  TableRow,
} from '@keelgate/hades';

export interface ListPageSkeletonProps {
  /** Stat tiles under the header, as the catalog has. */
  stats?: 3 | 4 | 5 | 6;
  /** A tab strip above the list. */
  tabs?: boolean;
  /** A primary action sits in the header. */
  action?: boolean;
  /** Table columns, excluding the trailing actions column. */
  columns?: number;
  rows?: number;
}

function Header({ action }: { action: boolean }) {
  return (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      align="start"
      justify="between"
      gap="comfortable"
    >
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      {action ? <Skeleton shape="block" width="quarter" size="md" /> : null}
    </Stack>
  );
}

function Toolbar() {
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
      <Skeleton shape="block" width="half" size="md" />
      <Skeleton shape="block" width="third" size="md" />
    </Stack>
  );
}

function TableSkeleton({ columns, rows }: { columns: number; rows: number }) {
  return (
    <Card column>
      <CardContent flush>
        <TableRoot>
          <Table>
            <TableHeader>
              <TableRow>
                {Array.from({ length: columns }).map((_, i) => (
                  <TableHead key={i}>
                    <Skeleton shape="line" width="half" size="xs" />
                  </TableHead>
                ))}
                <TableHead srOnly>Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {Array.from({ length: rows }).map((_, r) => (
                <TableRow key={r}>
                  {Array.from({ length: columns }).map((_, c) => (
                    <TableCell key={c}>
                      <Stack gap="tight">
                        <Skeleton
                          shape="line"
                          width={c === 0 ? 'three-quarters' : 'half'}
                          size="sm"
                        />
                        {c === 0 ? <Skeleton shape="line" width="third" size="xs" /> : null}
                      </Stack>
                    </TableCell>
                  ))}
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
  );
}

function CardsSkeleton({ rows }: { rows: number }) {
  return (
    <Stack gap="snug">
      {Array.from({ length: rows }).map((_, i) => (
        <Card key={i}>
          <CardContent padded>
            <Stack gap="cozy">
              <Stack direction="horizontal" align="center" justify="between" gap="snug">
                <Skeleton shape="line" width="half" size="sm" />
                <Skeleton shape="line" width="quarter" size="xs" />
              </Stack>
              <Skeleton shape="line" width="third" size="xs" />
              <Stack direction="horizontal" gap="comfortable">
                <Skeleton shape="line" width="third" size="sm" />
                <Skeleton shape="line" width="third" size="sm" />
              </Stack>
            </Stack>
          </CardContent>
        </Card>
      ))}
    </Stack>
  );
}

export function ListPageSkeleton({
  stats,
  tabs = false,
  action = false,
  columns = 5,
  rows = 8,
}: ListPageSkeletonProps) {
  return (
    <Stack gap="comfortable">
      <Header action={action} />
      {stats ? (
        <Grid cols={{ base: 2, lg: stats }} gap="snug">
          {Array.from({ length: stats }).map((_, i) => (
            <Card key={i} column>
              <CardContent padded>
                <Stack gap="snug">
                  <Skeleton shape="line" width="half" size="xs" />
                  <Skeleton shape="line" width="quarter" size="lg" />
                </Stack>
              </CardContent>
            </Card>
          ))}
        </Grid>
      ) : null}
      {tabs ? <Skeleton shape="block" width="half" size="md" /> : null}
      <Toolbar />
      <Show above="md">
        <TableSkeleton columns={columns} rows={rows} />
      </Show>
      <Show below="md">
        <CardsSkeleton rows={Math.min(rows, 6)} />
      </Show>
    </Stack>
  );
}
