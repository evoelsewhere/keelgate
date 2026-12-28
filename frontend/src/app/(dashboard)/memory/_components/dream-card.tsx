'use client';

/**
 * @tier 3 · memory-scoped. The nightly tidying of memories: whether it is on, its model, hour and
 * limit, and what the latest nights left for people. It only proposes.
 */

import { useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  FactList,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime, useNow, useTimeZone } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { Dream, DreamsResponse } from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import { TabSection } from '../../agents/_components/tab-section';
import { useRead } from '../../agents/_hooks/use-read';
import { localHour } from '../_lib/dream-hours';
import { DreamSettingsForm } from './dream-settings-form';

/** Nights listed before "Show all". */
const SHOWN = 3;

function nightWords(d: Dream): string {
  if (d.state === 'running') return 'Running';
  return [
    d.proposals ? plural(d.proposals, 'proposal', 'proposals') : 'No proposals',
    d.dropped > 0 && `${plural(d.dropped, 'answer', 'answers')} dropped for breaking a rule`,
    `looked at ${plural(d.owners, 'agent or repository', 'agents and repositories')}`,
    d.cost_usd > 0 && d.cost_usd < 0.01 ? 'less than $0.01' : fmtUsd(d.cost_usd),
  ]
    .filter(Boolean)
    .join(', ');
}

function Night({ d }: { d: Dream }) {
  return (
    <Stack gap="tight" paddingInline="comfortable" paddingBlock="cozy" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Text size="supporting" weight="emphasis">
          <LocalTime at={d.started_at} />
        </Text>
        {d.state === 'failed' && (
          <Badge variant="error" size="sm">
            Failed
          </Badge>
        )}
      </Stack>
      <Text size="caption" color="muted" tabular style={{ lineHeight: 1.5 }}>
        {nightWords(d)}
      </Text>
      {d.message && (
        <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}>
          {d.message}
        </Text>
      )}
    </Stack>
  );
}

function Nights({ dreams }: { dreams: Dream[] }) {
  const [all, setAll] = useState(false);
  if (!dreams.length)
    return (
      <Stack paddingInline="comfortable" paddingBlock="cozy">
        <Text size="caption" color="muted">
          No night yet.
        </Text>
      </Stack>
    );
  return (
    <>
      <List separator>
        {(all ? dreams : dreams.slice(0, SHOWN)).map((d) => (
          <ListItem key={d.id}>
            <Night d={d} />
          </ListItem>
        ))}
      </List>
      {dreams.length > SHOWN && (
        <Stack direction="horizontal" padding="snug">
          <Button variant="ghost" size="sm" onClick={() => setAll((a) => !a)}>
            {all ? 'Show fewer' : `Show the latest ${dreams.length}`}
          </Button>
        </Stack>
      )}
    </>
  );
}

export function DreamCard() {
  const { data, error, loading, reload, retry } = useRead<DreamsResponse>(
    ApiRoute.memories.dreams(),
  );
  const timeZone = useTimeZone();
  const now = useNow();
  const [editing, setEditing] = useState(false);
  const settings = data?.settings;
  return (
    <TabSection
      title="Nightly tidying"
      aside="A model reads the memories of every agent and repository at night and suggests what to join, reword or retire. It only proposes: a person accepts each change."
      {...(data?.can_write && {
        action: (
          <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
            {settings?.enabled ? 'Change' : 'Set up'}
          </Button>
        ),
      })}
    >
      {loading && (
        <Card>
          <Stack
            padding="comfortable"
            gap="snug"
            role="status"
            aria-label="Loading the nightly tidying"
            aria-busy="true"
          >
            <Skeleton shape="line" width="quarter" size="sm" />
            <Skeleton shape="line" width="half" size="xs" />
          </Stack>
        </Card>
      )}
      {!loading && !data && (
        <Alert variant="error">
          <Stack gap="snug" align="start">
            <Text size="supporting">The nightly tidying did not load. {error}</Text>
            <Button variant="outline" size="sm" onClick={retry}>
              Try again
            </Button>
          </Stack>
        </Alert>
      )}
      {/* A card around the one word says nothing more than the word. */}
      {data && settings && !settings.enabled && data.dreams.length === 0 && (
        <Stack direction="horizontal">
          <Badge variant="muted" size="sm">
            Off
          </Badge>
        </Stack>
      )}
      {data && settings && (settings.enabled || data.dreams.length > 0) && (
        <Card divide>
          <Stack gap="snug" padding="comfortable">
            <Stack direction="horizontal">
              <Badge variant={settings.enabled ? 'healthy' : 'muted'} size="sm">
                {settings.enabled ? 'On' : 'Off'}
              </Badge>
            </Stack>
            {settings.enabled && (
              <Stack maxWidth="card">
                <FactList
                  facts={[
                    { label: 'Model', value: settings.model, mono: true },
                    {
                      label: 'From',
                      value: `${localHour(settings.hour, timeZone, now)} each night, your time`,
                    },
                    { label: 'Limit per night', value: fmtUsd(settings.limit_usd) },
                  ]}
                />
              </Stack>
            )}
          </Stack>
          {(settings.enabled || data.dreams.length > 0) && <Nights dreams={data.dreams} />}
        </Card>
      )}
      {editing && settings && (
        <DreamSettingsForm
          settings={settings}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            void reload();
          }}
        />
      )}
    </TabSection>
  );
}
