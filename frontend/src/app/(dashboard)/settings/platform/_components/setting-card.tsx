'use client';

/** @tier 3 — settings-scoped. The frame of one setting: what it is, where its value comes from. */

import type { ReactNode } from 'react';
import { Alert, Badge, Card, CardContent, Heading, Stack, Text } from '@keelgate/hades';
import { LocalTime } from '@keelgate/components/local-time';
import { fmtDateTime } from '@keelgate/utils/format';
import type { PlatformSetting } from '../_types';

export interface SettingCardProps {
  title: string;
  description: string;
  setting: PlatformSetting;
  /** The default in words. */
  defaultText: string;
  error: string | null;
  saved: boolean;
  /** The buttons; none for a value that cannot be changed here. */
  actions?: ReactNode;
  children: ReactNode;
}

const SOURCE_WORDS = {
  default: 'Default',
  console: 'Saved here',
  file: 'Set in a file',
} as const;

function Changed({ setting }: { setting: PlatformSetting }) {
  // Of a value a file sets, the history is that of a value nobody sees.
  if (!setting.updated_at || setting.source === 'file') return null;
  return (
    <Text as="span" size="caption" color="muted">
      {'Last changed '}
      <LocalTime at={setting.updated_at} format={fmtDateTime} />
      {setting.updated_by && ` by ${setting.updated_by_name ?? setting.updated_by}`}
    </Text>
  );
}

export function SettingCard({
  title,
  description,
  setting,
  defaultText,
  error,
  saved,
  actions,
  children,
}: SettingCardProps) {
  return (
    <Card column role="region" aria-label={title}>
      <CardContent padded>
        <Stack gap="comfortable">
          <Stack gap="tight">
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Heading variant="subsection">{title}</Heading>
              <Badge variant="secondary">{SOURCE_WORDS[setting.source]}</Badge>
            </Stack>
            <Text size="supporting" color="muted">
              {description}
            </Text>
            <Stack direction="horizontal" gap="comfortable" wrap>
              <Text as="span" size="caption" color="muted">
                {`Default: ${defaultText}`}
              </Text>
              <Changed setting={setting} />
            </Stack>
          </Stack>
          {setting.source === 'file' && (
            <Text size="supporting">
              This value is set in a configuration file of the install and cannot be changed here.
            </Text>
          )}
          {children}
          {error && <Alert variant="error">{error}</Alert>}
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            {actions}
            <Text as="span" size="caption" color="muted" role="status">
              {saved ? 'Saved.' : ''}
            </Text>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
