// Suspense fallback for the API keys page: the header, then the table, or rows on a narrow screen.

import { ListPageSkeleton } from '../_components/list-page-skeleton';

export default function KeysLoading() {
  return <ListPageSkeleton action columns={6} rows={6} />;
}
