'use client';

// FeatureStateShape upgrade contract: when this feature graduates to Zustand,
// the store's state + actions must satisfy the AgentBuilderStateShape interface.
//
// The agent builder's state machine:
// owns the draft lifecycle, the step navigation, per-step validity,
// per-catalogue load status, and submission. Step components consume this via
// AgentBuilderProvider and never fetch.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { hasScopeCovering } from '@keelgate/lib/permissions';
import { deriveSlug, slugInput } from '@keelgate/lib/slug';
import { usePermissions } from '../../_components/permissions-provider';
import { GENERAL_FACTORY } from '@keelgate/shared/api';
import type {
  AgentEnvironment,
  AgentFramework,
  AgentIdentityMode,
  AgentTypeDraft,
  ConnectionCatalogEntry,
  Connector,
  ConnectivityMode,
  CreateAgentTypeRequest,
  Environment,
  Factory,
  McpCatalogTool,
  McpServer,
  ModelObject,
  ReasoningEffort,
  RunModelChoice,
  SkillBundle,
} from '@keelgate/shared/api';
import { effortForModel } from '@keelgate/shared/reasoning-effort';
import { connectorProblem } from '@keelgate/lib/connectors';
import {
  createAgentType,
  createDraft,
  deleteDraft,
  fetchConnections,
  fetchDraft,
  fetchEnvironments,
  fetchMcpCatalogue,
  fetchModels,
  updateDraft,
} from '../_services/agents-api';
import {
  agentBudgetErrors,
  agentBudgetPayload,
  agentBudgetValues,
  type AgentBudgetValues,
} from '../_lib/budgets';
import {
  DEFAULT_IDLE_TIMEOUT_SECS,
  DEFAULT_MAX_CONCURRENT_RUNS,
  capacityError,
  idleTimeoutError,
  loopGuardrailErrors,
  loopGuardrailsPayload,
  loopGuardrailValues,
  type AgentTypeRow,
  type LoopGuardrailValues,
} from '../_types';
import { listFactories } from '../../factories/_services/factories-api';
import { mayWriteAgents, placeForAgents } from '../../factories/_lib/factory-words';
import { useBundleCatalogue } from './use-bundle-catalogue';

// ── Types ─────────────────────────────────────────────────────────────────────

export type LoadStatus = 'idle' | 'loading' | 'success' | 'error';
export type SaveStatus = 'unsaved' | 'saving' | 'saved' | 'error';

export const BUILDER_STEPS = [
  { key: 'identity', title: 'Identity', icon: 'user' },
  { key: 'behaviour', title: 'Behaviour', icon: 'bot' },
  { key: 'skills', title: 'Skills and plugins', icon: 'library' },
  {
    key: 'tools',
    title: 'Tools & access',
    icon: 'wrench',
  },
  { key: 'guardrails', title: 'Guardrails', icon: 'shield' },
  {
    key: 'review',
    title: 'Review & create',
    icon: 'rocket',
  },
] as const;

export interface BuilderFields extends LoopGuardrailValues, AgentBudgetValues {
  /** The factory it is made in. */
  factoryId: string;
  name: string;
  slug: string;
  slugEdited: boolean;
  description: string;
  /** Immutable after creation: who the agent acts as (autonomous | delegated). */
  identityMode: AgentIdentityMode;
  systemPrompt: string;
  framework: AgentFramework;
  modelId: string;
  /** `''` is the model's default. */
  reasoningEffort: ReasoningEffort | '';
  /** Whether people may choose the model and effort of one run. */
  runModelChoice: RunModelChoice;
  /** Slugs of the skill bundles to assign. */
  bundles: string[];
  repositoryContent: boolean | null;
  mcpTools: string[];
  connectors: Connector[];
  connectivityMode: ConnectivityMode;
  /** Textarea form — one host per line. */
  connectivityHosts: string;
  /** Attached environments. One is the default. Empty means the keelgate base image. */
  environments: AgentEnvironment[];
  capacityOn: boolean;
  capacity: string;
  idleTimeoutOn: boolean;
  idleTimeoutSecs: string;
}

type CatalogueName = 'models' | 'connections' | 'mcp' | 'environments' | 'bundles' | 'factories';

