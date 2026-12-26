'use client';

/** @tier 3: factories-scoped. One factory of the list: its name and state, what it does, and four figures. */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Card, CardContent, Grid, Skeleton, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtUsd } from '@keelgate/utils';
import type { FactoryActivity, RepositoryImport } from '@keelgate/shared/api';
import type { TriggerRow } from '../../triggers/_types';
import { useFactoryActivity } from '../_hooks/use-factory';
import {
  factoryState,
  factoryTriggers,
  inWork,
  orMore,
  waitsForReply,
} from '../_lib/factory-words';
import { kindCounts } from '../_lib/repository-import';
import { FactoryState } from './factory-state';

function figuresOf(a: FactoryActivity): [label: string, value: string, warns: boolean][] {
  const waiting = waitsForReply(a);
  return [
    ['Tickets in work', orMore(inWork(a), false), false],
    ['Wait for a reply', String(waiting), waiting > 0],
    ['Runs, 7 days', orMore(a.runs, a.capped), false],
    ['Spend, 7 days', `${fmtUsd(a.cost_usd)}${a.capped ? '+' : ''}`, false],
  ];
}

/** A list of factories reads as many answers, so less often than the page of one. */
const FIGURES_MS = 60_000;

const LABELS = ['Tickets in work', 'Wait for a reply', 'Runs, 7 days', 'Spend, 7 days'];

export interface FactoryCardProps {
  factory: RepositoryImport;
  triggers: TriggerRow[] | null;
}

export function FactoryCard({ factory, triggers }: FactoryCardProps) {
  const router = useRouter();
  const { data, error } = useFactoryActivity(factory.id, FIGURES_MS);
  const href = APP_ROUTES.factories.detail(factory.id);
  const figures: [string, string | null, boolean][] = data
    ? figuresOf(data)
    : LABELS.map((label) => [label, error ? '–' : null, false]);
  return (
    // The whole card is a mouse target; the name is the keyboard's way to the same page.
    <Card onClick={() => router.push(href)} style={{ cursor: 'pointer' }}>
      <CardContent padded>
        <Stack
          direction={{ base: 'vertical', lg: 'horizontal' }}
          justify="between"
          align="stretch"
          gap="comfortable"
          minWidth="none"
        >
          <Stack gap="tight" grow minWidth="none">
            <Stack direction="horizontal" align="center" gap="cozy" wrap minWidth="none">
              <Text size="body" weight="heavy" style={{ overflowWrap: 'anywhere' }}>
                <Link href={href} onClick={(e) => e.stopPropagation()}>
                  {factory.name}
                </Link>
              </Text>
              <FactoryState {...factoryState(factory, factoryTriggers(factory, triggers))} />
            </Stack>
            <Text size="supporting" color="muted">
              {factory.description || kindCounts(factory.items) || 'Nothing is applied yet.'}
            </Text>
            <Text size="caption" color="subtle" mono style={{ overflowWrap: 'anywhere' }}>
              {factory.repository}
              {factory.branch && `@${factory.branch}`}
            </Text>
          </Stack>
          <Stack shrink justify="center">
            <Grid cols={{ base: 2, sm: 4 }} gap="comfortable" aria-label="Figures" role="group">
              {figures.map(([label, value, warns]) => (
                <Stack key={label} gap="none" style={{ minWidth: 104 }}>
                  <Text size="caption" color="subtle" style={{ whiteSpace: 'nowrap' }}>
                    {label}
                  </Text>
                  {value === null ? (
                    <Skeleton shape="line" width="half" size="md" />
                  ) : (
                    <Text
                      size="lead"
                      weight="heavy"
                      tabular
                      color={warns ? 'status-degraded' : 'foreground'}
                    >
                      {value}
                    </Text>
                  )}
                </Stack>
              ))}
            </Grid>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
