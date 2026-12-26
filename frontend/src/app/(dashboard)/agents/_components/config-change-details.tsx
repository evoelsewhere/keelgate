'use client';

/**
 * @tier 3 · agents-scoped. What is different between two versions of an agent, in full: the
 * instructions as the lines that changed, and each list as what was added and removed. Used by the
 * agent's Versions tab and the run page.
 */

import { Card, Heading, List, ListItem, Stack, Text } from '@keelgate/hades';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { ConfigChange, Environment } from '@keelgate/shared/api';
import { TextDiff } from '../../catalogs/_components/file-diff';
import { useRead } from '../_hooks/use-read';
import { FIELD_LABEL, changeWords, hasDetails, listsOf } from '../_lib/config-changes';

const short = (commit: string) => commit.slice(0, 7);

/** A skill with the first figures of its commit, as the run page shows one. */
const shortSkill = (skill: string) => skill.replace(/@[0-9a-f]{8,}$/, (at) => at.slice(0, 8));

function Values({ label, values, mono }: { label: string; values: string[]; mono: boolean }) {
  if (!values.length) return null;
  return (
    <Stack gap="tight">
      <Text size="caption" color="muted">
        {label}
      </Text>
      <List gap="tight">
        {values.map((value) => (
          <ListItem key={value}>
            <Text size="caption" mono={mono} style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}>
              {value}
            </Text>
          </ListItem>
        ))}
      </List>
    </Stack>
  );
}

function Lists({ change, nameOf }: { change: ConfigChange; nameOf: (value: string) => string }) {
  const { added, removed, updated } = listsOf(change);
  // An environment is shown by its name, everything else as a person would type it.
  const mono = change.field !== 'environments';
  return (
    <Stack gap="cozy">
      <Values mono={mono} label="Added" values={added.map(nameOf)} />
      <Values mono={mono} label="Removed" values={removed.map(nameOf)} />
      <Values
        mono={mono}
        label="Updated"
        values={updated.map((u) => `${u.name} ${short(u.from)} to ${short(u.to)}`)}
      />
    </Stack>
  );
}

/** Each change with its details. An environment the reader may not read keeps its id. */
export function ConfigChangeDetails({ changes }: { changes: ConfigChange[] }) {
  const named = changes.some((c) => c.field === 'environments');
  const { data } = useRead<{ data: Environment[] }>(named ? ApiRoute.environments.list() : null);
  const environment = (id: string) => data?.data.find((e) => e.id === id)?.name ?? id;
  return (
    <Stack gap="comfortable">
      {changes.map((change) => (
        <Stack key={change.field} gap="snug" minWidth="none">
          <Heading variant="label" asChild>
            <Stack role="heading" aria-level={3}>
              {FIELD_LABEL[change.field] ?? FIELD_LABEL.other}
            </Stack>
          </Heading>
          {change.field === 'instructions' ? (
            <Card column>
              <Stack gap="none" paddingBlock="tight">
                <TextDiff before={change.before ?? ''} after={change.after ?? ''} />
              </Stack>
            </Card>
          ) : hasDetails(change) ? (
            <Lists
              change={change}
              nameOf={
                change.field === 'environments'
                  ? environment
                  : change.field === 'skills'
                    ? shortSkill
                    : (value) => value
              }
            />
          ) : (
            <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
              {changeWords(change)}
            </Text>
          )}
        </Stack>
      ))}
    </Stack>
  );
}
