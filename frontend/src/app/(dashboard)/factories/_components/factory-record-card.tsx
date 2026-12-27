'use client';

/** @tier 3: factories-scoped. One factory as a row of the narrow list. */

import { Icon, IconTile, Stack, Text } from '@keelgate/hades';
import { RecordCard } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import { inWork, orMore, waitsForReply } from '../_lib/factory-words';
import type { FactoryRow } from '../_lib/factory-rows';
import { FactoryStateBadge, FactoryTeam } from './factory-columns';

export function FactoryRecordCard({ row, onOpen }: { row: FactoryRow; onOpen: () => void }) {
  const { factory, figures: a } = row;
  const waiting = a ? waitsForReply(a) : 0;
  return (
    <RecordCard
      leading={
        <IconTile>
          <Icon name="place-factories" size="sm" label="" />
        </IconTile>
      }
      title={factory.name}
      subtitle={
        <Text size="caption" color="muted">
          {factory.description || factory.import?.repository}
        </Text>
      }
      trailing={<FactoryStateBadge {...row.state} />}
      fields={[
        {
          label: 'In work',
          value: a
            ? `${inWork(a)}${waiting ? `, ${waiting} ${waiting === 1 ? 'waits' : 'wait'}` : ''}`
            : '–',
        },
        { label: 'Runs', value: a ? orMore(a.runs, a.capped) : '–' },
        { label: 'Spend', value: a ? `${fmtUsd(a.cost_usd)}${a.capped ? '+' : ''}` : '–' },
      ]}
      footer={
        <Stack align="start">
          <FactoryTeam agents={row.agents} />
        </Stack>
      }
      onClick={onOpen}
      label={`Open ${factory.name}`}
    />
  );
}
