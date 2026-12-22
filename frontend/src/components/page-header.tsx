/**
 * @tier 2 — App-level shared layout (no keelgate domain knowledge). Used by: agents, runs,
 * environments, events, skills, chat.
 *
 * The header every dashboard page opens with: the page title, one line of what the page is for, and
 * the page's actions. The actions sit beside the title from `lg` up and wrap under it on narrower
 * screens, so no page header scrolls sideways or squeezes its description into a column.
 *
 * @promote-to-tier-1 if: it is wanted outside the dashboard; Hades already has the non-wrapping
 * `PageSectionHeader`, so the cleaner change is making that one wrap, which needs human approval.
 */
import type { ReactNode } from 'react';
import { Heading, Stack, Text } from '@keelgate/hades';

export interface PageHeaderProps {
  title: string;
  /** What the page is for, in a sentence or two. */
  description?: ReactNode;
  /** Buttons and controls, in the order they should read. They wrap when the row runs out. */
  actions?: ReactNode;
}

export function PageHeader({ title, description, actions }: PageHeaderProps) {
  return (
    <Stack
      direction={{ base: 'vertical', lg: 'horizontal' }}
      justify="between"
      gap="comfortable"
      data-slot="page-header"
    >
      <Stack gap="tight" minWidth="none" maxWidth="prose">
        <Heading variant="title">{title}</Heading>
        {description !== undefined && (
          <Text size="supporting" color="muted">
            {description}
          </Text>
        )}
      </Stack>
      {actions !== undefined && (
        <Stack
          direction="horizontal"
          align="center"
          gap="snug"
          wrap
          data-slot="page-header-actions"
        >
          {actions}
        </Stack>
      )}
    </Stack>
  );
}
