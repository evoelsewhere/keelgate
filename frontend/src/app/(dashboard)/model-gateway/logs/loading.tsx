// Suspense fallback for the logs page: the header, then the table (or cards below 768 px). Also the
// Suspense boundary the client-side useSearchParams() call inside LogsTab requires.

import { ListPageSkeleton } from '../_components/list-page-skeleton';

export default function LogsLoading() {
  return <ListPageSkeleton columns={7} rows={8} />;
}
