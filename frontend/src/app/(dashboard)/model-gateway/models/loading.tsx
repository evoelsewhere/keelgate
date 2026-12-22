// Suspense fallback for the models page: the header, then the table (or cards below 768 px).

import { ListPageSkeleton } from '../_components/list-page-skeleton';

export default function ModelsLoading() {
  return <ListPageSkeleton columns={6} rows={10} />;
}
