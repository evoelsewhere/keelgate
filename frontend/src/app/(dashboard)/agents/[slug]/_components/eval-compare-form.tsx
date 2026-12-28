'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Begins a comparison: the agent as it works now against changed
 * instructions, model, effort or harness, or against an earlier version of its own.
 */

import { useEffect, useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop, useTimeZone } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { AGENT_FRAMEWORKS, modelsForFramework, runsOn } from '@keelgate/shared/agent-frameworks';
import type {
  AgentConfiguration,
  AgentConfigurationsResponse,
  AgentFramework,
  AgentVersion,
  EvalsResponse,
  EvalTrial,
  GraderModel,
  ModelObject,
  ReasoningEffort,
  TrialWrite,
} from '@keelgate/shared/api';
import { EFFORT_LABELS, effortForModel } from '@keelgate/shared/reasoning-effort';
import { fmtDate, plural } from '@keelgate/utils';
import { useRead } from '../../_hooks/use-read';
import { changeWords } from '../../_lib/config-changes';
import { RUNS_OF_A_CASE, sameVersion } from '../../_lib/eval-words';
import { fetchModels } from '../../_services/agents-api';
import { beginTrial, evalFailure } from '../_services/evals-api';

const DEFAULT_LIMIT = '20';
const MAX_LIMIT = 1000;
const EFFORTS = Object.keys(EFFORT_LABELS) as ReasoningEffort[];

type What = 'change' | 'earlier';

/** The chat models an agent can run on, read when the form opens. */
function useModels() {
  const [models, setModels] = useState<ModelObject[]>([]);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let current = true;
    void fetchModels().then((res) => {
      if (!current) return;
      setModels(res.data);
      setError(res.error);
    });
    return () => {
      current = false;
    };
  }, []);
  return { models, error };
}

/** The fields of a new version, starting from the present one. */
function VersionFields({
  version,
  models,
  modelsError,
  problem,
  onChange,
}: {
  version: AgentVersion;
  models: ModelObject[];
  modelsError: string | null;
  problem: string | null;
  onChange: (patch: Partial<AgentVersion>) => void;
}) {
  const offered = modelsForFramework(models, version.framework, version.model);
  const kept = version.model && !offered.some((m) => m.id === version.model);
  const levels = models.find((m) => m.id === version.model)?.reasoning_efforts ?? EFFORTS;

  const chooseModel = (id: string) =>
    onChange({
      model: id,
      reasoning_effort: effortForModel(
        version.reasoning_effort,
        models.find((m) => m.id === id),
      ).effort,
    });
  const chooseFramework = (framework: AgentFramework) => {
    const model = models.find((m) => m.id === version.model);
    onChange({ framework, ...(model && !runsOn(model, framework) && { model: '' }) });
  };

  return (
    <ModalColumns>
      <FormField label="Instructions">
        <Textarea
          resize="vertical"
          rows={8}
          value={version.instructions}
          onChange={(e) => onChange({ instructions: e.target.value })}
        />
      </FormField>
      <Stack gap="comfortable">
        <FormField label="Harness">
          <NativeSelect
            value={version.framework}
            onChange={(e) => chooseFramework(e.target.value as AgentFramework)}
          >
            {AGENT_FRAMEWORKS.map((f) => (
              <option key={f.id} value={f.id}>
                {f.label}
              </option>
            ))}
          </NativeSelect>
        </FormField>
        <FormField label="Model" {...(problem && { error: problem })}>
          <NativeSelect value={version.model} onChange={(e) => chooseModel(e.target.value)}>
            {!version.model && <option value="">Choose a model</option>}
            {kept && <option value={version.model}>{version.model}</option>}
            {offered.map((m) => (
              <option key={m.id} value={m.id}>
                {m.display_name || m.id}
              </option>
            ))}
          </NativeSelect>
        </FormField>
        {modelsError && (
          <Text size="caption" color="muted">
            The models did not load, so only the present one can be chosen. {modelsError}
          </Text>
        )}
        <FormField label="Effort">
          <NativeSelect
            value={version.reasoning_effort}
            onChange={(e) =>
              onChange({ reasoning_effort: e.target.value as AgentVersion['reasoning_effort'] })
            }
          >
            <option value="">Model default</option>
            {EFFORTS.filter((e) => levels.includes(e) || e === version.reasoning_effort).map(
              (e) => (
                <option key={e} value={e}>
                  {EFFORT_LABELS[e]}
                </option>
              ),
            )}
          </NativeSelect>
        </FormField>
      </Stack>
    </ModalColumns>
  );
}

/** An earlier version in one line of the choice: when it was used and what it changed. */
function versionLabel(v: AgentConfiguration, timeZone: string): string {
  const what = v.first
    ? 'First version'
    : v.comparable
      ? v.changes.map(changeWords).join(', ')
      : 'What changed is not known';
  return `Last used ${fmtDate(v.last_run_at, timeZone)}: ${what}`;
}

/** "It takes 4 to 48 runs", and what decides how many. */
function RunCount({ evals }: { evals: EvalsResponse }) {
  const ready = evals.cases.filter((c) => c.folder === 'ready').length;
  const others = evals.cases.length - ready;
  const { least, most } = RUNS_OF_A_CASE;
  return (
    <Stack gap="tight">
      <Text size="supporting" tabular>
        {plural(ready, 'case is', 'cases are')} ready, so it takes at least {ready * least} and at
        most {ready * most} runs.
      </Text>
      <Text size="caption" color="muted">
        That is up to 4 times 3 runs for each case. They go one at a time, and only while no other
        run waits. Both versions work with the memories that the agent has in use now, and not with
        those of repositories.
        {others > 0 && ` ${plural(others, 'case is', 'cases are')} left out: not prepared.`}
      </Text>
    </Stack>
  );
}

