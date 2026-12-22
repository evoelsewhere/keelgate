// loading.tsx — Suspense fallback for the model catalog page.
//
// Mirrors the CatalogTab layout (header, tab strip, table or cards) so there is no layout shift
// when data arrives.

import { ListPageSkeleton } from '../_components/list-page-skeleton';

export default function CatalogLoading() {
  return <ListPageSkeleton tabs action columns={5} rows={8} />;
}
