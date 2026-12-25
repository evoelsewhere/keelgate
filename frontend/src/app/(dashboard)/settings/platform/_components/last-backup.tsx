'use client';

/** @tier 3 — settings-scoped. When the last backup of the install was made, and a warning when that is long ago. */

import { Alert, Code, Text } from '@keelgate/hades';
import { LocalTime, TimeAgo, useNow } from '@keelgate/components/local-time';
import { fmtDateTime } from '@keelgate/utils/format';
import type { PlatformSettingsView } from '../_types';

const OLD_AFTER_MS = 2 * 24 * 60 * 60 * 1000;

/** Nothing for an install that makes no backups. */
export function LastBackup({ backup }: { backup: PlatformSettingsView['last_backup'] }) {
  const now = useNow();
  if (!backup) return null;
  if (!backup.at) {
    return (
      <Alert variant="warning">
        It cannot be read when the last backup was made. Look at the backups on the host.
      </Alert>
    );
  }
  const when = (
    <>
      <TimeAgo at={backup.at} />
      {' ('}
      <LocalTime at={backup.at} format={fmtDateTime} />
      {')'}
    </>
  );
  if (now - new Date(backup.at).getTime() > OLD_AFTER_MS) {
    return (
      <Alert variant="warning">
        {/* The alert lays its children out side by side, so the sentence is one of them. */}
        <Text as="span">
          The last backup is more than 2 days old: {when}. See on the host why{' '}
          <Code>make backup</Code> no longer runs.
        </Text>
      </Alert>
    );
  }
  return (
    <Text size="supporting" color="muted">
      Last backup: {when}
    </Text>
  );
}