export interface BuilderCatalogues {
  models: ModelObject[];
  connections: ConnectionCatalogEntry[];
  mcpServers: McpServer[];
  mcpCatalog: McpCatalogTool[];
  environments: Environment[];
  bundles: SkillBundle[];
  /** Every factory, those of repositories too, which take no agent here. */
  factories: Factory[];
  status: Record<CatalogueName, LoadStatus>;
  errors: Partial<Record<CatalogueName, string>>;
}

/**
 * Mode-qualified agent-type create permissions, resolved from the session's
 * effective scope set with the prefix-covers hierarchy (agents:types:write
 * covers both children). Until `loaded`, both modes read as permitted; the
 * backend's service-layer check is authoritative either way.
 */
export interface IdentityModeAccess {
  loaded: boolean;
  /** May create autonomous agent types (agents:types:autonomous:write). */
  autonomous: boolean;
  /** May create delegated agent types (agents:types:delegated:write). */
  delegated: boolean;
}

export interface AgentBuilderStateShape {
  step: number;
  maxVisited: number;
  fields: BuilderFields;
  catalogues: BuilderCatalogues;
  /** Reads the models again, after a read that failed. */
  reloadModels: () => Promise<void>;
  identityModeAccess: IdentityModeAccess;
  /** Whether the agent may be made in General. */
  mayGeneral: boolean;
  draftId: string | null;
  /** Why the draft to resume did not load, until it is read again. */
  draftError: string | null;
  reloadDraft: () => void;
  saveStatus: SaveStatus;
  submitting: boolean;
  submitError: string | null;
  created: AgentTypeRow | null;
  stepValid: boolean;
  stepHint: string | undefined;
  createBlockers: string[];
  setField: <K extends keyof BuilderFields>(key: K, value: BuilderFields[K]) => void;
  setName: (name: string) => void;
  setSlug: (slug: string) => void;
  normaliseSlug: () => void;
  goTo: (step: number) => void;
  next: () => void;
  back: () => void;
  saveNow: () => void;
  submit: () => Promise<void>;
}

const EMPTY_FIELDS: BuilderFields = {
  factoryId: GENERAL_FACTORY,
  name: '',
  slug: '',
  slugEdited: false,
  description: '',
  identityMode: 'autonomous',
  systemPrompt: '',
  framework: 'claude-code',
  modelId: '',
  reasoningEffort: '',
  runModelChoice: 'allowed',
  bundles: [],
  repositoryContent: null,
  mcpTools: [],
  connectors: [],
  connectivityMode: 'none',
  connectivityHosts: '',
  environments: [],
  ...agentBudgetValues(null),
  capacityOn: false,
  capacity: String(DEFAULT_MAX_CONCURRENT_RUNS),
  idleTimeoutOn: false,
  idleTimeoutSecs: String(DEFAULT_IDLE_TIMEOUT_SECS),
  ...loopGuardrailValues(undefined),
};

/** The draft payload: a partial create request plus builder-only resume state. */
type DraftPayload = Partial<CreateAgentTypeRequest> & {
  _builder?: {
    step?: number;
    /** As typed: an amount that is not a number yet has no place in `budget`. */
    budgets?: AgentBudgetValues;
  };
};

/**
 * The API's agent slug rule. The slug is part of names and addresses, so
 * it is a DNS-1035 label. It stops at 52 characters, the API's limit
 * (maxAgentSlugLength in backend/internal/agents/agent_type_service.go).
 */
export const AGENT_SLUG_RULE =
  'Use lowercase letters, digits and hyphens. Start with a letter, end with a letter or digit, and keep it to 52 characters or fewer.';
export const SLUG_RE = /^[a-z]([a-z0-9-]{0,50}[a-z0-9])?$/;
export const AGENT_SLUG_MAX_LENGTH = 52;

/** The slug field's value as someone types it, cut to the agent limit. */
export function agentSlugInput(value: string): string {
  return slugInput(value).slice(0, AGENT_SLUG_MAX_LENGTH);
}

// ── Payload mapping ───────────────────────────────────────────────────────────

