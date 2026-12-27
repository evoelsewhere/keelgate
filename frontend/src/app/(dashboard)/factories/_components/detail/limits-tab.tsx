'use client';

/**
 * @tier 3: factories-scoped. What the agents of a factory may use and cost, beside what whoever makes them holds. A limit that
 * would stop agents is saved only once the person has seen which.
 */

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Button,
  Card,
  CardContent,
  EmptyState,
  FormField,
  Grid,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Progress,
  RadioCard,
  RadioGroup,
  Skeleton,
  Stack,
  Text,
  Textarea,
  ToggleRow,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  Factory,
  FactoryLimit,
  FactoryLimitState,
  LimitedAgent,
  ModelObject,
} from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import {
  fetchConnections,
  fetchMcpCatalogue,
  fetchModels,
  fetchSkillBundles,
} from '../../../agents/_services/agents-api';
import { useTenantLocked } from '../../../_components/permissions-provider';
import { mayIn } from '../../_lib/factory-words';
import { readLimit, saveLimit } from '../../_services/factories-api';
import { PickList, type PickOption } from './pick-list';

type Kind = 'connections' | 'tools' | 'models' | 'skills';

interface Offer {
  options: PickOption[];
  error?: string;
}

/** One entry for all models of a family, which also allows those that come later. */
const everyFamily = (models: ModelObject[]) =>
  [...new Set(models.filter((m) => m.id.includes('/')).map((m) => m.id.split('/')[0]!))].map(
    (family) => ({ id: `${family}/*`, display_name: `Every model of ${family}` }),
  );

/** What can be chosen of each kind. One that cannot be read says so, and the others go on. */
function useOffers(): Record<Kind, Offer> {
  const [offers, setOffers] = useState<Record<Kind, Offer>>({
    connections: { options: [] },
    tools: { options: [] },
    models: { options: [] },
    skills: { options: [] },
  });
  useEffect(() => {
    let open = true;
    const put = (kind: Kind, options: PickOption[], error: string | null) =>
      open && setOffers((now) => ({ ...now, [kind]: { options, ...(error && { error }) } }));
    void fetchConnections().then(({ data, error }) =>
      put(
        'connections',
        data.map((c) => ({
          value: c.name,
          label: c.name,
          ...(c.integration && { detail: `Of the integration ${c.integration}` }),
        })),
        error,
      ),
    );
    void fetchMcpCatalogue().then(({ data, error }) =>
      put(
        'tools',
        data.servers.map((s) => ({ value: s.name, label: s.display_name || s.name })),
        error,
      ),
    );
    void fetchModels().then(({ data, error }) =>
      put(
        'models',
        [...everyFamily(data), ...data.filter((m) => m.id.includes('/'))].map((m) => ({
          value: m.id,
          label: m.display_name || m.id,
          detail: m.id,
        })),
        error,
      ),
    );
    void fetchSkillBundles().then(({ data, error }) =>
      put(
        'skills',
        data.map((b) => ({ value: b.slug, label: b.name })),
        error,
      ),
    );
    return () => {
      open = false;
    };
  }, []);
  return offers;
}

/** The limit as it is edited: text for what is typed. */
interface Draft extends Pick<FactoryLimit, Kind | 'internet'> {
  hosts: string;
  monthlyOn: boolean;
  monthly: string;
}

const draftOf = (limit: FactoryLimit | null): Draft => ({
  connections: limit?.connections ?? null,
  tools: limit?.tools ?? null,
  models: limit?.models ?? null,
  skills: limit?.skills ?? null,
  internet: limit?.internet ?? 'any',
  hosts: (limit?.hosts ?? []).join('\n'),
  monthlyOn: (limit?.monthly_usd ?? 0) > 0,
  monthly: limit?.monthly_usd ? String(limit.monthly_usd) : '',
});

const limitOf = (draft: Draft): FactoryLimit => ({
  connections: draft.connections,
  tools: draft.tools,
  models: draft.models,
  skills: draft.skills,
  internet: draft.internet,
  ...(draft.internet === 'hosts' && {
    hosts: draft.hosts
      .split('\n')
      .map((h) => h.trim())
      .filter(Boolean),
  }),
  ...(draft.monthlyOn && { monthly_usd: Number(draft.monthly) }),
});

