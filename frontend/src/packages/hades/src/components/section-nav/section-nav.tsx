'use client';

/** @tier 1 — Zero keelgate domain knowledge. The sections of a dialog or page, open in any order. */

import * as React from 'react';
import { Button } from '../button/button';
import { Icon } from '../icon/icon';
import type { IconName } from '../icon/registry';
import { Stack } from '../layout/stack';
import { NativeSelect } from '../native-select/native-select';
import { Separator } from '../separator/separator';
import { Show } from '../show/show';
import { StatusDot } from '../status-dot/status-dot';
import { Text } from '../typography/typography';

export interface SectionNavSection {
  /** Reported through `onSelect` and matched against `current`. */
  id: string;
  title: string;
  icon: IconName;
  /** `danger` stands apart at the end, for actions that cannot be undone. */
  tone?: 'danger';
  /** The section holds changes that are not saved yet. */
  dirty?: boolean;
  /** The section holds a value that was refused. */
  invalid?: boolean;
}

export interface SectionNavProps {
  /** Accessible name, e.g. "Configuration sections". */
  label: string;
  sections: SectionNavSection[];
  /** Id of the section on screen. */
  current: string;
  onSelect: (id: string) => void;
}

const optionText = (s: SectionNavSection) =>
  s.invalid ? `${s.title} (has an error)` : s.dirty ? `${s.title} (unsaved)` : s.title;

/**
 * SectionNav
 *
 * The list of sections beside their content. Sections are places to go in any order, not steps, so
 * there is no number, check or connector; for ordered steps use `Wizard`. Put it first in a
 * `Stack direction={{ base: 'vertical', lg: 'horizontal' }}`: below lg it has no room beside the
 * content and folds into a select above it.
 */
const SectionNav = React.forwardRef<HTMLDivElement, SectionNavProps>(
  ({ label, sections, current, onSelect }, ref) => {
    const danger = sections.filter((s) => s.tone === 'danger');
    const renderSection = (s: SectionNavSection) => (
      <Button
        key={s.id}
        variant={s.id === current ? 'secondary' : 'ghost'}
        fullWidth
        onClick={() => onSelect(s.id)}
        aria-current={s.id === current ? 'true' : undefined}
      >
        <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
          <Icon name={s.icon} size="xs" label="" />
          <Text as="span" size="supporting" weight="emphasis" truncate>
            {s.title}
          </Text>
          <Stack grow />
          {s.invalid ? (
            <Icon name="triangle-alert" size="xs" color="status-error" label="Has an error" />
          ) : (
            s.dirty && <StatusDot status="degraded" size="sm" aria-label="Unsaved changes" />
          )}
        </Stack>
      </Button>
    );

    return (
      <>
        <Show above="lg">
          <Stack direction="horizontal" height="full" gap="none" shrink={false}>
            <Stack
              ref={ref}
              data-slot="section-nav"
              role="navigation"
              aria-label={label}
              gap="tight"
              padding="snug"
              overflowY="auto"
              className="w-52"
            >
              {sections.filter((s) => s.tone !== 'danger').map(renderSection)}
              {danger.length > 0 && (
                <Stack gap="tight" paddingTop="comfortable">
                  {danger.map(renderSection)}
                </Stack>
              )}
            </Stack>
            <Separator orientation="vertical" />
          </Stack>
        </Show>
        <Show below="lg">
          <Stack paddingBlock="snug" paddingInline="comfortable">
            <NativeSelect
              aria-label={label}
              value={current}
              onChange={(e) => onSelect(e.target.value)}
            >
              {sections.map((s) => (
                <option key={s.id} value={s.id}>
                  {optionText(s)}
                </option>
              ))}
            </NativeSelect>
          </Stack>
          <Separator />
        </Show>
      </>
    );
  },
);

SectionNav.displayName = 'SectionNav';

export { SectionNav };
