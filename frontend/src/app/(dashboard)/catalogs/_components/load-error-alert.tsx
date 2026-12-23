'use client';

/** @tier 3 — skills-scoped. A failed load with its reason and a retry, on the overview and the skill page. */

import { useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { Alert, Button, Icon, Stack, Text } from '@keelgate/hades';
import type { SkillsOverview, SkillsLoadError } from '../_types';
import { marketplaceLabel } from '../_types';

interface LoadErrorAlertProps {
  error: SkillsLoadError;
  /** The heading, where "This marketplace is unavailable." is not it. */
  title?: string;
  /** Defaults to re-rendering the page on the server. */
  onRetry?: () => void;
  /** A retry from `onRetry` is in flight. */
  retrying?: boolean;
}

export function LoadErrorAlert({ error, title, onRetry, retrying }: LoadErrorAlertProps) {
  const router = useRouter();
  const [pending, startRetry] = useTransition();

  return (
    <Alert variant="error">
      <Icon name="triangle-alert" color="status-error" />
      <Stack grow>
        {/* The icon says it is an error; the words read as words. */}
        {(title !== undefined || error.status === 502) && (
          <Text size="caption" weight="heavy" color="foreground">
            {title ?? 'This marketplace is unavailable.'}
          </Text>
        )}
        <Text size="caption" color="foreground">
          {error.message}
        </Text>
      </Stack>
      <Button
        variant="outline"
        size="xs"
        disabled={pending || retrying}
        onClick={onRetry ?? (() => startRetry(() => router.refresh()))}
      >
        {pending || retrying ? 'Trying again…' : 'Try again'}
      </Button>
    </Alert>
  );
}

/** A reason that says no more than the heading does. */
const SAYS_NOTHING =
  /^(this marketplace )?(could not be loaded|is unavailable|unavailable)\.?( try again later\.?)?$/i;

const MISSING = 'Its skills are missing from this list.';

/** The reason, when it says something, before what it means for the list. */
const whatIsMissing = (reason: string) =>
  SAYS_NOTHING.test(reason.trim()) ? MISSING : `${reason.trim().replace(/\.?$/, '.')} ${MISSING}`;

/** An all-Marketplaces page leaves out a Marketplace it could not read, and says so here. */
export function MarketplaceFailures({
  failures,
  marketplaces,
  retry,
}: Pick<SkillsOverview, 'failures' | 'marketplaces'> & { retry: () => void }) {
  const repository = (slug: string) => {
    const found = marketplaces.find((m) => m.slug === slug);
    return found && marketplaceLabel(found);
  };

  return failures.map((failure) => (
    <LoadErrorAlert
      key={failure.marketplace}
      title={`${repository(failure.marketplace) ?? failure.marketplace} did not load`}
      error={{ status: 502, message: whatIsMissing(failure.message) }}
      onRetry={retry}
    />
  ));
}