export function EvalCompareForm({
  agentTypeId,
  evals,
  digest,
  onClose,
  onBegun,
}: {
  agentTypeId: string;
  evals: EvalsResponse;
  /** The earlier version to start from. */
  digest?: string;
  onClose: () => void;
  onBegun: (trial: EvalTrial) => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const timeZone = useTimeZone();
  const { models, error: modelsError } = useModels();
  const versions = useRead<AgentConfigurationsResponse>(
    ApiRoute.agentTypes.configurations(agentTypeId),
  );
  const asked = evals.cases.some((c) => c.folder === 'ready' && c.questions.length > 0);
  const graderModels = useRead<{ models: GraderModel[] }>(
    asked ? ApiRoute.agentTypes.graderModels(agentTypeId) : null,
  );
  const [what, setWhat] = useState<What>(digest ? 'earlier' : 'change');
  const [version, setVersion] = useState(evals.now);
  const [chosen, setChosen] = useState(digest ?? '');
  const [graderModel, setGraderModel] = useState('');
  const [limit, setLimit] = useState(DEFAULT_LIMIT);
  const [problems, setProblems] = useState<{ model?: string; digest?: string; limit?: string }>({});
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const earlier = (versions.data?.configurations ?? []).filter((v) => v.kept && !v.in_use);
  const ready = evals.cases.some((c) => c.folder === 'ready');

  async function begin() {
    if (busy) return;
    setFailure(null);
    const usd = Number(limit);
    const found: typeof problems = {};
    if (!(usd > 0 && usd <= MAX_LIMIT)) found.limit = `Write an amount up to ${MAX_LIMIT}.`;
    if (what === 'earlier' && !chosen) found.digest = 'Choose a version.';
    if (what === 'change' && !version.model) found.model = 'Choose a model for this harness.';
    setProblems(found);
    if (Object.keys(found).length) return;
    if (what === 'change' && sameVersion(evals.now, version))
      return setFailure('Change something first. This is how the agent works now.');
    const changed = Object.fromEntries(
      Object.entries(version).filter(
        ([key, value]) => value !== evals.now[key as keyof AgentVersion],
      ),
    ) as Partial<AgentVersion>;
    const body: TrialWrite = {
      ...(what === 'earlier' ? { digest: chosen } : changed),
      ...(graderModel && { grader_model: graderModel }),
      limit_usd: usd,
    };
    setBusy(true);
    const res = await beginTrial(agentTypeId, body);
    setBusy(false);
    if (!res.ok) return setFailure(evalFailure(res));
    onBegun(res.data);
  }

  return (
    <Modal
      open
      onClose={busy ? () => undefined : onClose}
      size="wide"
      dismissOnOutsideClick={false}
    >
      <ModalHeader
        title="Compare versions"
        description="The agent as it works now against another version, on its cases."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Compare versions"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void begin();
          }}
        >
          <SegmentedControl
            aria-label="What to compare with"
            value={what}
            onChange={(v) => {
              setWhat(v as What);
              setFailure(null);
            }}
            options={[
              { value: 'change', label: 'A change' },
              { value: 'earlier', label: 'An earlier version' },
            ]}
          />
          {what === 'change' ? (
            <VersionFields
              version={version}
              models={models}
              modelsError={modelsError}
              problem={problems.model ?? null}
              onChange={(patch) => {
                setVersion((v) => ({ ...v, ...patch }));
                setFailure(null);
              }}
            />
          ) : versions.data && earlier.length === 0 ? (
            <Text size="supporting" color="muted">
              There is no earlier version whose content was kept.
            </Text>
          ) : (
            <FormField
              label="Version"
              hint="Its instructions, model, effort and harness are tried. Rights and skills stay out of it."
              {...((problems.digest ?? versions.error) && {
                error: problems.digest ?? versions.error ?? '',
              })}
            >
              <NativeSelect value={chosen} onChange={(e) => setChosen(e.target.value)}>
                <option value="">
                  {versions.loading ? 'Loading versions…' : 'Choose a version'}
                </option>
                {earlier.map((v) => (
                  <option key={v.digest} value={v.digest}>
                    {versionLabel(v, timeZone)}
                  </option>
                ))}
              </NativeSelect>
            </FormField>
          )}
          <ModalColumns>
            {asked && (
              <FormField
                label="Model for the questions"
                hint="Optional. It answers the questions of the cases, which advise and decide nothing."
              >
                <NativeSelect value={graderModel} onChange={(e) => setGraderModel(e.target.value)}>
                  <option value="">Do not ask them</option>
                  {(graderModels.data?.models ?? []).map((m) => (
                    <option key={m.model} value={m.model}>
                      {m.display_name || m.model}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
            )}
            <FormField
              label="Limit in USD"
              hint="The comparison stops once its runs cost this much."
              {...(problems.limit && { error: problems.limit })}
            >
              <Input inputMode="decimal" value={limit} onChange={(e) => setLimit(e.target.value)} />
            </FormField>
          </ModalColumns>
          {ready ? (
            <RunCount evals={evals} />
          ) : (
            <Alert variant="warning">
              <Text size="supporting">
                No case is ready yet. Add one, or wait until its folder is prepared.
              </Text>
            </Alert>
          )}
          {failure && <Alert variant="error">{failure}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy || !ready}>
          {busy ? 'Starting…' : 'Compare'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