function toPayload(fields: BuilderFields, step: number): DraftPayload {
  const hosts = fields.connectivityHosts
    .split('\n')
    .map((h) => h.trim())
    .filter(Boolean);
  const payload: DraftPayload = {
    factory_id: fields.factoryId,
    name: fields.name,
    slug: fields.slug,
    description: fields.description || undefined,
    identity_mode: fields.identityMode,
    system_prompt: fields.systemPrompt || undefined,
    framework: fields.framework,
    model_id: fields.modelId || undefined,
    reasoning_effort: fields.reasoningEffort || undefined,
    // Left out, the API takes "allowed".
    run_model_choice: fields.runModelChoice === 'fixed' ? 'fixed' : undefined,
    bundles: fields.bundles,
    // Left out, the agent takes the organization's default.
    repository_content: fields.repositoryContent ?? undefined,
    mcp_tools: fields.mcpTools,
    connectors: fields.connectors,
    connectivity: { mode: fields.connectivityMode, hosts },
    environments: fields.environments,
    _builder: {
      step,
      budgets: {
        agentBudgetOn: fields.agentBudgetOn,
        agentBudgetUsd: fields.agentBudgetUsd,
        agentBudgetCadence: fields.agentBudgetCadence,
        runBudgetOn: fields.runBudgetOn,
        runBudgetUsd: fields.runBudgetUsd,
      },
    },
  };
  const budget = agentBudgetPayload(fields);
  if (budget) payload.budget = budget;
  if (fields.capacityOn && Number(fields.capacity) > 0) {
    payload.max_concurrent_runs = Number(fields.capacity);
  }
  if (fields.idleTimeoutOn && Number(fields.idleTimeoutSecs) > 0) {
    payload.idle_timeout_secs = Number(fields.idleTimeoutSecs);
  }
  const guardrails = loopGuardrailsPayload(fields);
  if (Object.keys(guardrails).length > 0) payload.guardrails = guardrails;
  return payload;
}

function fromPayload(payload: DraftPayload): { fields: BuilderFields; step: number } {
  const fields: BuilderFields = {
    ...EMPTY_FIELDS,
    factoryId: payload.factory_id || GENERAL_FACTORY,
    name: payload.name ?? '',
    slug: payload.slug ?? '',
    slugEdited: (payload.slug ?? '') !== deriveSlug(payload.name ?? '', AGENT_SLUG_MAX_LENGTH),
    description: payload.description ?? '',
    identityMode: payload.identity_mode ?? 'autonomous',
    systemPrompt: payload.system_prompt ?? '',
    framework: payload.framework ?? 'claude-code',
    modelId: payload.model_id ?? '',
    reasoningEffort: payload.reasoning_effort ?? '',
    runModelChoice: payload.run_model_choice ?? 'allowed',
    bundles: payload.bundles ?? [],
    repositoryContent: payload.repository_content ?? null,
    mcpTools: payload.mcp_tools ?? [],
    connectors: payload.connectors ?? [],
    connectivityMode: payload.connectivity?.mode ?? 'none',
    connectivityHosts: (payload.connectivity?.hosts ?? []).join('\n'),
    environments: payload.environments ?? [],
    ...(payload._builder?.budgets ?? agentBudgetValues(payload.budget)),
    capacityOn: (payload.max_concurrent_runs ?? 0) > 0,
    capacity: payload.max_concurrent_runs
      ? String(payload.max_concurrent_runs)
      : String(DEFAULT_MAX_CONCURRENT_RUNS),
    idleTimeoutOn: (payload.idle_timeout_secs ?? 0) > 0,
    idleTimeoutSecs: String(payload.idle_timeout_secs || DEFAULT_IDLE_TIMEOUT_SECS),
    ...loopGuardrailValues(payload.guardrails),
  };
  const step = Math.min(Math.max(payload._builder?.step ?? 0, 0), BUILDER_STEPS.length - 1);
  return { fields, step };
}

// ── Hook ──────────────────────────────────────────────────────────────────────

const SAVE_DEBOUNCE_MS = 800;
// The debounce re-arms on every change, so steady activity would postpone the
// save forever. The deadline is a non-resetting cap: the first change arms it,
// and it flushes regardless of further typing.
const SAVE_DEADLINE_MS = 2500;

