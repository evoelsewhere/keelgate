// GitHub returns here after it made the App, with `code` and `state` in the query.

import { Suspense } from 'react';
import { GithubCreated } from '../../_components/github-created';

export default function GithubCreatedRoute() {
  return (
    // useSearchParams needs a boundary; the page reads them in the browser.
    <Suspense fallback={null}>
      <GithubCreated />
    </Suspense>
  );
}
