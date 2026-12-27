'use client';

/** @tier 3 — agents/[slug]-scoped. State for the Configure modal: every
 * editable facet of the agent behind ONE dirty baseline and ONE save, so an
 * editing session becomes a single reviewable re-provision.
 * Replaces the split
 * use-agent-settings / use-agent-connectivity pair. */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  AgentEnvironment,
  AgentFramework,
  ConnectionCatalogEntry,
  Connector,
  ConnectivityMode,
  EffectiveAccess,
  Environment,
  McpCatalogTool,
  McpServer,
  ModelObject,
  ReasoningEffort,
  RunModelChoice,
  SkillBundle,
  TrialVerdict,
  UpdateAgentTypeRequest,
} from '@keelgate/shared/api';
import {
  fetchConnections,
  fetchEnvironments,
  fetchMcpCatalogue,
  fetchModels,
} from '../../_services/agents-api';
import { useBundleCatalogue } from '../../_hooks/use-bundle-catalogue';
import type { LoadStatus } from '../../_hooks/use-agent-builder';
import {
  fetchAgentDetail,
  previewEffectiveAccess,
  updateAgentType,
} from '../_services/agent-detail-api';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import {
  DEFAULT_IDLE_TIMEOUT_SECS,
  DEFAULT_MAX_CONCURRENT_RUNS,
  capacityError,
  idleTimeoutError,
  loopGuardrailErrors,
  loopGuardrailsPayload,
  loopGuardrailValues,
  nameError,
  type AgentTypeRow,
  type LoopGuardrailValues,
} from '../../_types';
import {
  agentBudgetErrors,
  agentBudgetPayload,
  agentBudgetValues,
  sameAgentBudget,
  sameRunBudget,
  type AgentBudgetValues,
} from '../../_lib/budgets';
import { removesAccess } from '../../_lib/removes-access';
import { connectorProblem } from '@keelgate/lib/connectors';
import { FRAMEWORK_LABELS, runsOn } from '@keelgate/shared/agent-frameworks';

// Debounce window for the live effective-access preview as the user edits.
const PREVIEW_DEBOUNCE_MS = 400;

/** Order-independent canonical form for dirty-checking connectors. */
function normalizeConnectors(connectors: Connector[]): string {
  return JSON.stringify(
    connectors
      .map((c) => ({
        connection: c.connection,
        actions: c.actions.slice().sort(),
        // Absent is all resources; empty is "Selected" with nothing added yet.
        resources: c.resources?.slice().sort() ?? null,
      }))
      .sort((a, b) => a.connection.localeCompare(b.connection)),
  );
}

/** A save trims the texts, so blanks around one are no change. */
const sameText = (a: string, b: string) => a.trim() === b.trim();

const sortedJson = (xs: string[]) => JSON.stringify(xs.slice().sort());

/** Order-independent canonical form for dirty-checking attached environments. */
function environmentsKey(list: AgentEnvironment[]): string {
  return JSON.stringify(
    list
      .map((e) => [e.environment_id, e.is_default])
      .sort((a, b) => String(a[0]).localeCompare(String(b[0]))),
  );
}

interface ConfigurationBaseline {
  name: string;
  description: string;
  framework: AgentFramework;
  systemPrompt: string;
  modelId: string;
  reasoningEffort: ReasoningEffort | '';
  runModelChoice: RunModelChoice;
  mcpTools: string[];
  connectors: Connector[];
  connectivityMode: ConnectivityMode;
  connectivityHosts: string;
  environments: AgentEnvironment[];
  bundles: string[];
  repositoryContent: boolean | null;
  maxConcurrentRuns: string;
  /** Null is the platform default. */
  idleTimeoutSecs: string | null;
  loopGuardrails: LoopGuardrailValues;
  budgets: AgentBudgetValues;
}

