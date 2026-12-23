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
  overview,
}: {
  status: number;
  message: string;
  /** The catalog this page was opened from. */
  overview: string;
}) {
  if (status !== 404) return <LoadErrorAlert error={{ status, message }} />;
  return (
    <EmptyState
      icon="box"
      title="Skill not found"
      description="No skill in this marketplace matches this address."
      action={
        <Button asChild variant="outline">
          <Link href={overview}>Back to skills</Link>
        </Button>
      }
    />
  );
}
