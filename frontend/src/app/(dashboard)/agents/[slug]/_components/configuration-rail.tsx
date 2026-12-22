'use client';

/**
 * @tier 3 — agents/[slug]-scoped. The sections of the Configure dialog: places to go in any order,
 * not steps, so there is no number, check or connector. The one marked `danger` stands apart at
 * the end.
 */

import { Button, Icon, NativeSelect, Separator, Show, Stack, Text } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';

export interface ConfigurationSection {
  id: string;
  title: string;
  icon: IconName;
  /** `danger` stands apart, for the actions that cannot be undone. */
  tone?: 'danger';
}

export const CONFIG_SECTIONS: ConfigurationSection[] = [
  { id: 'identity', title: 'Identity', icon: 'user' },
  { id: 'behaviour', title: 'Behaviour', icon: 'bot' },
  { id: 'skills', title: 'Skills', icon: 'library' },
  { id: 'tools', title: 'Tools & access', icon: 'wrench' },
  { id: 'network', title: 'Network access', icon: 'network' },
  { id: 'guardrails', title: 'Guardrails', icon: 'shield' },
  { id: 'danger', title: 'Delete agent', icon: 'trash', tone: 'danger' },
];

interface ConfigurationRailProps {
  sections: ConfigurationSection[];
  current: string;
  onSelect: (id: string) => void;
  /** The section holding a refused value. */
  invalid?: string | null;
}

export function ConfigurationRail({
  sections,
  current,
  onSelect,
  invalid,
}: ConfigurationRailProps) {
  const renderSection = (s: ConfigurationSection) => (
    <Button
      key={s.id}
      variant={s.id === current ? 'secondary' : 'ghost'}
      fullWidth
      onClick={() => onSelect(s.id)}
      {...(s.id === current && { 'aria-current': true })}
    >
      <Stack direction="horizontal" align="center" gap="snug" grow>
        <Icon name={s.icon} size="xs" />
        <Text as="span" size="supporting" weight="emphasis">
          {s.title}
        </Text>
        {s.id === invalid && (
          <>
            <Stack grow />
            <Icon name="triangle-alert" size="xs" color="status-error" label="Has an error" />
          </>
        )}
      </Stack>
    </Button>
  );

  return (
    <>
      <Show above="lg">
        <Stack direction="horizontal" height="full" gap="none" shrink={false}>
          <Stack
            role="navigation"
            aria-label="Configuration sections"
            data-slot="configuration-rail"
            gap="tight"
            padding="snug"
            overflowY="auto"
            style={{ width: '13rem' }}
          >
            {sections.filter((s) => s.tone !== 'danger').map(renderSection)}
            <Stack paddingTop="comfortable">
              {sections.filter((s) => s.tone === 'danger').map(renderSection)}
            </Stack>
          </Stack>
          <Separator orientation="vertical" />
        </Stack>
      </Show>
      {/* Below lg the list has no room beside the content, so it folds into a select. */}
      <Show below="lg">
        <Stack paddingBlock="snug" paddingInline="comfortable">
          <NativeSelect
            aria-label="Configuration section"
            value={current}
            onChange={(e) => onSelect(e.target.value)}
          >
            {sections.map((s) => (
              <option key={s.id} value={s.id}>
                {s.id === invalid ? `${s.title} (has an error)` : s.title}
              </option>
            ))}
          </NativeSelect>
        </Stack>
        <Separator />
      </Show>
    </>
  );
}