function baselineFrom(agent: AgentTypeRow | null): ConfigurationBaseline {
  return {
    name: agent?.name ?? '',
    description: agent?.description ?? '',
    framework: (agent?.frameworkKey ?? 'claude-code') as AgentFramework,
    systemPrompt: agent?.systemPrompt ?? '',
    modelId: agent?.modelId ?? '',
    reasoningEffort: agent?.reasoningEffort ?? '',
    runModelChoice: agent?.runModelChoice ?? 'allowed',
    mcpTools: agent?.mcpTools ?? [],
    connectors: agent?.connectors ?? [],
    connectivityMode: agent?.connectivity?.mode ?? 'none',
    connectivityHosts: (agent?.connectivity?.hosts ?? []).join('\n'),
    environments: agent?.environments ?? [],
    bundles: agent?.bundles ?? [],
    repositoryContent: agent?.repositoryContent ?? null,
    maxConcurrentRuns: String(agent?.maxConcurrentRuns ?? DEFAULT_MAX_CONCURRENT_RUNS),
    idleTimeoutSecs: agent?.idleTimeoutSecs ? String(agent.idleTimeoutSecs) : null,
    loopGuardrails: loopGuardrailValues(agent?.guardrails),
    budgets: agentBudgetValues(agent?.budget),
  };
}

/**
 * With `propose` a save hands the fields that changed over, as a PATCH takes them, and saves nothing: the agent comes from a
 * repository.
 */
