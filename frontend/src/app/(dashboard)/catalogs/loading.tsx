import { Skeleton, Stack } from '@keelgate/hades';
import { LibrarySkeleton } from './_components/library-skeleton';

/** Stands in for the library while the server loads its first page. */
export default function CatalogsLoading() {
  return (
    <Stack gap="comfortable">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Skeleton shape="block" width="full" size="md" />
      <LibrarySkeleton />
    </Stack>
  );
}