const INTERNET = [
  { value: 'any', title: 'Any host', says: 'What each agent sets for itself.' },
  { value: 'hosts', title: 'Some hosts', says: 'Those below, and no open internet.' },
  { value: 'none', title: 'None', says: 'Only the hosts of allowed connections.' },
] as const;

/** The agents over a limit, with what each uses beyond it. */
function OverList({ agents }: { agents: LimitedAgent[] }) {
  return (
    <Stack gap="snug" role="list">
      {agents.map((a) => (
        <Stack key={a.id} gap="none" role="listitem" minWidth="none">
          <Text as="span" size="supporting">
            <Anchor asChild>
              <Link href={APP_ROUTES.agents.detail(a.slug)}>{a.name}</Link>
            </Anchor>
          </Text>
          <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
            Uses {a.over.join(', ')}
          </Text>
        </Stack>
      ))}
    </Stack>
  );
}

export function LimitsTab({ factory, onSaved }: { factory: Factory; onSaved: () => void }) {
  const locked = useTenantLocked();
  const readOnly = locked || !mayIn(factory, 'manage');
  const offers = useOffers();
  const [state, setState] = useState<FactoryLimitState | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [draft, setDraft] = useState<Draft>(() => draftOf(null));
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [stops, setStops] = useState<LimitedAgent[] | null>(null);

  const load = useCallback(
    () =>
      readLimit(factory.id).then((res) => {
        setError(res.ok ? null : res.message);
        if (!res.ok) return;
        setState(res.data);
        setDraft(draftOf(res.data.limit));
      }),
    [factory.id],
  );
  useEffect(() => void load(), [load]);

  if (!state) {
    return error ? (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Limits did not load"
          description={error}
          action={
            <Button variant="outline" size="sm" onClick={() => void load()}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : (
      <Stack gap="snug" role="status" aria-label="Loading limits" aria-busy="true">
        <Skeleton shape="block" width="full" size="lg" />
        <Skeleton shape="block" width="full" size="lg" />
      </Stack>
    );
  }

  const change = (next: Partial<Draft>) => setDraft((now) => ({ ...now, ...next }));
  const amount = Number(draft.monthly);
  const badAmount = draft.monthlyOn && !(amount > 0 && amount <= 1_000_000);
  const dirty = JSON.stringify(draft) !== JSON.stringify(draftOf(state.limit));

  async function save(stop = false) {
    setBusy(true);
    setProblem(null);
    const res = await saveLimit(factory.id, limitOf(draft), stop);
    setBusy(false);
    if (res.ok) {
      setStops(null);
      setState(res.data);
      setDraft(draftOf(res.data.limit));
      onSaved();
      return;
    }
    const agents = res.details['agents'] as LimitedAgent[] | undefined;
    if (res.status === 409 && agents) setStops(agents);
    else setProblem(res.message);
  }

  const monthly = state.limit?.monthly_usd;
  const lists: { kind: Kind; label: string; description: string }[] = [
    {
      kind: 'connections',
      label: 'Only some connections',
      description: 'For its agents, and for the integrations that its triggers listen on.',
    },
    { kind: 'tools', label: 'Only some MCP servers', description: 'With every tool of each.' },
    {
      kind: 'models',
      label: 'Only some models',
      description: 'Also when a person chooses the model of a run.',
    },
    { kind: 'skills', label: 'Only some skill bundles', description: 'Those an agent is given.' },
  ];

  return (
    <Stack gap="relaxed">
      <Text size="supporting" color="muted">
        Bounds what the agents of this factory may use, whoever makes them and also when a
        repository brings them.
      </Text>
      {state.stopped.length > 0 && (
        <Alert variant="warning">
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              {plural(state.stopped.length, 'agent is', 'agents are')} over the limit, so no new run
              of {state.stopped.length === 1 ? 'it' : 'them'} starts.
            </Text>
            <OverList agents={state.stopped} />
          </Stack>
        </Alert>
      )}

      <Card>
        <CardContent padded>
          <Stack gap="comfortable">
            <Stack gap="snug">
              <Text size="supporting" weight="emphasis" tabular>
                {monthly
                  ? `${fmtUsd(state.month_usd)} of ${fmtUsd(monthly)} spent this month`
                  : `${fmtUsd(state.month_usd)} spent this month`}
              </Text>
              {monthly && (
                <Progress
                  size="sm"
                  value={Math.min(100, (state.month_usd / monthly) * 100)}
                  label="Spent of the monthly limit"
                />
              )}
            </Stack>
            <ToggleRow
              label="Limit what its runs cost in a month"
              description="At the limit no run starts and none takes a message. Runs at work finish their turn."
              checked={draft.monthlyOn}
              disabled={readOnly}
              onChange={(monthlyOn) => change({ monthlyOn })}
            />
            {draft.monthlyOn && (
              <FormField
                label="US dollars a month"
                id="factory-monthly"
                error={badAmount ? 'Enter an amount above 0 and up to 1,000,000.' : undefined}
              >
                <Input
                  id="factory-monthly"
                  inputMode="decimal"
                  value={draft.monthly}
                  hasError={badAmount}
                  disabled={readOnly}
                  onChange={(e) => change({ monthly: e.target.value })}
                  placeholder="200"
                />
              </FormField>
            )}
          </Stack>
        </CardContent>
      </Card>

      <Card>
        <CardContent padded>
          <Stack gap="relaxed">
            <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
              {lists.map(({ kind, label, description }) => (
                <PickList
                  key={kind}
                  noun={kind === 'tools' ? 'servers' : kind === 'skills' ? 'bundles' : kind}
                  label={label}
                  description={description}
                  options={offers[kind].options}
                  error={offers[kind].error}
                  value={draft[kind]}
                  onChange={(next) => change({ [kind]: next })}
                  disabled={readOnly}
                />
              ))}
            </Grid>
            <Stack gap="snug">
              <Text size="supporting" weight="emphasis">
                Internet
              </Text>
              <RadioGroup
                value={draft.internet}
                onValueChange={(v) => change({ internet: v as Draft['internet'] })}
                aria-label="Internet"
              >
                <Grid cols={{ base: 1, sm: 3 }} gap="cozy">
                  {INTERNET.map((i) => (
                    <RadioCard
                      key={i.value}
                      value={i.value}
                      selected={draft.internet === i.value}
                      disabled={readOnly}
                      onSelect={() => change({ internet: i.value })}
                      title={i.title}
                      description={i.says}
                    />
                  ))}
                </Grid>
              </RadioGroup>
              {draft.internet === 'hosts' && (
                <FormField
                  label="Hosts"
                  id="factory-hosts"
                  hint="One a line. *.example.com stands for every host below example.com."
                >
                  <Textarea
                    id="factory-hosts"
                    value={draft.hosts}
                    rows={3}
                    disabled={readOnly}
                    onChange={(e) => change({ hosts: e.target.value })}
                    placeholder="api.example.com"
                  />
                </FormField>
              )}
            </Stack>
          </Stack>
        </CardContent>
      </Card>

      {problem && !stops && <Alert variant="error">{problem}</Alert>}
      {!readOnly && (
        <Stack direction="horizontal" gap="snug" justify="end">
          <Button
            variant="ghost"
            size="sm"
            disabled={!dirty || busy}
            onClick={() => setDraft(draftOf(state.limit))}
          >
            Discard
          </Button>
          <Button size="sm" disabled={!dirty || busy || badAmount} onClick={() => void save()}>
            {busy ? 'Saving…' : 'Save limits'}
          </Button>
        </Stack>
      )}

      {stops && (
        <Modal open onClose={() => setStops(null)}>
          <ModalHeader
            title="This limit stops agents"
            description={`${plural(stops.length, 'agent uses', 'agents use')} more than it allows. No new run of ${stops.length === 1 ? 'it' : 'them'} starts until that is changed. Runs at work go on.`}
          />
          <ModalBody>
            <Stack gap="comfortable">
              <OverList agents={stops} />
              {problem && <Alert variant="error">{problem}</Alert>}
            </Stack>
          </ModalBody>
          <ModalFooter>
            <Button variant="ghost" size="sm" onClick={() => setStops(null)}>
              Back
            </Button>
            <Button variant="destructive" size="sm" disabled={busy} onClick={() => void save(true)}>
              {busy ? 'Saving…' : `Save and stop ${plural(stops.length, 'agent', 'agents')}`}
            </Button>
          </ModalFooter>
        </Modal>
      )}
    </Stack>
  );
}