export function useAgentConfiguration(propose?: (change: UpdateAgentTypeRequest) => void) {
  const { agent, applyAgent, deleteAgent } = useAgentDetailContext();
  const router = useRouter();

  const initial = useMemo(() => baselineFrom(agent), [agent]);

  // ── Form state (one field set across every section) ────────────────────────
  const [name, setName] = useState(initial.name);
  const [description, setDescription] = useState(initial.description);
  const [framework, setFramework] = useState<AgentFramework>(initial.framework);
  const [systemPrompt, setSystemPrompt] = useState(initial.systemPrompt);
  const [modelId, setModelId] = useState(initial.modelId);
  const [reasoningEffort, setReasoningEffort] = useState(initial.reasoningEffort);
  const [runModelChoice, setRunModelChoice] = useState(initial.runModelChoice);
  const [mcpTools, setMcpTools] = useState<string[]>(initial.mcpTools);
  const [connectors, setConnectors] = useState<Connector[]>(initial.connectors);
  const [connectivityMode, setConnectivityMode] = useState<ConnectivityMode>(
    initial.connectivityMode,
  );
  const [connectivityHosts, setConnectivityHosts] = useState(initial.connectivityHosts);
  const [environments, setEnvironments] = useState<AgentEnvironment[]>(initial.environments);
  const [bundles, setBundles] = useState<string[]>(initial.bundles);
  const [repositoryContent, setRepositoryContent] = useState(initial.repositoryContent);
  const [maxConcurrentRuns, setMaxConcurrentRuns] = useState(initial.maxConcurrentRuns);
  // The switch is its own state, so that an emptied input stays on and is refused.
  const [idleTimeoutOn, setIdleTimeoutOn] = useState(initial.idleTimeoutSecs !== null);
  const [idleTimeoutInput, setIdleTimeoutInput] = useState(
    initial.idleTimeoutSecs ?? String(DEFAULT_IDLE_TIMEOUT_SECS),
  );
  const idleTimeoutSecs = idleTimeoutOn ? idleTimeoutInput : null;
  const [loopGuardrails, setLoopGuardrails] = useState<LoopGuardrailValues>(initial.loopGuardrails);
  const setLoopGuardrail = useCallback(
    <K extends keyof LoopGuardrailValues>(key: K, value: LoopGuardrailValues[K]) =>
      setLoopGuardrails((prev) => ({ ...prev, [key]: value })),
    [],
  );
  const [budgets, setBudgets] = useState<AgentBudgetValues>(initial.budgets);
  const setBudget = useCallback(
    <K extends keyof AgentBudgetValues>(key: K, value: AgentBudgetValues[K]) =>
      setBudgets((prev) => ({ ...prev, [key]: value })),
    [],
  );

  const [savedBaseline, setSavedBaseline] = useState<ConfigurationBaseline>(initial);

  // ── Catalogues (same no-throw fetchers the builder uses) ────────────────────
  const [models, setModels] = useState<ModelObject[]>([]);
  const [modelsError, setModelsError] = useState<string | null>(null);
  // Null until they load: an empty list says that the tenant has none.
  const [availableConnections, setAvailableConnections] = useState<ConnectionCatalogEntry[] | null>(
    null,
  );
  const [connectionsError, setConnectionsError] = useState<string | null>(null);
  const [mcpServers, setMcpServers] = useState<McpServer[]>([]);
  const [mcpCatalog, setMcpCatalog] = useState<McpCatalogTool[]>([]);
  const [mcpError, setMcpError] = useState<string | null>(null);
  const [mcpLoaded, setMcpLoaded] = useState(false);
  const [environmentCatalogue, setEnvironmentCatalogue] = useState<{
    data: Environment[];
    status: LoadStatus;
    error: string | null;
  }>({ data: [], status: 'loading', error: null });
  const [bundleCatalogue, setBundleCatalogue] = useState<{
    data: SkillBundle[] | null;
    error: string | null;
  }>({ data: null, error: null });

  useBundleCatalogue(setBundleCatalogue);
  const reloadModels = useCallback(
    () =>
      fetchModels().then(({ data, error }) => {
        setModels(data);
        setModelsError(error);
      }),
    [],
  );
  useEffect(() => {
    void reloadModels();
    void fetchConnections().then(({ data, error }) => {
      setAvailableConnections(error ? null : data);
      setConnectionsError(error);
    });
    void fetchMcpCatalogue().then(({ data, error }) => {
      setMcpServers(data.servers);
      setMcpCatalog(data.catalog);
      setMcpError(error);
      setMcpLoaded(!error);
    });
    void fetchEnvironments().then(({ data, error }) =>
      setEnvironmentCatalogue({ data, status: error ? 'error' : 'success', error }),
    );
  }, [reloadModels]);

  // ── Effective access (live, draft-driven preview) ───────────────────────────
  const [effectiveAccess, setEffectiveAccess] = useState<EffectiveAccess | null>(null);
  const [accessError, setAccessError] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => {
      void previewEffectiveAccess({
        connectivity: {
          mode: connectivityMode,
          hosts: connectivityHosts
            .split('\n')
            .map((h) => h.trim())
            .filter(Boolean),
        },
        connectors,
        environments,
      }).then((result) => {
        setEffectiveAccess(result.access);
        setAccessError(result.error);
      });
    }, PREVIEW_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [connectivityMode, connectivityHosts, connectors, environments]);

  // ── Dirty check ─────────────────────────────────────────────────────────────
  // What differs from the saved agent, in the words the dialog asks about.
  const changes = [
    !sameText(name, savedBaseline.name) && 'the display name',
    !sameText(description, savedBaseline.description) && 'the description',
    framework !== savedBaseline.framework && 'the framework',
    !sameText(systemPrompt, savedBaseline.systemPrompt) && 'the instructions',
    modelId !== savedBaseline.modelId && 'the model',
    reasoningEffort !== savedBaseline.reasoningEffort && 'the effort',
    runModelChoice !== savedBaseline.runModelChoice && 'who may choose the model',
    sortedJson(mcpTools) !== sortedJson(savedBaseline.mcpTools) && 'the tools',
    normalizeConnectors(connectors) !== normalizeConnectors(savedBaseline.connectors) &&
      'the connections',
    (connectivityMode !== savedBaseline.connectivityMode ||
      connectivityHosts !== savedBaseline.connectivityHosts) &&
      'the network access',
    environmentsKey(environments) !== environmentsKey(savedBaseline.environments) &&
      'the environments',
    sortedJson(bundles) !== sortedJson(savedBaseline.bundles) && 'the skills',
    repositoryContent !== savedBaseline.repositoryContent && 'the repository setting',
    maxConcurrentRuns !== savedBaseline.maxConcurrentRuns && 'the capacity',
    idleTimeoutSecs !== savedBaseline.idleTimeoutSecs && 'the idle timeout',
    JSON.stringify(loopGuardrails) !== JSON.stringify(savedBaseline.loopGuardrails) &&
      'the loop limits',
    !sameAgentBudget(budgets, savedBaseline.budgets) && 'the agent budget',
    !sameRunBudget(budgets, savedBaseline.budgets) && 'the run budget',
  ].filter((change): change is string => change !== false);
  const isDirty = changes.length > 0;
  const lostAccess = removesAccess(
    savedBaseline,
    { mcpTools, connectors, connectivityMode, connectivityHosts, environments },
    environmentCatalogue.data,
  );

  // ── Save: one PATCH, one re-provision ───────────────────────────────────────
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  // The section holding the value the save was refused for, when the console knows it.
  const [saveErrorSection, setSaveErrorSection] = useState<
    'identity' | 'behaviour' | 'guardrails' | 'tools' | null
  >(null);
  // The version that the agent's gate held back, and what a comparison said of it, if one did. Another
  // version is asked about anew.
  const [held, setHeld] = useState<{ version: string; verdict: TrialVerdict } | null>(null);
  const version = JSON.stringify([framework, systemPrompt, modelId, reasoningEffort]);
  const untried = held?.version === version ? held.verdict : null;
  const [untriedReason, setUntriedReason] = useState('');
  const [saveSuccess, setSaveSuccess] = useState(false);
  const saveSuccessTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  /** Saves every change. False when nothing was saved, with the reason in `saveError`. */
  const handleSave = useCallback(async (): Promise<boolean> => {
    if (!agent) return false;
    setSaveErrorSection(null);
    const nameProblem = nameError(name);
    if (nameProblem) {
      setSaveSuccess(false);
      setSaveError(nameProblem);
      setSaveErrorSection('identity');
      return false;
    }
    const accessProblem = connectorProblem(connectors);
    if (accessProblem) {
      setSaveSuccess(false);
      setSaveError(accessProblem);
      setSaveErrorSection('tools');
      return false;
    }
    // A change of framework took the model away, and the agent had one.
    if (!modelId && savedBaseline.modelId) {
      setSaveSuccess(false);
      setSaveError(`Choose a model for ${FRAMEWORK_LABELS[framework] ?? framework}.`);
      setSaveErrorSection('behaviour');
      return false;
    }
    const capacityProblem = capacityError(maxConcurrentRuns);
    if (capacityProblem) {
      setSaveSuccess(false);
      setSaveError(capacityProblem);
      setSaveErrorSection('guardrails');
      return false;
    }
    const budgetErrors = agentBudgetErrors(budgets);
    const budgetError = budgetErrors.agentBudget ?? budgetErrors.runBudget;
    if (budgetError) {
      setSaveSuccess(false);
      setSaveError(budgetError);
      setSaveErrorSection('guardrails');
      return false;
    }
    const idleError = idleTimeoutOn ? idleTimeoutError(idleTimeoutInput) : undefined;
    if (idleError) {
      setSaveSuccess(false);
      setSaveError(idleError);
      setSaveErrorSection('guardrails');
      return false;
    }
    const loopErrors = loopGuardrailErrors(loopGuardrails);
    if (Object.keys(loopErrors).length > 0) {
      setSaveSuccess(false);
      setSaveError(loopErrors.repeatedCall ?? loopErrors.waitRearm ?? null);
      setSaveErrorSection('guardrails');
      return false;
    }
    setSaving(true);
    setSaveError(null);
    setSaveSuccess(false);
    const trimmedName = name.trim();
    const trimmedDescription = description.trim();
    const trimmedSystemPrompt = systemPrompt.trim();
    const hosts = connectivityHosts
      .split('\n')
      .map((h) => h.trim())
      .filter(Boolean);
    // Budget: omit = unchanged; both limits zero = remove (see UpdateAgentTypeRequest).
    const budgetChanged =
      !sameAgentBudget(budgets, savedBaseline.budgets) ||
      !sameRunBudget(budgets, savedBaseline.budgets);
    const request: UpdateAgentTypeRequest = {
      name: trimmedName,
      description: trimmedDescription,
      framework,
      system_prompt: trimmedSystemPrompt,
      max_concurrent_runs: Number(maxConcurrentRuns),
      // Sent only when changed: zero returns to the platform default.
      ...(idleTimeoutSecs !== savedBaseline.idleTimeoutSecs
        ? { idle_timeout_secs: Number(idleTimeoutSecs) }
        : {}),
      guardrails: loopGuardrailsPayload(loopGuardrails),
      model_id: modelId,
      reasoning_effort: reasoningEffort,
      ...(runModelChoice !== savedBaseline.runModelChoice
        ? { run_model_choice: runModelChoice }
        : {}),
      mcp_tools: mcpTools,
      connectors,
      connectivity: { mode: connectivityMode, hosts },
      environments,
      // Sent only when changed: keelgate-agents checks each added slug against skills-service.
      ...(sortedJson(bundles) !== sortedJson(savedBaseline.bundles) ? { bundles } : {}),
      // Null returns the agent to the organization's default.
      ...(repositoryContent !== savedBaseline.repositoryContent
        ? { repository_content: repositoryContent }
        : {}),
      ...(budgetChanged
        ? {
            budget: { limit_usd: 0, per_run_limit_usd: 0, ...agentBudgetPayload(budgets) },
          }
        : {}),
      ...(untried !== null && untriedReason.trim() ? { untried_reason: untriedReason.trim() } : {}),
    };
    if (propose) {
      setSaving(false);
      // A field that nobody touched is not written again, since the form trims texts.
      const same: Partial<Record<keyof UpdateAgentTypeRequest, boolean>> = {
        name: sameText(name, savedBaseline.name),
        description: sameText(description, savedBaseline.description),
        system_prompt: sameText(systemPrompt, savedBaseline.systemPrompt),
        model_id: modelId === savedBaseline.modelId,
        guardrails: JSON.stringify(loopGuardrails) === JSON.stringify(savedBaseline.loopGuardrails),
        mcp_tools: sortedJson(mcpTools) === sortedJson(savedBaseline.mcpTools),
        connectors:
          normalizeConnectors(connectors) === normalizeConnectors(savedBaseline.connectors),
        connectivity:
          connectivityMode === savedBaseline.connectivityMode &&
          connectivityHosts === savedBaseline.connectivityHosts,
        environments: environmentsKey(environments) === environmentsKey(savedBaseline.environments),
      };
      propose(
        Object.fromEntries(
          Object.entries(request).filter(([key]) => !same[key as keyof UpdateAgentTypeRequest]),
        ),
      );
      return false;
    }
    const result = await updateAgentType(agent.id, request);
    setSaving(false);
    setHeld(result.untried === undefined ? null : { version, verdict: result.untried });
    // The footer asks for a reason then, in place of the error.
    if (result.untried !== undefined) return false;
    if (result.error) {
      setSaveError(result.error);
      return false;
    }
    // The PATCH response carries neither the caller's access flags nor the budget, so the page's copy
    // comes from a fresh read. If that fails, keep what the page already knew.
    const fresh = await fetchAgentDetail(agent.id);
    const saved = fresh.agentType ?? result.agentType;
    if (saved) {
      applyAgent(
        fresh.agentType
          ? saved
          : {
              ...saved,
              canRun: agent.canRun,
              canEdit: agent.canEdit,
              canDelete: agent.canDelete,
              budget: saved.budget ?? agent.budget,
            },
      );
    }
    setSavedBaseline({
      name: trimmedName,
      description: trimmedDescription,
      framework,
      systemPrompt: trimmedSystemPrompt,
      modelId,
      reasoningEffort,
      runModelChoice,
      mcpTools,
      connectors,
      connectivityMode,
      connectivityHosts,
      environments,
      bundles,
      repositoryContent,
      maxConcurrentRuns,
      idleTimeoutSecs,
      loopGuardrails,
      budgets,
    });
    setUntriedReason('');
    setSaveSuccess(true);
    if (saveSuccessTimerRef.current) clearTimeout(saveSuccessTimerRef.current);
    saveSuccessTimerRef.current = setTimeout(() => setSaveSuccess(false), 2000);
    return true;
  }, [
    propose,
    agent,
    name,
    description,
    framework,
    systemPrompt,
    modelId,
    reasoningEffort,
    runModelChoice,
    mcpTools,
    connectors,
    connectivityMode,
    connectivityHosts,
    environments,
    bundles,
    repositoryContent,
    maxConcurrentRuns,
    idleTimeoutOn,
    idleTimeoutInput,
    idleTimeoutSecs,
    loopGuardrails,
    budgets,
    savedBaseline,
    version,
    untried,
    untriedReason,
    applyAgent,
  ]);

  /** Takes away a model the new framework does not run on. The saved framework gets its model back. */
  const chooseFramework = useCallback(
    (next: AgentFramework) => {
      setFramework(next);
      if (next === savedBaseline.framework && !modelId) setModelId(savedBaseline.modelId);
      const model = models.find((m) => m.id === modelId);
      if (next !== savedBaseline.framework && model && !runsOn(model, next)) setModelId('');
    },
    [models, modelId, savedBaseline.framework, savedBaseline.modelId],
  );

  const handleDiscard = useCallback(() => {
    setName(savedBaseline.name);
    setDescription(savedBaseline.description);
    setFramework(savedBaseline.framework);
    setSystemPrompt(savedBaseline.systemPrompt);
    setModelId(savedBaseline.modelId);
    setReasoningEffort(savedBaseline.reasoningEffort);
    setRunModelChoice(savedBaseline.runModelChoice);
    setMcpTools(savedBaseline.mcpTools);
    setConnectors(savedBaseline.connectors);
    setConnectivityMode(savedBaseline.connectivityMode);
    setConnectivityHosts(savedBaseline.connectivityHosts);
    setEnvironments(savedBaseline.environments);
    setBundles(savedBaseline.bundles);
    setRepositoryContent(savedBaseline.repositoryContent);
    setMaxConcurrentRuns(savedBaseline.maxConcurrentRuns);
    setIdleTimeoutOn(savedBaseline.idleTimeoutSecs !== null);
    setIdleTimeoutInput(savedBaseline.idleTimeoutSecs ?? String(DEFAULT_IDLE_TIMEOUT_SECS));
    setLoopGuardrails(savedBaseline.loopGuardrails);
    setBudgets(savedBaseline.budgets);
    setSaveError(null);
    setSaveErrorSection(null);
    setHeld(null);
    setUntriedReason('');
  }, [savedBaseline]);

  // ── Delete (Danger zone section) ────────────────────────────────────────────
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const handleDelete = useCallback(async () => {
    setDeleting(true);
    setDeleteError(null);
    const ok = await deleteAgent();
    setDeleting(false);
    if (!ok) {
      setDeleteError('Failed to delete agent. Please try again.');
      return;
    }
    setDeleteOpen(false);
    router.push(APP_ROUTES.agents.list);
  }, [deleteAgent, router]);

  return {
    agent: agent as AgentTypeRow | null,
    // fields
    name,
    setName,
    description,
    setDescription,
    framework,
    setFramework: chooseFramework,
    systemPrompt,
    setSystemPrompt,
    modelId,
    setModelId,
    reasoningEffort,
    setReasoningEffort,
    savedReasoningEffort: savedBaseline.reasoningEffort,
    runModelChoice,
    setRunModelChoice,
    mcpTools,
    setMcpTools,
    connectors,
    setConnectors,
    connectivityMode,
    setConnectivityMode,
    connectivityHosts,
    setConnectivityHosts,
    environments,
    setEnvironments,
    bundles,
    setBundles,
    repositoryContent,
    setRepositoryContent,
    maxConcurrentRuns,
    setMaxConcurrentRuns,
    idleTimeoutOn,
    setIdleTimeoutOn,
    idleTimeoutInput,
    setIdleTimeoutInput,
    loopGuardrails,
    setLoopGuardrail,
    budgets,
    setBudget,
    // catalogues
    models,
    modelsError,
    reloadModels,
    availableConnections,
    connectionsError,
    mcpServers,
    mcpCatalog,
    mcpError,
    mcpLoaded,
    environmentCatalogue,
    bundleCatalogue,
    // effective access
    effectiveAccess,
    accessError,
    // save lifecycle
    isDirty,
    changes,
    removesAccess: lostAccess,
    saving,
    saveError,
    saveErrorSection,
    untried,
    untriedReason,
    setUntriedReason,
    saveSuccess,
    handleSave,
    handleDiscard,
    // delete
    deleteOpen,
    setDeleteOpen,
    deleting,
    deleteError,
    handleDelete,
  };
}
