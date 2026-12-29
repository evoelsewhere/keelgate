'use client';

/**
 * @tier 3 — settings-scoped. The frame of one setting: what it is and where its value comes from on
 * one side, the control on the other. A hairline sets it apart, so that no box stands in a box.
 */

import type { ReactNode } from 'react';
import { Alert, Badge, Heading, Stack, Text } from '@keelgate/hades';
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

/** One setting of the page, under a hairline. */
export function SettingRegion({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack
      gap="relaxed"
      minWidth="none"
      paddingBlock="loose"
      role="region"
      aria-label={title}
      style={{ borderTop: '1px solid var(--color-border-subtle)' }}
    >
      {children}
    </Stack>
  );
}

/**
 * Two halves side by side, and one below the other where a half would be narrower than 310 px. More
 * than a third for each keeps a third column away.
 */
export const HALVES = {
  display: 'grid',
  gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, max(310px, 34%)), 1fr))',
  columnGap: 40,
  rowGap: 20,
  alignItems: 'start',
} as const;

export type SettingHeadProps = Pick<
  SettingCardProps,
  'title' | 'description' | 'setting' | 'defaultText'
>;

/** What the setting is, its default, and who changed it last. */
export function SettingHead({ title, description, setting, defaultText }: SettingHeadProps) {
  return (
    <Stack gap="snug" minWidth="none" maxWidth="prose">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Heading variant="subsection" level={2}>
          {title}
        </Heading>
        <Badge variant="secondary">{SOURCE_WORDS[setting.source]}</Badge>
      </Stack>
      <Text size="supporting" color="muted">
        {description}
      </Text>
      <Stack direction="horizontal" gap="none" wrap style={{ columnGap: 16, rowGap: 8 }}>
        <Text as="span" size="caption" color="muted">
          {`Default: ${defaultText}`}
        </Text>
        <Changed setting={setting} />
      </Stack>
    </Stack>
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
    <SettingRegion title={title}>
      <Stack style={HALVES}>
        <SettingHead
          title={title}
          description={description}
          setting={setting}
          defaultText={defaultText}
        />
        <Stack gap="comfortable" minWidth="none">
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
      </Stack>
    </SettingRegion>
  );
}