// The hook lives inside AgentBuilderHost, which is mounted only while the
// builder is open — mount is open, unmount is reset.
export function useAgentBuilder(params: {
  /** null = fresh builder; an id = resume that draft. */
  initialDraftId: string | null;
  /** The factory a fresh builder is opened from. */
  factoryId?: string | null;
}): AgentBuilderStateShape {
  const { initialDraftId, factoryId } = params;

  const [fields, setFields] = useState<BuilderFields>(() => ({
    ...EMPTY_FIELDS,
    ...(factoryId && { factoryId }),
  }));
  const [step, setStep] = useState(0);
  const [maxVisited, setMaxVisited] = useState(0);
  const [draftId, setDraftId] = useState<string | null>(null);
  const [draftError, setDraftError] = useState<string | null>(null);
  const [draftReads, setDraftReads] = useState(0);
  const [saveStatus, setSaveStatus] = useState<SaveStatus>('unsaved');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [created, setCreated] = useState<AgentTypeRow | null>(null);
  const [catalogues, setCatalogues] = useState<BuilderCatalogues>({
    models: [],
    connections: [],
    mcpServers: [],
    mcpCatalog: [],
    environments: [],
    bundles: [],
    factories: [],
    // Mount is open: the catalogues start loading immediately, so the
    // initial status is 'loading' rather than set from inside the effect.
    status: {
      models: 'loading',
      connections: 'loading',
      mcp: 'loading',
      environments: 'loading',
      bundles: 'loading',
      factories: 'loading',
    },
    errors: {},
  });

  // ── Identity-mode create permissions ───────────────────────────────────────
  // Resolved from the session scope set the app already loads (the
  // PermissionsProvider caches the policy authorization API's effective-scope
  // projection). Coverage uses the prefix-covers hierarchy, never string
  // equality: agents:types:write covers both mode-qualified children.
  const { scopes: sessionScopes, loaded: scopesLoaded } = usePermissions();
  const wide = useMemo(
    () => ({
      autonomous: hasScopeCovering(sessionScopes, 'agents:types:autonomous:write'),
      delegated: hasScopeCovering(sessionScopes, 'agents:types:delegated:write'),
    }),
    [sessionScopes],
  );
  const mayGeneral = !scopesLoaded || wide.autonomous || wide.delegated;

  // A right in one factory writes agents there alone. Until the factories are read, what it allows is not known.
  const factoriesRead = catalogues.status.factories === 'success';
  const factoryIdNow = useMemo(
    () =>
      factoriesRead && scopesLoaded
        ? placeForAgents(catalogues.factories, fields.factoryId, mayGeneral)
        : fields.factoryId,
    [factoriesRead, scopesLoaded, catalogues.factories, fields.factoryId, mayGeneral],
  );
  const identityModeAccess = useMemo<IdentityModeAccess>(() => {
    const factory = catalogues.factories.find((f) => f.id === factoryIdNow);
    const loaded = scopesLoaded && (factoriesRead || (wide.autonomous && wide.delegated));
    const may = (mode: AgentIdentityMode) =>
      !loaded || wide[mode] || (factory !== undefined && mayWriteAgents(factory, mode));
    return { loaded, autonomous: may('autonomous'), delegated: may('delegated') };
  }, [scopesLoaded, factoriesRead, wide, catalogues.factories, factoryIdNow]);

  // Derived, not stored: when the selected identity mode is one the caller
  // cannot create but the other mode is available, the selection resolves to
  // the available mode. This turns the static autonomous default into
  // "delegated by default" for delegated-only creators (and mirror-image),
  // including a resumed draft whose stored mode the caller cannot create.
  // When neither mode is available the selection stands: the identity step
  // disables both cards and the server refuses. The resolved fields feed the
  // UI, the draft saver, and submission alike.
  const modeFields = useMemo<BuilderFields>(() => {
    if (!identityModeAccess.loaded) return fields;
    if (
      fields.identityMode === 'autonomous' &&
      !identityModeAccess.autonomous &&
      identityModeAccess.delegated
    ) {
      return { ...fields, identityMode: 'delegated' };
    }
    if (
      fields.identityMode === 'delegated' &&
      !identityModeAccess.delegated &&
      identityModeAccess.autonomous
    ) {
      return { ...fields, identityMode: 'autonomous' };
    }
    return fields;
  }, [fields, identityModeAccess]);

  // A resumed draft may name a level its model no longer takes, or a factory that is gone. Nothing offers them, so they
  // are not sent.
  const resolvedFields = useMemo<BuilderFields>(() => {
    let known = modeFields;
    if (known.factoryId !== factoryIdNow) known = { ...known, factoryId: factoryIdNow };
    const model = catalogues.models.find((m) => m.id === known.modelId);
    if (!model) return known;
    const { effort, dropped } = effortForModel(known.reasoningEffort, model);
    return dropped ? { ...known, reasoningEffort: effort } : known;
  }, [modeFields, catalogues.models, factoryIdNow]);

  // Refs the debounced saver reads without re-arming on every keystroke.
  // Synced on commit — the debounce fires long after, so it always sees the
  // latest committed values.
  const fieldsRef = useRef(resolvedFields);
  const stepRef = useRef(step);
  const draftIdRef = useRef(draftId);
  useEffect(() => {
    fieldsRef.current = resolvedFields;
    stepRef.current = step;
    draftIdRef.current = draftId;
  });
  const dirtyRef = useRef(false);
  // The write in flight, and whether the draft takes no more of them: submit sets it, since a write
  // that lands after the draft is deleted fails.
  const savingRef = useRef<Promise<void> | null>(null);
  const closedRef = useRef(false);
  const saveTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const deadlineTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const loadedRef = useRef(false);

  const reloadModels = useCallback(
    () =>
      fetchModels().then(({ data, error }) =>
        setCatalogues((c) => ({
          ...c,
          models: data,
          status: { ...c.status, models: error ? 'error' : 'success' },
          errors: { ...c.errors, models: error ?? undefined },
        })),
      ),
    [],
  );

  // ── Catalogue load, once per mount ─────────────────────────────────────────
  useEffect(() => {
    if (loadedRef.current) return;
    loadedRef.current = true;
    void reloadModels();
    void fetchConnections().then(({ data, error }) =>
      setCatalogues((c) => ({
        ...c,
        connections: data,
        status: { ...c.status, connections: error ? 'error' : 'success' },
        errors: { ...c.errors, connections: error ?? undefined },
      })),
    );
    void fetchMcpCatalogue().then(({ data, error }) =>
      setCatalogues((c) => ({
        ...c,
        mcpServers: data.servers,
        mcpCatalog: data.catalog,
        status: { ...c.status, mcp: error ? 'error' : 'success' },
        errors: { ...c.errors, mcp: error ?? undefined },
      })),
    );
    void fetchEnvironments().then(({ data, error }) =>
      setCatalogues((c) => ({
        ...c,
        environments: data,
        status: { ...c.status, environments: error ? 'error' : 'success' },
        errors: { ...c.errors, environments: error ?? undefined },
      })),
    );
    void listFactories().then((res) =>
      setCatalogues((c) => ({
        ...c,
        factories: res.ok ? res.data.factories : [],
        status: { ...c.status, factories: res.ok ? 'success' : 'error' },
        errors: { ...c.errors, factories: res.ok ? undefined : res.message },
      })),
    );
  }, [reloadModels]);

  useBundleCatalogue(({ data, error }) => {
    setCatalogues((c) => ({
      ...c,
      bundles: data,
      status: { ...c.status, bundles: error ? 'error' : 'success' },
      errors: { ...c.errors, bundles: error ?? undefined },
    }));
  });

  // ── Draft resume ───────────────────────────────────────────────────────────
  // Guarded by draftId state: once the builder owns a draft (created or
  // resumed), a later prop change (URL adopting the id) must not refetch.
  useEffect(() => {
    if (!initialDraftId || draftId) return;
    let cancelled = false;
    void fetchDraft(initialDraftId).then(({ draft, error }) => {
      if (cancelled) return;
      if (!draft) {
        setDraftError(error ?? 'The draft could not be read.');
        return;
      }
      const { fields: restored, step: restoredStep } = fromPayload(draft.payload as DraftPayload);
      setFields(restored);
      setStep(restoredStep);
      setMaxVisited(restoredStep);
      setDraftId(draft.id);
      setSaveStatus('saved');
    });
    return () => {
      cancelled = true;
    };
  }, [initialDraftId, draftId, draftReads]);
  const reloadDraft = useCallback(() => {
    setDraftError(null);
    setDraftReads((n) => n + 1);
  }, []);

  // ── Debounced draft persistence ────────────────────────────────────────────
  const write = useCallback(async () => {
    if (deadlineTimer.current) {
      clearTimeout(deadlineTimer.current);
      deadlineTimer.current = null;
    }
    // Loop: changes that land while a write is in flight re-dirty the draft,
    // so keep writing until a pass completes with nothing new.
    while (dirtyRef.current && !closedRef.current) {
      dirtyRef.current = false;
      setSaveStatus('saving');
      const payload = toPayload(fieldsRef.current, stepRef.current);
      let result: { draft: AgentTypeDraft | null; error: string | null };
      if (draftIdRef.current) {
        result = await updateDraft(draftIdRef.current, payload);
      } else {
        result = await createDraft(payload);
        if (result.draft) {
          // The modal watches draftId and adopts it into the URL (?agent={id}).
          draftIdRef.current = result.draft.id;
          setDraftId(result.draft.id);
        }
      }
      if (result.error) {
        dirtyRef.current = true;
        setSaveStatus('error');
        return;
      }
    }
    setSaveStatus(dirtyRef.current ? 'unsaved' : 'saved');
  }, []);

  const flush = useCallback(() => {
    if (savingRef.current || closedRef.current || !dirtyRef.current) return;
    savingRef.current = write().finally(() => {
      savingRef.current = null;
    });
  }, [write]);

  const disarm = useCallback(() => {
    if (saveTimer.current) clearTimeout(saveTimer.current);
    if (deadlineTimer.current) clearTimeout(deadlineTimer.current);
    deadlineTimer.current = null;
  }, []);

  const scheduleSave = useCallback(() => {
    dirtyRef.current = true;
    setSaveStatus('unsaved');
    if (closedRef.current) return;
    if (saveTimer.current) clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(flush, SAVE_DEBOUNCE_MS);
    if (!deadlineTimer.current) {
      deadlineTimer.current = setTimeout(() => {
        deadlineTimer.current = null;
        flush();
      }, SAVE_DEADLINE_MS);
    }
  }, [flush]);

  useEffect(() => disarm, [disarm]);

  // A hard reload or tab close can land inside the debounce window and lose
  // the last change. pagehide fires in time for a keepalive request, which
  // outlives the page — but only for an existing draft (a create returns an id
  // nothing would receive).
  useEffect(() => {
    const flushOnHide = () => {
      if (closedRef.current || !dirtyRef.current || !draftIdRef.current) return;
      void fetch(ApiRoute.agentTypes.draft(draftIdRef.current), {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ payload: toPayload(fieldsRef.current, stepRef.current) }),
        keepalive: true,
      }).catch(() => undefined);
    };
    window.addEventListener('pagehide', flushOnHide);
    return () => window.removeEventListener('pagehide', flushOnHide);
  }, []);

  // ── Field setters ──────────────────────────────────────────────────────────
  const setField = useCallback(
    <K extends keyof BuilderFields>(key: K, value: BuilderFields[K]) => {
      setFields((f) => ({ ...f, [key]: value }));
      scheduleSave();
    },
    [scheduleSave],
  );

  const setName = useCallback(
    (name: string) => {
      setFields((f) => ({
        ...f,
        name,
        slug: f.slugEdited ? f.slug : deriveSlug(name, AGENT_SLUG_MAX_LENGTH),
      }));
      scheduleSave();
    },
    [scheduleSave],
  );

  const setSlug = useCallback(
    (slug: string) => {
      setFields((f) => ({ ...f, slug: agentSlugInput(slug), slugEdited: true }));
      scheduleSave();
    },
    [scheduleSave],
  );

  // Typing keeps leading and trailing hyphens; leaving the field trims them.
  const normaliseSlug = useCallback(() => {
    const slug = deriveSlug(fields.slug, AGENT_SLUG_MAX_LENGTH);
    if (slug === fields.slug) return;
    setFields((f) => ({ ...f, slug }));
    scheduleSave();
  }, [fields.slug, scheduleSave]);

  // ── Navigation + validity ──────────────────────────────────────────────────
  const stepValid = useMemo(() => {
    if (step === 0) {
      return fields.name.trim().length > 1 && SLUG_RE.test(fields.slug);
    }
    return true;
  }, [step, fields.name, fields.slug]);

  const stepHint = useMemo((): string | undefined => {
    if (step === 0) {
      if (fields.name.trim().length <= 1) return 'Enter a display name of at least two characters.';
      if (!SLUG_RE.test(fields.slug)) return AGENT_SLUG_RULE;
    }
    if (step === 1) {
      if (!fields.modelId) return 'Choose a model before continuing.';
      if (!fields.systemPrompt.trim()) return 'Add system instructions before continuing.';
    }
    if (step === 3) return connectorProblem(fields.connectors);
    return undefined;
  }, [step, fields.name, fields.slug, fields.modelId, fields.systemPrompt, fields.connectors]);

  const createBlockers = useMemo(() => {
    const blockers: string[] = [];
    if (!(fields.name.trim().length > 1)) blockers.push('Identity needs a display name.');
    if (!SLUG_RE.test(fields.slug)) blockers.push('Identity needs a valid slug.');
    if (!fields.modelId) blockers.push('Behaviour needs a model.');
    if (!fields.systemPrompt.trim()) blockers.push('Behaviour needs system instructions.');
    const access = connectorProblem(fields.connectors);
    if (access)
      blockers.push(`Tools & access: ${access.charAt(0).toLowerCase()}${access.slice(1)}`);
    const budgets = agentBudgetErrors(fields);
    if (budgets.agentBudget) blockers.push('Guardrails need a valid agent budget.');
    if (budgets.runBudget) blockers.push('Guardrails need a valid run budget.');
    if (Object.keys(loopGuardrailErrors(fields)).length > 0)
      blockers.push('Guardrails need valid loop thresholds.');
    if (fields.capacityOn && capacityError(fields.capacity))
      blockers.push('Guardrails need a valid capacity.');
    if (fields.idleTimeoutOn && idleTimeoutError(fields.idleTimeoutSecs))
      blockers.push('Guardrails need a valid idle timeout.');
    return blockers;
  }, [fields]);

  const goTo = useCallback(
    (target: number) => {
      const clamped = Math.min(Math.max(target, 0), BUILDER_STEPS.length - 1);
      if (clamped > maxVisited + 1) return;
      setStep(clamped);
      setMaxVisited((m) => Math.max(m, clamped));
      scheduleSave();
    },
    [maxVisited, scheduleSave],
  );

  const next = useCallback(() => {
    if (!stepValid) return;
    goTo(stepRef.current + 1);
  }, [stepValid, goTo]);

  const back = useCallback(() => goTo(stepRef.current - 1), [goTo]);

  // ── Submit ─────────────────────────────────────────────────────────────────
  const submit = useCallback(async () => {
    if (submitting || createBlockers.length > 0) return;
    setSubmitting(true);
    setSubmitError(null);
    closedRef.current = true;
    disarm();
    // A create in flight still names the draft to delete.
    await savingRef.current;
    const payload = toPayload(fieldsRef.current, stepRef.current);
    delete payload._builder;
    // A draft can name a bundle deleted since; the section cannot show it, so it is dropped here.
    if (catalogues.status.bundles === 'success') {
      payload.bundles = payload.bundles?.filter((slug) =>
        catalogues.bundles.some((b) => b.slug === slug),
      );
    }
    const { agentType, error } = await createAgentType(payload as CreateAgentTypeRequest);
    if (error || !agentType) {
      setSubmitting(false);
      setSubmitError(error ?? 'The agent could not be created.');
      closedRef.current = false;
      if (dirtyRef.current) scheduleSave();
      return;
    }
    if (draftIdRef.current) {
      // Best-effort: a lingering draft is reaped, and resuming it collides on
      // the now-taken slug with a clear error (ADR §4 Submission).
      void deleteDraft(draftIdRef.current);
    }
    setCreated(agentType);
    setSubmitting(false);
  }, [
    submitting,
    createBlockers,
    catalogues.status.bundles,
    catalogues.bundles,
    disarm,
    scheduleSave,
  ]);

  const saveNow = useCallback(() => {
    if (saveTimer.current) clearTimeout(saveTimer.current);
    flush();
  }, [flush]);

  return {
    step,
    maxVisited,
    fields: resolvedFields,
    catalogues,
    reloadModels,
    identityModeAccess,
    mayGeneral,
    draftId,
    draftError,
    reloadDraft,
    saveStatus,
    submitting,
    submitError,
    created,
    stepValid,
    stepHint,
    createBlockers,
    setField,
    setName,
    setSlug,
    normaliseSlug,
    goTo,
    next,
    back,
    saveNow,
    submit,
  };
}
