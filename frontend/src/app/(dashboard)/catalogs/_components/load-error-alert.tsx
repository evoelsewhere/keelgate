'use client';

/** @tier 3 — skills-scoped. A failed load with its reason and a retry, on the overview and the skill page. */

import { useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { Alert, Button, Icon, Stack, Text } from '@keelgate/hades';
import type { Marketplace, SkillsPage } from '@keelgate/shared/api';
import { marketplaceLabel, type LibraryFailure, type SkillsLoadError } from '../_types';
import { sourceNamed, type NamedSource } from '../_utils/source-names';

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

/** The bundle wizard's picker leaves out a Marketplace it could not read, and says so here. */
export function MarketplaceFailures({
  failures,
  marketplaces,
  retry,
}: {
  failures: NonNullable<SkillsPage['failures']>;
  marketplaces: Marketplace[];
  retry: () => void;
}) {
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

const KIND_FAILED: Record<LibraryFailure['kind'], { title: string; means: string }> = {
  skill: { title: 'Skills did not load', means: 'Only plugins are in this list.' },
  plugin: { title: 'Plugins did not load', means: 'Only skills are in this list.' },
  bundle: { title: 'Bundles did not load', means: 'Who uses what is not known now.' },
};

/** What the library could not read, a source or a whole kind, over the rest that it shows. */
export function LibraryFailures({
  failures,
  sources,
  retry,
}: {
  failures: LibraryFailure[];
  sources: NamedSource[];
  retry: () => void;
}) {
  return failures.map(({ kind, source, message }) => (
    <LoadErrorAlert
      key={source ?? kind}
      title={
        source === undefined
          ? KIND_FAILED[kind].title
          : `${sourceNamed(sources, source).label} did not load`
      }
      error={{
        status: 502,
        message: source === undefined ? KIND_FAILED[kind].means : whatIsMissing(message),
      }}
      onRetry={retry}
    />
  ));
}
