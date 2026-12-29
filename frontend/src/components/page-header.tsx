'use client';

/**
 * @tier 2 — App-level shared layout (no keelgate domain knowledge). Used by: agents, runs,
 * environments, events, skills, chat, integrations, model-gateway, policy.
 *
 * The header every dashboard page opens with, for a list page and for one record's page: the page
 * title, one sentence on what the page is for, the record's mark, status and identity facts, an
 * optional "About" popover for a longer explanation, and the actions. The actions sit beside the
 * title from `lg` up and form their own row under the text below it; on a phone the primary action
 * comes first and takes the space that is left.
 *
 * @promote-to-tier-1 if: it is wanted outside the dashboard; Hades already has the non-wrapping
 * `PageSectionHeader`, so the cleaner change is making that one wrap, which needs approval.
 */
import type { ReactNode } from 'react';
import {
  Button,
  CopyButton,
  Heading,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Stack,
  Text,
  type IconName,
} from '@keelgate/hades';
import { useIsWide, useMediaQuery } from './use-media-query';

/** One identifying fact of the record a detail page is about. */
export interface PageFact {
  /** Names the value for assistive technology and in its tooltip; it is not drawn. */
  label: string;
  value: ReactNode;
  icon?: IconName;
  mono?: boolean;
  /** When set, the fact ends in a button that copies this text. */
  copy?: string;
}

export interface PageHeaderProps {
  title: string;
  /** What the page is for, in one sentence. */
  description?: ReactNode;
  /** A longer explanation, opened from an "About" button beside the title. */
  about?: ReactNode;
  /** An avatar or mark, 40 px, left of the title. */
  leading?: ReactNode;
  /** A status badge, after the title. */
  status?: ReactNode;
  facts?: PageFact[];
  /** The one action with the accent fill. */
  primaryAction?: ReactNode;
  /** Secondary buttons and controls, in the order they should read. They wrap when the row runs out. */
  actions?: ReactNode;
}

/**
 * The room to add around the "About" button and the title so that the button sits level with the
 * title's first line, however many lines the title takes. The line is the `title` heading's (30 px,
 * 37.5 px from `md`); the button is 28 px, 40 px under a finger.
 */
function useTitleLineOffsets(wide: boolean) {
  const touch = useMediaQuery('(pointer: coarse)');
  const spare = (wide ? 37.5 : 30) - (touch ? 40 : 28);
  return { button: Math.max(0, spare / 2), title: Math.max(0, -spare / 2) };
}

function About({ title, children }: { title: string; children: ReactNode }) {
  const label = `About ${title}`;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={label}>
          <Icon name="info" size="sm" color="subtle" />
        </Button>
      </PopoverTrigger>
      {/* The panel takes focus on opening; the browser's outline around a whole panel is noise. */}
      <PopoverContent wide aria-label={label} style={{ outline: 'none' }}>
        <Stack padding="cozy">
          {typeof children === 'string' ? <Text size="supporting">{children}</Text> : children}
        </Stack>
      </PopoverContent>
    </Popover>
  );
}

function Facts({ facts }: { facts: PageFact[] }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="comfortable"
      wrap
      // Facts that take a second line stay close to the first.
      style={{ rowGap: 4 }}
      data-slot="page-header-facts"
    >
      {facts.map((fact) => (
        <Stack
          key={fact.label}
          direction="horizontal"
          align="center"
          gap="tight"
          minWidth="none"
          role="group"
          aria-label={fact.label}
          title={fact.label}
        >
          {fact.icon !== undefined && <Icon name={fact.icon} size="xs" color="subtle" />}
          <Text
            as="span"
            size="caption"
            color="muted"
            mono={fact.mono ?? false}
            style={{ overflowWrap: 'anywhere', lineHeight: 1.4 }}
          >
            {fact.value}
          </Text>
          {fact.copy !== undefined && <CopyButton value={fact.copy} label={`Copy ${fact.label}`} />}
        </Stack>
      ))}
    </Stack>
  );
}

export function PageHeader({
  title,
  description,
  about,
  leading,
  status,
  facts,
  primaryAction,
  actions,
}: PageHeaderProps) {
  // The order is set here, not with CSS, so that the tab order follows what is on screen.
  const wide = useIsWide();
  const offsets = useTitleLineOffsets(wide);
  const primary =
    primaryAction === undefined || wide ? (
      primaryAction
    ) : (
      <Stack grow minWidth="none" data-slot="page-header-primary">
        {primaryAction}
      </Stack>
    );

  return (
    <Stack
      direction={{ base: 'vertical', lg: 'horizontal' }}
      justify="between"
      gap="comfortable"
      data-slot="page-header"
    >
      <Stack direction="horizontal" align="start" gap="cozy" grow minWidth="none">
        {leading}
        <Stack gap="tight" grow minWidth="none">
          {/* A long slug has no spaces to break at; `overflow-wrap` is inherited by the title. The
              button stays beside the title however many lines it takes; the status wraps under. */}
          <Stack
            direction="horizontal"
            align="center"
            gap="snug"
            wrap
            style={{ overflowWrap: 'anywhere' }}
          >
            <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
              <Stack
                minWidth="none"
                style={{ paddingBlock: about === undefined ? 0 : offsets.title }}
              >
                <Heading variant="title">{title}</Heading>
              </Stack>
              {about !== undefined && (
                <Stack style={{ paddingTop: offsets.button }}>
                  <About title={title}>{about}</About>
                </Stack>
              )}
            </Stack>
            {status}
          </Stack>
          {description !== undefined && (
            <Stack maxWidth="prose">
              <Text size="supporting" color="muted">
                {description}
              </Text>
            </Stack>
          )}
          {facts !== undefined && facts.length > 0 && <Facts facts={facts} />}
        </Stack>
      </Stack>
      {(actions !== undefined || primaryAction !== undefined) && (
        <Stack
          direction="horizontal"
          align="center"
          gap="snug"
          wrap
          data-slot="page-header-actions"
        >
          {wide ? actions : primary}
          {wide ? primary : actions}
        </Stack>
      )}
    </Stack>
  );
}
