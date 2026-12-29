'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page where there is no skill to show:
 * none at this address, or a read that failed.
 */

import Link from 'next/link';
import { Button, EmptyState } from '@keelgate/hades';
import { LoadErrorAlert } from '../../../../_components/load-error-alert';

export function SkillLoadState({
  status,
  message,
  library,
}: {
  status: number;
  message: string;
  /** The library with the filters that led here. */
  library: string;
}) {
  if (status !== 404) return <LoadErrorAlert error={{ status, message }} />;
  return (
    <EmptyState
      page
      icon="box"
      title="Skill not found"
      description="No skill in this source matches this address."
      action={
        <Button asChild variant="outline">
          <Link href={library}>Back to the library</Link>
        </Button>
      }
    />
  );
}
