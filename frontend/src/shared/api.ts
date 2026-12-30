import type { AgentFramework } from './agent-frameworks';

// ── Shared API types ─────────────────────────────────────────────────────────
//
// These interfaces mirror Go backend JSON response shapes exactly.
// Field names match json tags — do not rename without updating the backend.

/** Where an item came from: the API, or a declarative resource (read-only here). */
export type ResourceSource = 'api' | 'declared';

export interface HealthResponse {
  status: string;
  /** Human-readable service name, e.g. "keelgate-identity". */
  service: string;
  timestamp: string;
}

// ── Inference Gateway — /v1/models ────────────────────────────────────────────

/**
 * Content type that a model can accept as input or produce as output.
 * Mirrors Go: inferencegw.Modality
 */
export type Modality = 'text' | 'image' | 'embedding' | 'audio' | 'video';

/**
 * Wire protocol used to call a chat model.
 * Mirrors Go: inferencegw.APIDialect
 */
export type APIDialect = 'openai' | 'anthropic' | 'responses';

/**
 * Endpoint family a model belongs to.
 * Mirrors Go: inferencegw.ModelCapability
 *
 * Three-layer taxonomy:
 *   ModelCapability — what endpoint family?    (chat, embedding, image, …)
 *   APIDialect      — which wire format?       (openai, anthropic) [chat only]
 *   Modality        — what physical I/O types? (text, image, embedding, …)
 */
export type ModelCapability =
  | 'chat' // POST /v1/chat/completions or /v1/messages
  | 'embedding' // POST /v1/embeddings (handler not yet active)
  | 'image' // POST /v1/images/generations (handler not yet active)
  | 'video' // async video generation (no standard endpoint yet)
  | 'rerank' // POST /v1/rerank (handler not yet active)
  | 'audio' // TTS / live audio (no standard endpoint yet)
  | 'decision'; // POST /v1/systemone

/**
 * How much a model thinks, lowest first.
 * Mirrors Go: effort.Level
 */
export type ReasoningEffort = 'low' | 'medium' | 'high' | 'xhigh' | 'max';

/** Effective per-million-token prices for a virtual model. */
export interface ModelObjectPricing {
  /** Effective per-1M token input cost (0 for free-tier; absent only when non_token_only). */
  effective_input_cost_per_1m?: number;
  /** Effective per-1M token output cost (0 for free-tier; absent only when non_token_only). */
  effective_output_cost_per_1m?: number;
  cache_read_cost_per_1m?: number;
  cache_write_cost_per_1m?: number;
  // Non-token dimensions — absent when zero:
  image_input_cost?: number;
  image_output_cost?: number;
  request_input_cost?: number;
  request_output_cost?: number;
  second_input_cost?: number;
  second_output_cost?: number;
  audio_input_cost_per_1m?: number;
  audio_output_cost_per_1m?: number;
  /**
   * True when the VM has no token-priced routes and pricing reflects
   * non-token dimensions only. Token cost fields will be absent.
   */
  non_token_only?: boolean;
}

/** Raw model object returned by the inference gateway. */
export interface ModelObject {
  id: string;
  object: string;
  created: number;
  owned_by: string;
  /** Canonical vendor/model-family identifier used for policy scope (e.g. "anthropic", "google", "meta"). */
  family: string;
  display_name: string;
  status: 'available' | 'unavailable';
  aliases: string[];
  input_modalities: Modality[];
  output_modalities: Modality[];
  /** Only populated for models with CapabilityChat. */
  dialects: APIDialect[];
  /** The harnesses whose agents run on the model, by its provider. */
  harnesses?: string[];
  /** Absent when the model has no capabilities: the gateway omits an empty list. */
  capabilities?: ModelCapability[];
  /** Effective pricing derived from the lowest-cost enabled route. Absent when no pricing data exists. */
  pricing?: ModelObjectPricing;
  /** The efforts the model takes, lowest first. Absent for a model that takes none. */
  reasoning_efforts?: ReasoningEffort[];
}

/** Top-level response from GET /v1/models. */
export interface ModelsListResponse {
  object: 'list';
  data: ModelObject[];
}

// ── Identity — /api/v1/identity/tokens ───────────────────────────────────────

/**
 * A Personal Access Token summary as returned by LIST.
 * The raw token value is never included — it is only returned once on creation.
 * Mirrors Go: identity.PATSummary
 */
export interface PAT {
  id: string;
  name: string;
  scopes: string[];
  expires_at: string;
  created_at: string;
  revoked_at: string | null;
}

/** Request body for creating a new PAT. Mirrors Go: identity.CreatePATRequest */
export interface CreatePATRequest {
  name: string;
  /** Optional. Defaults to 90 days on the backend. Max 365. */
  expires_in_days?: number;
  scopes: string[];
}

/**
 * Response from POST /tokens — includes the raw `keelgate_<jwt>` token.
 * This is the only time the token is returned; it cannot be retrieved again.
 * Mirrors Go: identity.CreatePATResponse
 */
export interface CreatePATResponse {
  id: string;
  name: string;
  /** Raw PAT string (`keelgate_<jwt>`). Store it securely — shown once only. */
  token: string;
  scopes: string[];
  expires_at: string;
  created_at: string;
}

/** Request body for PATCH /tokens/{id}/scopes. Mirrors Go: identity.UpdatePATScopesRequest */
export interface UpdatePATScopesRequest {
  scopes: string[];
}

/** Top-level response from GET /tokens. Mirrors Go: identity.ListPATsResponse */
export interface ListPATsResponse {
  tokens: PAT[];
}

// ── Scopes Explain (policy-service) ──────────────────────────────────────────

export interface GrantDetail {
  grant_id: string;
  scopes: string[];
}

export interface RoleDetail {
  role: string;
  scopes: string[];
}

export interface ScopesExplainResponse {
  principal_type: string;
  principal_id: string;
  tenant_id: string;
  from_roles: RoleDetail[];
  from_grants: GrantDetail[];
  effective_scopes: string[];
  evaluated_at: string;
}

// ── Agents — /api/agents ──────────────────────────────────────────────────────

/** Execution framework the agent type targets. Defined in agent-frameworks.ts. */
export type { AgentFramework };

/** Lifecycle state of an AgentType resource. Mirrors Go: agents.AgentTypeState */
export type AgentTypeState = 'provisioning' | 'active' | 'deleting';

/**
 * An agent type's identity model — who the agent acts as. Chosen at creation
 * and immutable afterwards.
 *   autonomous — acts as itself, on its own grants; automated sources may start it.
 *   delegated  — acts on behalf of the person who runs it, bounded by their
 *                access ∩ the agent's grants; startable by people only; runs
 *                are private to the starter + tenant admins.
 * Mirrors Go: agents.IdentityMode
 */
export type AgentIdentityMode = 'autonomous' | 'delegated';

/** Lifecycle state of a single Run. Mirrors Go: agents.RunState */
export type RunState =
  | 'pending'
  | 'starting'
  | 'active'
  | 'idle'
  | 'completing'
  | 'completed'
  | 'failed'
  | 'budget_exhausted'
  | 'terminated';

/**
 * An agent type's outbound egress posture — the reachability gate for its
 * sandboxes. Mirrors Go: agents.ConnectivityMode.
 *   none      — no external egress (deny-by-default)
 *   whitelist — egress only to the listed host patterns
 *   open      — egress to any host
 */
export type ConnectivityMode = 'none' | 'whitelist' | 'open';

/**
 * Connectivity posture. `hosts` is consulted only in whitelist mode and holds
 * host patterns (exact, "*", or "*.suffix"), IPv4/DNS only.
 * Mirrors Go: agents.Connectivity
 */
export interface Connectivity {
  mode: ConnectivityMode;
  hosts?: string[];
}

/**
 * A connector attaches a registered credential connection to an agent type and
 * the actions the agent may invoke through it. Compiles (server-side) to
 * connection:<connection>:<action> grants — the credential parallel to how
 * connectivity compiles hosts to egress:<host>:connect.
 * Mirrors Go: agents.Connector
 */
export interface Connector {
  connection: string;
  actions: string[];
  /**
   * Optional narrowing to specific upstream resources (the adapter's qualifier
   * dimension, such as repositories). Omitted = all resources; the
   * compiled scopes stay unqualified. Mirrors Go: agents.Connector.
   */
  resources?: string[];
}

/**
 * A connection's resource-qualifier dimension, as declared by its adapter:
 * the dimension's name ("repository") an attachment narrows to.
 * Mirrors Go: agents.ConnectionQualifierEntry.
 */
export interface ConnectionQualifierEntry {
  name: string;
  description: string;
}

/**
 * A connection available to attach as a connector, as surfaced by the egress
 * gateway's GET /connections. `actions` is the connection's scope ceiling — the
 * set of actions an agent may be granted through it. `baseline` lists the
 * action fragments the backend adds automatically at attachment (always
 * unqualified). `qualifier` is present only for adapters with a resource
 * dimension.
 */
export interface ConnectionCatalogEntry {
  name: string;
  adapter: string;
  actions: string[];
  baseline: string[];
  qualifier?: ConnectionQualifierEntry | null;
  /** The Integration that owns the connection. Absent for a standalone connection. */
  integration?: string;
}

/**
 * One tool in the MCP tool-gateway catalog — the read-only projection the
 * gateway rebuilds on each introspection. `scope` is the mcp:<server>:<tool>:use
 * scope a principal must hold to call it; `server_slug` is the MCPServer name.
 */
export interface McpCatalogTool {
  tenant_id: string;
  server_slug: string;
  tool_name: string;
  scope: string;
  description: string;
}

/**
 * One MCP server visible to a tenant, from the tool-gateway's /v1/servers.
 * `caller_identity` is "forward" when the gateway acts AS the caller against
 * the upstream (global servers only); `global` is true for platform servers.
 */
export interface McpServer {
  name: string;
  display_name: string;
  description: string;
  transport: string;
  caller_identity: string;
  endpoint: string;
  global: boolean;
  /** The Integration that owns the server. Absent for a standalone server. */
  integration?: string;
  tool_count: number;
  /** The distinct tool domains (first path segment), e.g. ["agents","policy"]. */
  domains: string[];
  /** RFC3339 timestamp of the last introspection, or "" if never. */
  last_synced: string;
  /** Coarse health: "healthy" | "stale" | "unknown". */
  status: string;
}

/**
 * An Environment is a prepackaged sandbox: a registered sandbox image, a size,
 * and the egress hosts and connectors of every agent it is attached to.
 * Mirrors Go: agents.Environment.
 */
export interface Environment {
  id: string;
  tenant_id: string;
  /** What agents select the environment by. It cannot change after create. */
  slug: string;
  /** The environment's name for people. */
  name: string;
  description: string;
  /** SandboxImage name in the tenant. */
  sandbox_image: string;
  size: EnvironmentSize;
  /** Egress host patterns this environment grants (exact, "*", or "*.suffix"). */
  egress_hosts: string[];
  /** Credential connectors this environment grants. */
  connectors: Connector[];
  created_at: string;
  updated_at: string;
  /** "declared" when the item is declared in the configuration repository and read-only here. */
  source?: ResourceSource;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
  /** The software every sandbox of the environment starts with. */
  software?: SoftwareSelection[];
  /** Plain settings of the sandbox. None is a secret. */
  variables?: EnvironmentVariable[];
  /** The script that prepares the home folder, empty for none. */
  setup_script?: string;
  /** Whether the server can run it, and why not. */
  fit?: EnvironmentFit;
  /** The memory of its services in bytes, beside `size.memory`. */
  software_memory_bytes?: number;
  /** What an agent is told about the software, with `<password>` for the passwords. */
  agent_guide?: string;
  /** Choices whose version the catalogue no longer has. */
  /** What recent runs used; left out until enough of them were measured. */
  usage?: EnvironmentUsage;
  /** The last results of its setup script that are a failure; left out when they could not be read. */
  failed_setups?: number;
  outdated_software?: { name: string; version: string; runs_version: string }[];
}

/** One entry an environment names. An empty version is the default, and memory raises a service's limit. */
export interface SoftwareSelection {
  name: string;
  version?: string;
  memory?: string;
}

export interface EnvironmentVariable {
  name: string;
  value: string;
}

/** What one service of an environment used across the runs. */
export interface ServiceUsageStats {
  name: string;
  peak_memory_bytes: number;
  memory_limit_bytes: number;
  out_of_memory_runs: number;
}

/** A preset that fits the runs better than the environment's size. */
export interface SizeSuggestion {
  size: 'small' | 'medium' | 'large' | 'x-large';
  memory: string;
  reason: string;
}

/** What the runs of an environment used in the last `days` days. Mirrors Go: agents.EnvironmentUsage. */
export interface EnvironmentUsage {
  runs: number;
  days: number;
  peak_memory_bytes: number;
  cpu_seconds: number;
  out_of_memory_runs: number;
  services: ServiceUsageStats[];
  suggestion?: SizeSuggestion;
}

/** `unsaved` is a script that ended well and whose home folder could not be kept. */
export type SetupStatus = 'running' | 'ready' | 'failed' | 'unsaved';

/** What the setup script of an environment last did for one agent. Mirrors Go: agents.SetupView. */
export interface SetupResult {
  agent_type_id: string;
  run_id: string;
  status: SetupStatus;
  ran_at: string;
  used_at: string;
  /** When a ready result stops being used. */
  expires_at?: string;
  duration_seconds: number;
  /** -1 is a script that timed out or was cut short. */
  exit_code: number;
  size_bytes: number;
  /** The end of what a script that did not end well wrote; never that of an agent that acts for people. */
  output?: string;
  /** There is output, and the caller may not read the runs it is of. */
  output_hidden?: boolean;
}

/** Payload of a `sandbox_setup` run event: what the run's sandbox got of the setup script. */
export interface SandboxSetupPayload {
  environment: string;
  status: 'ready' | 'restored' | 'failed' | 'unsaved';
  exit_code: number;
  duration_seconds: number;
  ran_at: string;
  output?: string;
}

export interface EnvironmentFit {
  ok: boolean;
  reason: string;
}

/** A sandbox's CPU, memory and local disk as quantity strings, e.g. "2", "4Gi". */
export interface EnvironmentSize {
  cpu: string;
  memory: string;
  disk: string;
}

/**
 * The platform's default and maximum environment sizes, from
 * GET /api/v1/environment-sizes. Mirrors Go: agents.EnvironmentSizes.
 */
export interface EnvironmentSizes {
  default: EnvironmentSize;
  max: EnvironmentSize;
}

/** The answer of GET /api/v1/environment-sizes. Mirrors Go: agents.SizeReport. */
export interface EnvironmentSizeReport extends EnvironmentSizes {
  /** The dimensions of the largest size that follow the server. */
  automatic: { cpu: boolean; memory: boolean; disk: boolean };
  presets: {
    name: 'small' | 'medium' | 'large' | 'x-large';
    label: string;
    size: EnvironmentSize;
    fits: boolean;
    reason: string;
    /** How many sandboxes of this size fit at once. 0 when unknown or when it does not fit. */
    at_once: number;
  }[];
  server: {
    /** False until the engine's figures were read. The other figures are then 0. */
    known: boolean;
    cpus: number;
    memory_bytes: number;
    agent_memory_bytes: number;
    free_memory_bytes: number;
    /** The memory of the agent container that runs beside each sandbox. */
    agent_container_bytes: number;
    disk_limit: 'enforced' | 'not_enforced' | 'unknown';
  };
}

/** The answer of GET /api/v1/environment-software. Mirrors Go: agents.SoftwareCatalogView. */
export interface SoftwareCatalog {
  groups: string[];
  software: SoftwareEntry[];
  templates: SoftwareTemplate[];
}

export interface SoftwareEntry {
  name: string;
  label: string;
  group: string;
  kind: 'tool' | 'service';
  description: string;
  homepage: string;
  /** The address of terms an administrator has to accept, empty for none. */
  terms: string;
  terms_accepted: boolean;
  turned_off: boolean;
  /** Whether an environment may name the entry. */
  enabled: boolean;
  default_version: string;
  versions: { version: string; download_mb: number; on_host: boolean | null }[];
  /** The default memory limit of a service, 0 for a tool. */
  memory_bytes: number;
  port: number;
  variables: string[];
  commands: string[];
  uses: string[];
  usage: string;
}

export interface SoftwareTemplate {
  name: string;
  label: string;
  description: string;
  sandbox_image: string;
  size: 'small' | 'medium' | 'large' | 'x-large';
  software: SoftwareSelection[];
}

/** Top-level response from GET /api/v1/environments. */
export interface EnvironmentsListResponse {
  environments: Environment[];
}

/** Request body for POST/PUT /api/v1/environments; PUT replaces in full except the slug. Empty image and size
 * fields take keelgate-base and the platform default, and a size above the maximum gets a 400. A create without a
 * slug derives one from the name, and an update with a different slug gets a 400. */
export interface EnvironmentRequest {
  slug?: string;
  name: string;
  description: string;
  sandbox_image: string;
  size: EnvironmentSize;
  egress_hosts: string[];
  connectors: Connector[];
  /** PUT replaces these too: left out, they are cleared. */
  software?: SoftwareSelection[];
  variables?: EnvironmentVariable[];
  setup_script?: string;
}

/**
 * A sandbox image a platform team registered in the tenant. Only a valid image
 * can back an environment. Mirrors Go: agents.SandboxImageView.
 */
export interface SandboxImage {
  name: string;
  description: string;
  image: string;
  digest?: string;
  valid: boolean;
  /** Why an invalid image cannot be selected. */
  problem?: string;
  /** The host holds the image, so a sandbox starts from it without a download. */
  warm: boolean;
  /** Who manages the image. Only a console image can be changed. */
  origin?: 'builtin' | 'file' | 'console';
  /** The version a change of a console image is made on. */
  version?: number;
  /** The image asks to be kept on the host. */
  warm_requested?: boolean;
  has_credentials?: boolean;
  /** The registry the saved credentials are for. */
  registry_host?: string;
  download_error?: string;
  download_failed_at?: string;
  /** Slugs of the environments that use the image. */
  environments?: string[];
}

/** GET /api/agents/sandbox-images */
export interface SandboxImagesResponse {
  sandbox_images: SandboxImage[];
  /** False when the organization takes its changes from files. */
  api_authoring: boolean;
}

/** The body of a create, a change and a check. An absent field of a change keeps its value. */
export interface SandboxImageRequest {
  name?: string;
  image?: string;
  description?: string;
  warm?: boolean;
  /** Both absent keep the saved registry credentials; both "" remove them. */
  username?: string;
  password?: string;
  version?: number;
}

/** What a check of a reference that is not saved found. */
export interface SandboxImageCheck {
  image: string;
  digest: string;
  base_version: string;
}

/** The answer to a write of an image. */
export interface SandboxImageWritten {
  name: string;
  image: string;
  digest?: string;
  valid: boolean;
  problem?: string;
  version: number;
  /** Why a new check could not read the registry. The pinned digest then stays in use. */
  read_problem?: string;
}

/** An environment attached to an agent type. Exactly one attached environment is the default. */
export interface AgentEnvironment {
  environment_id: string;
  is_default: boolean;
}

/**
 * An AgentType defines the configuration template for a class of agents.
 * Mirrors Go: agents.AgentType
 */
export type RunModelChoice = 'allowed' | 'fixed';

export interface AgentType {
  /** The factory it is in, empty for General. */
  factory_id?: string;
  id: string;
  tenant_id: string;
  name: string;
  slug: string;
  description: string;
  system_prompt: string;
  framework: AgentFramework;
  /** Identity model — immutable after creation. Absent on pre-migration payloads (= autonomous). */
  identity_mode?: AgentIdentityMode;
  grant_scopes: string[];
  connectivity: Connectivity;
  connectors?: Connector[];
  /** Governed MCP tools the agent may call (mcp:<server>:<tool>:use). */
  mcp_tools?: string[];
  max_concurrent_runs: number;
  /** Whether runs take skills, commands and agents from their repository. Null takes the tenant's default. */
  repository_content?: boolean | null;
  repository_content_effective?: boolean;
  /** How long an idle run waits before its session closes. Absent takes the platform default. */
  idle_timeout_secs?: number;
  /** Loop-guard thresholds; an absent field takes the platform default. */
  guardrails?: AgentTypeGuardrails;
  state: AgentTypeState;
  created_at: string;
  updated_at: string;
  /** Optional model identifier, e.g. "anthropic/claude-sonnet-4-6". */
  model_id?: string;
  /** Absent is the model's default. */
  reasoning_effort?: ReasoningEffort;
  /** Whether people may choose the model and effort of one run. Absent is "allowed". */
  run_model_choice?: RunModelChoice;
  /** Budget on the agent's policy grant. Present on detail reads when configured. */
  budget?: AgentBudget;
  /** Attached environments. None means the agent runs on the keelgate base image. */
  environments?: AgentEnvironment[];
  /** Slugs of the skill bundles assigned to the agent, in slug order. */
  bundles?: string[];
  /** Whether the caller may start a run of this agent. Set on reads. */
  can_run?: boolean;
  /** Whether the caller may change this agent. Set on reads. */
  can_edit?: boolean;
  /** Whether the caller may delete this agent. Set on reads. */
  can_delete?: boolean;
  /** "declared" when the item is declared in the configuration repository and read-only here. */
  source?: ResourceSource;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
}

/**
 * Spending configuration applied to the agent's policy grant.
 * Mirrors Go: agents.AgentBudget. Both limits zero/absent = no budget.
 */
export interface AgentBudget {
  /** Per-window ceiling in USD (0/absent = none). */
  limit_usd?: number;
  /** "weekly" or "monthly" (default monthly). */
  reset_cadence?: string;
  /** Per-run ceiling in USD for agent runs (0/absent = none). */
  per_run_limit_usd?: number;
}

/** A source's kind, and the kind of the outside object it is about. */
type RunSourceKind =
  'trigger' | 'pull_request' | 'repository' | 'branch' | 'issue' | 'thread' | 'link';

/** Where a run came from: a link to what a trigger delivery named, or to what another run in its link chain holds. Mirrors Go: agents.RunSource */
export interface RunSource {
  kind: RunSourceKind;
  url: string;
  label: string;
  /** The system the link points into; picks the chip's icon. */
  provider?: 'github' | 'slack' | 'alertmanager' | 'plane' | 'gitlab' | 'atlassian';
  /** The outside object the link is about, by its tenant-wide key. */
  object?: {
    key: string;
    kind: RunSourceKind;
    ref?: string;
    linkable: boolean;
    external_id?: string;
  };
  /** How keelgate obtained the source. Absent reads as direct. */
  origin?: 'direct' | 'observed' | 'inferred' | 'inherited';
  /** The run an inherited source was copied from. */
  from_run?: string;
}

/** The person or agent who sent a message to a run. Absent on trigger messages and older runs. */
export interface RunMessageSender {
  id: string;
  /** The sender's principal type: USER or AGENT. */
  type: string;
  name: string;
}

/**
 * The outside account behind the delivery that started a run, and the person it was matched to.
 * Mirrors Go: agents.RunSender.
 */
export interface RunSender {
  external_id: string;
  /** The account's name in the outside system. */
  name?: string;
  /** Set when `match` is link or email. */
  user_id?: string;
  /** The matched person's display name. */
  user_name?: string;
  match: 'link' | 'email' | 'none';
  /** The provider of the source's integration, such as github or slack. */
  provider?: string;
}

/**
 * The event behind a trigger message, as the provider adapter summarized it at ingest.
 * Mirrors Go: agents.RunEventSummary.
 */
export interface RunEventSummary {
  /** `external_id` is the account's id in the outside system, when the source reports one. Never shown. */
  actor: { name: string; kind: 'person' | 'bot' | 'system'; url?: string; external_id?: string };
  /** "commented on", "opened", "fired". */
  verb: string;
  object: { label: string; url?: string };
  /** Text a person wrote, such as a comment or an issue body. */
  quote?: string;
  preview?: {
    title: string;
    facts?: string[];
    added?: number;
    removed?: number;
    /** `tone` is good or bad news; a neutral state such as closed or draft has none. */
    status?: { label: string; tone?: 'ok' | 'bad' };
  };
}

/** The budget that stopped a budget_exhausted run. */
export interface RunBudgetStop {
  /** The ceiling's level: principal, role_pool, tenant, run, delegator or delegator_run. */
  scope: string;
  /** The ceiling's id: a principal, role, tenant or run. Never shown. */
  owner: string;
  /** Whose budget it is, by name; empty when there is no name to give. */
  owner_name: string;
  /** The budget's period as the gateway sends it: weekly, monthly or run. */
  window: string;
  limit_usd: number;
  /** When the budget resets; absent for a run's own ceilings. */
  resets_at?: string;
}

/** Payload of a `human_message` run event. */
export interface HumanMessagePayload {
  content: string;
  mentions?: Mention[];
  sender?: RunMessageSender;
  /** Set on the first message of a trigger-started run. */
  event?: RunEventSummary;
}

/** Payload of a `trigger_message` run event: a trigger's delivery sent to a working run. */
export interface TriggerMessagePayload {
  content: string;
  trigger_id?: string;
  trigger_name?: string;
  event?: RunEventSummary;
  /** Who caused that delivery, with the matched person's name. Set when its source belongs to an integration. */
  sender?: RunSender;
}

/** Payload of a `run_state` run event. */
export interface RunStatePayload {
  state: RunState;
  /** Set on a move to budget_exhausted when the gateway named the ceiling. */
  budget?: RunBudgetStop;
}

/** Payload of a `sandbox_environment` run event: where the run's sandbox started. */
export interface SandboxEnvironmentPayload {
  action: string;
  environment: string;
  image: string;
}

/**
 * A single execution of an AgentType.
 * Mirrors Go: agents.Run
 */
export interface Run {
  id: string;
  tenant_id: string;
  agent_type_id: string;
  state: RunState;
  /** The container the run was placed on, empty before placement. */
  instance_id: string;
  created_by: string;
  started_at: string | null;
  completed_at: string | null;
  created_at: string;
  updated_at: string;
  /** Number of tool calls made during this run, if available. */
  tool_calls?: number;
  /** Inference totals summed over the run's requests; a live run reports its total so far. */
  usage?: {
    cost_usd: number;
    /** Uncached input tokens. */
    input_tokens: number;
    output_tokens: number;
    /** Cached input tokens read and written; absent from older servers. */
    cache_read_tokens?: number;
    cache_creation_tokens?: number;
    request_count: number;
  };
  /** LLM-generated one-sentence summary of the run's task intent, if available. */
  summary?: string | null;
  /** The run's W3C trace ID; null when the run was not sampled. */
  trace_id?: string | null;
  /** sha256 hex digest of the agent's effective config when the run started; null before its first start attempt. */
  agent_config?: string | null;
  /** The effort the run started with. Absent is the model's default. */
  reasoning_effort?: ReasoningEffort;
  /** The model the run started with. Absent before the run starts. */
  model_id?: string;
  /** Someone chose the model or effort for this run. */
  model_chosen?: boolean;
  /** The bundles and skills the run started with. Absent before the run's session is created. */
  skills?: RunSkills;
  /**
   * Present when a trigger started this run. trigger_name, trigger_kind and delivery_id are
   * omitted when unknown; absent entirely for human-started runs.
   */
  started_by?: {
    trigger_id: string;
    trigger_name?: string;
    trigger_kind?: TriggerKind;
    delivery_id?: string;
    /** Who caused the delivery, when the trigger's source belongs to an integration. */
    sender?: RunSender;
  };
  /** Links to what started the run and what later deliveries joined to it; empty when none recorded. */
  sources?: RunSource[];
  /** The link chain the run belongs to; absent when it shares no object with another run. */
  link_chain_id?: string;
  /** The failed run this run runs again. */
  rerun_of?: string;
  /** When the run's messages and events were deleted, `record_kept_days` days after it ended. */
  record_deleted_at?: string;
  record_kept_days?: number;
  /** An agent's work started the run through a trigger, and no person did. */
  handed_over?: boolean;
  /** The runs that went on with this run's work, oldest first. On run list rows and a chain's open run. */
  handed_to?: RunHandoff[];
  /** The agent's identity model, slug and name, also set for a run whose agent was deleted. */
  identity_mode?: AgentIdentityMode;
  agent_slug?: string;
  agent_name?: string;
}

/**
 * A Run as a list row. `created_by_name` is the starter's display name, from keelgate-agents or
 * resolved by the BFF from the identity service. It is null or absent when the principal is not
 * a tenant user (e.g. a webhook source).
 */
export interface RunWithAttribution extends Run {
  created_by_name?: string | null;
}

/** Top-level response from GET /agents/types. */
export interface AgentTypesListResponse {
  data: AgentType[];
}

/**
 * Agent-type 7-day token breakdown and spend.
 * Mirrors Go: inferencegw.AgentTypeUsage
 */
export interface AgentTypeUsage {
  /** Agent slug: the last segment of the agent principal ID the gateway attributes usage to. */
  agent_slug: string;
  prompt_tokens: number;
  completion_tokens: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  total_tokens: number;
  estimated_cost_usd: number;
}

/** The reporting windows the agent insights routes accept. Mirrors Go: usagewindow.Period. */
export type AgentInsightsPeriod = '24h' | '7d' | '30d' | '90d';

/** One budget window of an agent. Mirrors Go: inferencegw.BudgetWindow. */
export interface AgentBudgetWindow {
  cadence: 'weekly' | 'monthly';
  limit_usd: number;
  /** Spend by agent in the window now. It can differ from the spend the limit check counts. */
  spend_usd: number;
  /** RFC 3339 time the window resets. */
  resets_at: string;
}

/** An agent's budget: a row per agent that has a window limit. Mirrors Go: inferencegw.AgentBudgetRow. */
export interface AgentBudgetStatus {
  agent_slug: string;
  per_run_limit_usd?: number;
  windows: AgentBudgetWindow[];
}

/**
 * Mirrors Go: inferencegw.AgentInsights plus what the BFF adds.
 * GET /api/agents/insights?period=24h|7d|30d|90d
 *
 * Agent traffic across the tenant, as aggregates per agent.
 */
export interface AgentInsightsResponse {
  period: AgentInsightsPeriod;
  /** The time zone whose calendar days the window and its trend hold. */
  time_zone: string;
  usage: AgentTypeUsage[];
  total_cost_usd: number;
  /** Total for the same stretch one period earlier, up to the same time of day. */
  previous_total_usd: number;
  models: { model_id: string; estimated_cost_usd: number }[];
  /** Spend per bucket, oldest first, each from `start` until just before `end`. The last holds today. */
  trend: { start: string; end: string; cost_usd: number }[];
  /** Empty when no agent has one; absent when the gateway could not read them. */
  budgets?: AgentBudgetStatus[];
  /** Absent when keelgate-agents could not count runs. */
  outcomes?: { completed: number; failed: number };
}

/**
 * Mirrors Go: agents.RunStateCounts.
 * Every run the caller can see, counted by the state it is in now, whatever its age.
 */
export interface RunStateCounts {
  total: number;
  /** Absent states have no runs. */
  by_state: Partial<Record<RunState, number>>;
  /** Runs in flight: pending, starting, active or completing. */
  live: number;
  /** Live runs keyed by agent type id. */
  live_by_agent_type: Record<string, number>;
  /** How long the earliest-started live run has been running. */
  longest_live_ms: number;
}

/**
 * Mirrors Go: agents.RunStats.
 * The run counts and durations of one agent, or of every agent the caller can
 * read, for a window, from keelgate-agents.
 */
export interface AgentRunStats {
  /** Runs created in the window, and the part a trigger started; the rest are manual. */
  total: number;
  triggered: number;
  /** Runs that finished in the window. */
  completed: number;
  failed: number;
  /** Durations of the finished runs, in milliseconds. */
  durations: {
    median_ms: number;
    p95_ms: number;
    p99_ms: number;
    longest_ms: number;
    /** True when `buckets` cover 0 to p99 and slower runs are in `overflow`; false when they cover 0 to the longest run. */
    capped: boolean;
    /** Ten equal-width counts from 0 to p99 when capped, otherwise to the longest run. */
    buckets: number[];
    overflow: number;
  };
  current: RunStateCounts;
}

/** Runs that ended, by how. Mirrors Go: agents.RunEnds. */
export interface RunEnds {
  completed: number;
  failed: number;
  budget_exhausted: number;
}

/** The runs that ended in [start, end). Mirrors Go: agents.RunBucket. */
export interface RunBucket extends RunEnds {
  start: string;
  end: string;
}

/** How the runs of one agent ended. Mirrors Go: agents.AgentActivity. */
export interface AgentActivity extends RunEnds {
  agent: RunAgentRef;
  /** What 95% of its completed and failed runs stayed within, 0 without any. */
  p95_ms: number;
  /** How many of its runs ended in each bucket. */
  trend: number[];
}

/** How the runs the caller may read ended over a period. Mirrors Go: agents.RunActivity. */
export interface RunActivity extends RunEnds {
  time_zone: string;
  buckets: RunBucket[];
  /** The same stretch one period earlier. */
  previous: RunEnds & { median_ms: number };
  /** At most 100 of `agents_total`, those with the most unsuccessful runs first. */
  agents: AgentActivity[];
  agents_total: number;
}

/** One reason runs ended without completing. Mirrors Go: agents.FailureReason. */
export interface RunFailureReason {
  /** A run error code; `unknown` for a run that recorded none. */
  error: string;
  count: number;
  last_at: string;
  /** At most 5 of `agents_total`, those with the most such runs first. */
  agents: { agent: RunAgentRef; count: number }[];
  agents_total: number;
}

/** Why runs failed or stopped at a budget over a period. Mirrors Go: agents.RunFailures. */
export interface RunFailures {
  from: string;
  to: string;
  /** The runs that were read. `capped` says that these are the newest and there may be more. */
  total: number;
  capped: boolean;
  reasons: RunFailureReason[];
}

/** What the host can give agents and what holds it. Mirrors Go: agents.CapacityReport. */
export interface RuntimeCapacity {
  /** False until the host was read; every other figure is empty then. */
  known: boolean;
  /** When the figures were read, at most once a minute. */
  read_at?: string;
  cpus: number;
  budget_bytes: number;
  reserved_bytes: number;
  free_bytes: number;
  /** Held by agents whose runs the caller may read. */
  agent_bytes: number;
  sandbox_bytes: number;
  /** Held by any other work on the host. */
  other_bytes: number;
  agents: { agent: RunAgentRef; bytes: number }[];
  agents_total: number;
  containers: { working: number; starting: number; draining: number; spare: number };
}

/** Model calls summed up; a figure without a call to take it from is null. Mirrors Go: inferencegw.CallFigures. */
export interface CallFigures {
  requests: number;
  failed: number;
  p95_latency_ms: number | null;
  cache_hit_rate: number | null;
}

/** How the model calls of the organization went over a period. Mirrors Go: inferencegw.ModelHealth. */
export interface ModelHealth extends CallFigures {
  time_zone: string;
  /** One an hour for 24h, else as for the spend. */
  buckets: (CallFigures & { start: string; end: string })[];
  previous: CallFigures;
  /** Since when `models` counts: at most the last 24 hours. */
  models_from: string;
  /** Those with the most failed calls first. */
  models: (CallFigures & { model_id: string })[];
  /** The failed calls of the period by status, the most frequent first. */
  failures: {
    status: string;
    count: number;
    /** At most 3 of `models_total`. */
    models: { model_id: string; count: number }[];
    models_total: number;
  }[];
}

/** One part of the platform and how it answered. Mirrors Go: identity.PartHealth. */
export interface PartHealth {
  id: string;
  /** There is no "down": a part that does not answer may only be out of reach. */
  status: 'up' | 'slow' | 'not_ready' | 'no_answer';
  latency_ms?: number;
}

/** Mirrors Go: identity.PlatformHealthView. */
export interface PlatformHealth {
  checked_at: string;
  services: PartHealth[];
  dependencies: PartHealth[];
  /** Null when it could not be read. */
  event_relay: {
    waiting: number;
    oldest_waiting_seconds: number;
    dead: number;
    counted_up_to: number;
  } | null;
}

/**
 * Mirrors the GET /api/v1/runs response: one page of runs, newest first.
 * `next_cursor` is null on the last page.
 */
export interface RunsPage {
  runs: RunWithAttribution[];
  next_cursor: string | null;
}

/** A page of runs as the BFF run routes serve it. */
export interface RunsPageResponse {
  data: RunWithAttribution[];
  next_cursor: string | null;
}

/**
 * One `event: run` message of GET /api/v1/runs/stream, its SSE `id` the event spine seq.
 * `matches` says whether the run passes the stream's filters; `run` is the run's current list row.
 */
export interface RunStreamMessage {
  type: string;
  matches: boolean;
  run: RunWithAttribution;
}

/**
 * Mirrors Go: agents.QueuedRun, a run of GET /api/v1/runs/queue and what it waits for.
 * The figures belong to the reason: memory to `memory`, runs to `agent_limit`, tries to `retry`.
 */
export interface QueuedRun {
  run_id: string;
  agent: RunAgentRef;
  /** A newer service may name one the console does not know. */
  reason:
    | 'memory'
    | 'agent_limit'
    | 'agent_full'
    | 'container'
    | 'agent_setup'
    | 'retry'
    | 'paused'
    | 'turn';
  /** Since when it waits for this. */
  since: string;
  needed_bytes?: number;
  free_bytes?: number;
  /** The agents that hold memory and whose runs the caller may read; `held_by_others` is all other work. */
  held_by?: RunAgentRef[];
  held_by_others?: boolean;
  running?: number;
  limit?: number;
  /** From 1, among the organization's runs that wait for the same; absent where there is no line. */
  place?: number;
  /** Work of others on the host waits before it. */
  others_ahead?: boolean;
  failures?: number;
  retry_at?: string;
  pause_reason?: string;
  pause_ends_at?: string;
}

/** Mirrors Go: identity.RunPauseView, the pause of new runs of the whole install. */
export interface RunPause {
  paused: boolean;
  reason?: string;
  started_at?: string;
  ends_at?: string;
  /** Runs of the whole install that a deployment would cut off; only for who may read the platform settings. */
  runs_at_work?: number;
}

export interface RunAgentRef {
  id: string;
  slug: string;
  name: string;
}

// ── Graders ──────────────────────────────────────────────────────────────────

/** A run's or a question's verdict. */
export type GradeVerdict = 'pass' | 'fail' | 'uncertain';

/** A question's answer verdict. `skipped` means the question had no subject on the run. */
export type AnswerVerdict = GradeVerdict | 'skipped';

/** How grading ended for one run. `verdict` is set only when `graded`. */
export type GradeStatus = 'graded' | 'not_applicable' | 'applies_uncertain' | 'too_large' | 'error';

/** A Grader's standing against its `minPassRate` over its window of graded runs. */
export type GraderStatus = 'passing' | 'failing' | 'not_enough_runs' | 'no_minimum';

export type GraderQuestionType = 'boolean' | 'choice' | 'scale';

/** One question's answer on one run. Mirrors Go: agents.GradeAnswer. */
export interface GradeAnswer {
  question: string;
  type: GraderQuestionType;
  /** The question text. */
  text: string;
  /** The probability that the expected answer holds; null when skipped. */
  p: number | null;
  verdict: AnswerVerdict;
  /** A choice or scale answer's probability per option or level name. */
  probabilities?: Record<string, number>;
  /** In a chat model's own words; absent for a decision model. */
  stated_confidence?: 'high' | 'medium' | 'low';
  reason?: string;
}

/** A run's grade on one Grader. Mirrors Go: agents.RunGrade. */
export interface RunGrade {
  grader: string;
  description: string;
  version: string;
  model: string;
  status: GradeStatus;
  verdict: GradeVerdict | null;
  applies_p: number | null;
  /** The tool_result cap in characters. 0 is no bodies. Null is not capped. */
  state_cap: number | null;
  input_tokens: number | null;
  model_served: string | null;
  /** Null when the model has no price. */
  cost_usd: number | null;
  graded_at: string;
  answers: GradeAnswer[];
}

/** A run that went on with the work of an earlier run in its link chain. Mirrors Go: agents.RunHandoff. */
export interface RunHandoff {
  run_id: string;
  agent_slug: string;
  agent_name: string;
  state: RunState;
  created_at: string;
}

/** GET /api/agents/runs/{runId}/chain: the run's link chain. Mirrors Go: agents.LinkChain. */
export interface RunLinkChainResponse {
  /** The chain's runs the caller may read, oldest first, the open run included. */
  runs: RunWithAttribution[];
  /** The label of the object the chain started from, such as "CON-355". Null when unknown. */
  linked_by: string | null;
  /** What the chain's runs that the caller may read cost together. Absent from older servers. */
  total?: {
    cost_usd: number;
    runs: number;
    /** The chain has runs the caller may not read. What they cost is not told. */
    others_hidden: boolean;
  };
}

/** Mirrors Go: agents.TicketStage. */
export interface TicketStage {
  name: string;
  /** When the label was set. Null when that was not seen. */
  since: string | null;
}

/** Mirrors Go: agents.TicketObject, an issue or a pull request of a ticket. */
export interface TicketObject {
  key: string;
  kind: 'issue' | 'pull_request';
  provider: string;
  /** The reference people read, such as "acme/api#12". */
  label: string;
  /** Empty when no delivery told it. */
  title: string;
  url: string;
  stage: TicketStage | null;
  stage_unknown: boolean;
  /** When the provider last sent something about it. Null when it never did. */
  heard_at: string | null;
}

/** Mirrors Go: agents.Ticket. State, cost and runs are those of the runs the caller may read. */
export interface Ticket {
  id: string;
  /** Whether it waits for a person, is at work or in the queue, or neither. */
  group: 'waiting' | 'working' | 'resting';
  title: string;
  /** The first one names the ticket. */
  objects: TicketObject[];
  stage: TicketStage | null;
  /** There is no stage to show, and the labels of at least one object are not known. */
  stage_unknown: boolean;
  /** The run that says where the ticket is. */
  run: { id: string; agent: RunAgentRef; state: RunState; since: string };
  runs: number;
  cost_usd: number;
  others_hidden: boolean;
}

/** Mirrors Go: agents.TicketPage, GET /api/v1/runs/tickets. */
export interface TicketPage {
  tickets: Ticket[];
  /** Empty when the organization shows no stage. */
  stage_prefix: string;
  stage_prefix_declared: boolean;
  next_cursor: string | null;
  limit: number;
}

/** Time by what happened in it. Mirrors Go: agents.TimeParts. */
export interface TimeParts {
  /** Until a run got its place, also over starts that failed. */
  queued_ms: number;
  starting_ms: number;
  working_ms: number;
  /** A run was open without work. It does not say that a person was expected to reply. */
  open_idle_ms: number;
  /** A run was past its start and left no event that says what it did. */
  unknown_ms: number;
}

/** An agent's part in a ticket. Its times sum its runs, each for itself. Mirrors Go: agents.TicketAgentTime. */
export interface TicketAgentTime extends TimeParts {
  agent: RunAgentRef;
  runs: number;
  /** How often it was given work. Running a failed run again is no new time. */
  times_worked: number;
}

/** What stands out in a ticket's time. Mirrors Go: agents.TicketFlag. */
export type TicketFlag =
  | { rule: 'agent_came_back'; agent: RunAgentRef; times_worked: number }
  | { rule: 'mostly_between_runs' };

/**
 * GET /api/agents/runs/tickets/{ticketId}/time. Mirrors Go: agents.TicketTime. The parts and `between_runs_ms` add up to
 * `wall_ms`, over the runs the caller may read.
 */
export interface TicketTime extends TimeParts {
  ticket_id: string;
  from: string;
  /** The end of the last run, or the time of the read while `open`. */
  to: string;
  open: boolean;
  runs: number;
  others_hidden: boolean;
  /** The ticket has older runs that are not counted. */
  capped: boolean;
  wall_ms: number;
  between_runs_ms: number;
  agents: TicketAgentTime[];
  flags: TicketFlag[];
}

/** GET /api/agents/runs/{runId}/grades */
export interface RunGradesResponse {
  grades: RunGrade[];
}

/** A Grader's standing over its current version's window of graded runs. Mirrors Go: agents.GraderSummary. */
export interface GraderSummary {
  name: string;
  description: string;
  /** A percent. Null means the Grader has no minimum. */
  min_pass_rate: number | null;
  version: string;
  status: GraderStatus;
  passed: number;
  graded: number;
  too_large: number;
  /** "console" for a Grader that can be changed here, "file" for a declared one. */
  origin?: 'console' | 'file';
  /** What a change of the Grader names. */
  revision?: number;
}

/** GET /api/agents/types/{typeId}/graders */
export interface AgentGradersResponse {
  graders: GraderSummary[];
  /** The caller may change the agent's Graders. */
  can_edit?: boolean;
}

/** A question as a write of a Grader sends it. Mirrors Go: agents.GraderQuestionBody. */
export interface GraderQuestionBody {
  name: string;
  type: GraderQuestionType;
  question: string;
  expect?: boolean;
  options?: GraderAnswerOption[];
  levels?: GraderAnswerOption[];
  accept?: string[];
  skip_on?: string[];
  threshold?: GraderThreshold | null;
}

/** The body of a create and a replace of a Grader. Mirrors Go: agents.GraderBody. */
export interface GraderBody {
  /** Read by a create only. */
  name?: string;
  description: string;
  /** family/name */
  model: string;
  min_pass_rate: number | null;
  /** Null for the default band. */
  threshold: GraderThreshold | null;
  applies_when?: string;
  questions: GraderQuestionBody[];
  /** The revision a replace is made on. */
  revision?: number;
}

/** A model a Grader of the caller can ask. */
export interface GraderModel {
  model: string;
  display_name: string;
  /** "decision" answers with probabilities. "chat" states its confidence: high, medium or low. */
  kind: 'decision' | 'chat';
}

/** One rule a Grader body breaks; `question` is its position in the request. */
export interface GraderProblem {
  question: number | null;
  name?: string;
  field: string;
  message: string;
}

/** A pass/fail band. */
export interface GraderThreshold {
  pass: number;
  fail: number;
}

/** A choice option or a scale level. */
export interface GraderAnswerOption {
  name: string;
  description: string;
}

/** One answer a question can get, with how many of the window's runs had it as the most likely answer. Mirrors Go: agents.AnswerCount. */
export interface GraderAnswerCount {
  /** `yes` or `no` for a boolean; otherwise an option or level name. */
  name: string;
  /** Empty for a boolean's answers. */
  description: string;
  passes: boolean;
  skips: boolean;
  count: number;
}

/** A run whose answer to one question was fail or uncertain. */
export interface GraderFlaggedRun {
  run_id: string;
  /** The run's summary; null until one is written. */
  title: string | null;
  started_at: string;
  verdict: GradeVerdict;
}

/** One question of a Grader's version spec with its window counts. */
export interface GraderQuestion {
  name: string;
  type: GraderQuestionType;
  question: string;
  expect?: boolean;
  options?: GraderAnswerOption[];
  levels?: GraderAnswerOption[];
  accept?: string[];
  skip_on?: string[];
  threshold?: GraderThreshold;
  /** Every answer in spec order: yes and no, the options including none, or the levels lowest first. */
  answers: GraderAnswerCount[];
  failed: number;
  uncertain: number;
  /** The window's runs that failed or were uncertain on this question, newest first. */
  runs: GraderFlaggedRun[];
}

/**
 * GET /api/agents/types/{typeId}/graders/{name}. Questions come most failed and uncertain first.
 * Mirrors Go: agents.GraderDetail.
 */
export interface GraderDetail extends GraderSummary {
  model: string;
  threshold: GraderThreshold;
  applies_when?: string;
  questions: GraderQuestion[];
  /** The agent's latest configurations, the one that ran last first. Absent from older servers. */
  configurations?: GraderConfiguration[];
}

/** How the runs of one configuration of the agent were graded. Mirrors Go: agents.GraderConfiguration. */
export interface GraderConfiguration {
  digest: string;
  first_run_at: string;
  last_run_at: string;
  graded: number;
  passed: number;
  /** passed of graded, from 0 to 1. */
  rate: number;
  /** False while there are too few graded runs to read much into the rate. */
  enough_runs: boolean;
}

// ── What a run was started with ──────────────────────────────────────────────

/** The parts of an agent's configuration that a change names. */
export type ConfigField =
  | 'instructions'
  | 'model'
  | 'reasoning_effort'
  | 'framework'
  | 'skills'
  | 'mcp_tools'
  | 'connectors'
  | 'environments'
  | 'hosts'
  | 'scopes'
  | 'software'
  | 'repository_content'
  | 'other';

/**
 * One difference between two configurations. A text has `before` and `after`, absent when empty, and
 * a list `added` and `removed`. Mirrors Go: agents.ConfigChange.
 */
export interface ConfigChange {
  field: ConfigField;
  before?: string;
  after?: string;
  added?: string[];
  removed?: string[];
}

/** What a run was started with. Mirrors Go: agents.RunConfiguration. */
export interface RunConfiguration {
  digest: string;
  /** False for a run from before configurations were kept: only the digest is known. */
  kept: boolean;
  instructions: string;
  model: string;
  reasoning_effort: ReasoningEffort | '';
  framework: string;
  skills: string[] | null;
  /** The version the agent's runs had before this one, and what changed after it. */
  before: {
    digest: string;
    last_run_at: string;
    /** False when the content of one of the two was not kept. */
    comparable: boolean;
    changes: ConfigChange[];
  } | null;
}

/** One version of an agent, as its runs had it. Mirrors Go: agents.AgentConfiguration. */
export interface AgentConfiguration {
  digest: string;
  kept: boolean;
  first_run_at: string;
  last_run_at: string;
  runs: number;
  /** Empty when the content was not kept. */
  model: string;
  /** False for the first version too, which has none before it. */
  comparable: boolean;
  /** The version the agent began with. */
  first: boolean;
  /** What is different from the version whose runs began before this one's. */
  changes: ConfigChange[];
  /** The agent has the instructions, model, effort and harness of this version now. */
  in_use: boolean;
}

/** GET /api/agents/types/{typeId}/configurations, the version used last first. */
export interface AgentConfigurationsResponse {
  configurations: AgentConfiguration[];
  can_restore: boolean;
  limit: number;
}

/** POST /api/agents/types/{typeId}/configurations/{digest}/restore */
export interface RestoredConfiguration {
  digest: string;
  /** The fields that changed. */
  restored: ConfigField[];
  /** The fields that differ from the version and stay as they are. */
  not_restored: ConfigField[];
}

// ── Memories ─────────────────────────────────────────────────────────────────

export type MemoryState = 'proposed' | 'active' | 'retired' | 'rejected';

/**
 * Where a memory comes from: a person, a run that a member or a schedule started, or a run that
 * somebody started whom the platform does not know.
 */
export type MemoryTrust = 'person' | 'agent' | 'outside';

/** The one agent or repository a memory belongs to. A repository is host/owner/name. */
export type MemoryOwner = { agent_type_id: string } | { repository: string };

export interface MemoryBody {
  text: string;
  reason: string;
  sources: string[];
}

/** A memory in its current version. Mirrors Go: agents.Memory. */
export interface Memory extends MemoryBody {
  id: string;
  agent_type_id?: string;
  repository?: string;
  state: MemoryState;
  version: number;
  trust: MemoryTrust;
  /** The run that proposed it. */
  run_id?: string;
  /** The slug of that run's agent. */
  run_agent?: string;
  /** The nightly tidying that proposed it. */
  dream_id?: string;
  /** The memories that retire when a person accepts this proposal. */
  replaces?: string[];
  /** Why the nightly tidying thinks that this memory, which is in use, should retire. */
  advice?: string;
  /** Who wrote the current version: a person's name, an agent's principal id or `dream`. */
  author: string;
  decided_by?: string;
  decided_at?: string;
  expires_at: string;
  expired: boolean;
  /** Until when a person may accept a proposal. */
  waits_until?: string;
  /** A proposal that nobody decided on by then. It can only be rejected. */
  undecided?: boolean;
  /** In use, and still no run starts with it: others take the places. Runs find it by searching. */
  left_out?: boolean;
  created_at: string;
  updated_at: string;
  runs: number;
  /** How many runs said so of the current version. */
  helped: number;
  wrong: number;
  /** The latest reasons given for `wrong`, three at most. */
  wrongs: string[];
}

/** GET /api/agents/memories?agent_type_id= or ?repository= */
export interface MemoryListResponse {
  memories: Memory[];
  can_write: boolean;
  max_text: number;
  max_active: number;
  /** How many memories one run starts with, of its agent and its repositories together. */
  max_start: number;
  /** How many of those places the memories of repositories take first. */
  kept_for_repositories: number;
  /** False for a repository on a host whose memories no run gets. They can only be retired. */
  reaches_runs: boolean;
}

/** POST /api/agents/memories */
export type MemoryWrite = MemoryOwner & MemoryBody & { expires_in_days?: number };

/** PATCH /api/agents/memories/{id}. A field left out stays as it is. */
export interface MemoryChange extends Partial<MemoryBody> {
  /** The version the caller saw. */
  version: number;
  decision?: 'accept' | 'reject' | 'retire' | 'restore';
  /** Counts from now. */
  expires_in_days?: number;
}

/** A repository with memories. */
export interface MemoryRepository {
  repository: string;
  active: number;
  waiting: number;
}

/** GET /api/agents/memories/repositories */
export interface MemoryRepositoriesResponse {
  repositories: MemoryRepository[];
}

/** An agent or a repository with proposals that wait for a person. Mirrors Go: agents.WaitingOwner. */
export interface WaitingOwner {
  agent_type_id?: string;
  agent_slug?: string;
  agent_name?: string;
  repository?: string;
  waiting: number;
  /** When the one that waits longest was proposed. */
  oldest_at: string;
  /** Whether the reader may accept and reject them. */
  can_decide: boolean;
}

/** GET /api/agents/memories/waiting */
export interface WaitingMemoriesResponse {
  /** The one that waits longest first, 100 at most. */
  owners: WaitingOwner[];
  /** All owners that the reader may read. */
  total: number;
  /** The proposals of all owners that the reader may decide on. */
  to_decide: number;
}

/** A memory as a run got it. Mirrors Go: agents.GivenMemory. */
export interface GivenMemory extends MemoryBody {
  id: string;
  agent_type_id?: string;
  repository?: string;
  version: number;
  /** It has a newer version now. */
  changed_since: boolean;
  /** Where it stands now. */
  state: MemoryState;
  trust: MemoryTrust;
  given: 'start' | 'recall';
  given_at: string;
  feedback: 'helped' | 'wrong' | '';
  feedback_reason: string;
}

/** The settings of the nightly tidying of memories. Mirrors Go: agents.DreamSettings. */
export interface DreamSettings {
  enabled: boolean;
  model: string;
  /** The hour of the day in UTC from which it may run. */
  hour: number;
  limit_usd: number;
}

/** One night of the tidying. Mirrors Go: agents.Dream. */
export interface Dream {
  id: string;
  /** The date in UTC on which it began. */
  night: string;
  state: 'running' | 'done' | 'failed';
  model: string;
  /** How many agents and repositories it looked at. */
  owners: number;
  proposals: number;
  /** Answers of the model that broke a rule. */
  dropped: number;
  cost_usd: number;
  message?: string;
  started_at: string;
  ended_at?: string;
}

/** GET /api/agents/memories/dreams */
export interface DreamsResponse {
  settings: DreamSettings;
  dreams: Dream[];
  can_write: boolean;
}

/** GET /api/agents/runs/{runId}/memories */
export interface RunMemoriesResponse {
  memories: GivenMemory[];
  /** What the run proposed. */
  proposal: Memory | null;
}

// ── Evals ────────────────────────────────────────────────────────────────────

/** A yes or no question about a run, with the answer that is right. */
export interface CaseQuestion {
  question: string;
  expect: boolean;
}

/** What a person writes of a case. Mirrors Go: agents.CaseBody. */
export interface CaseBody {
  name: string;
  message: string;
  prepare_command: string;
  check_command: string;
  questions: CaseQuestion[];
}

/** One piece of work that tells whether an agent does it right. Mirrors Go: agents.EvalCase. */
export interface EvalCase extends CaseBody {
  id: string;
  agent_type_id: string;
  from_run_id?: string;
  /** Rises with each change of what its trials see. */
  revision: number;
  /** How far the folder is that its trials start in. */
  folder: 'waiting' | 'running' | 'ready' | 'failed';
  folder_run_id?: string;
  folder_error?: string;
  prepared_at?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

/** PUT /api/agents/eval-cases/{id}, with the revision and the time of the copy that was edited. */
export type CaseChange = CaseBody & Pick<EvalCase, 'revision' | 'updated_at'>;

/** The part of an agent that a comparison may change. Mirrors Go: agents.AgentVersion. */
export interface AgentVersion {
  instructions: string;
  model: string;
  reasoning_effort: ReasoningEffort | '';
  framework: AgentFramework;
}

/** What a comparison says about one case. */
export type CaseVerdict = 'same' | 'worse' | 'unsure' | 'unstable' | 'broken';

/** What a comparison says. Empty while it runs and when it was stopped. */
export type TrialVerdict = 'worse' | 'no_difference' | 'unsure' | '';

/** What a model said to a question about a run. It decides nothing. */
export interface CaseAnswer {
  question: string;
  verdict: 'pass' | 'fail' | 'uncertain' | 'error';
  reason?: string;
}

/** One run of one version on one case. Mirrors Go: agents.EvalResult. */
export interface EvalResult {
  id: string;
  case_id: string;
  side: 'before' | 'after';
  round: 'base' | 'screen' | 'confirm';
  run_id: string;
  state: 'running' | 'checking' | 'done' | 'error';
  passed: boolean | null;
  /** The end of what the check wrote, or why there is no result. */
  output: string;
  answers: CaseAnswer[] | null;
  cost_usd: number;
  started_at: string;
  ended_at?: string;
}

/** A comparison of two versions of an agent. Mirrors Go: agents.EvalTrial. */
export interface EvalTrial {
  id: string;
  agent_type_id: string;
  before: AgentVersion;
  after: AgentVersion;
  changes: ConfigChange[];
  cases: { id: string; name: string; revision: number }[];
  /** The agent's memories in use when it began. Both versions work with them. */
  memories: { id: string; version: number; start: boolean }[];
  grader_model?: string;
  limit_usd: number;
  state: 'queued' | 'running' | 'done' | 'stopped';
  verdict: TrialVerdict;
  case_verdicts: Record<string, CaseVerdict> | null;
  stop_reason?: string;
  created_by: string;
  created_at: string;
  ended_at?: string;
  /** Only when one comparison is read. */
  results?: EvalResult[];
  spent_usd: number;
  runs: number;
  /** Results of the present version that earlier comparisons left, by case. */
  reused?: Record<string, number>;
}

/** What happens to a new version that no comparison tried. */
export type EvalGate = 'off' | 'warn' | 'hold';

/** GET /api/agents/types/{typeId}/evals */
export interface EvalsResponse {
  cases: EvalCase[];
  trials: EvalTrial[];
  gate: EvalGate;
  /** How the agent works now. */
  now: AgentVersion;
  /** What the last comparison that tried the present version said; empty when none did. */
  verdict: TrialVerdict;
  can_write: boolean;
  /** False for an agent that works with a person's access. */
  can_try: boolean;
  /** False for an agent that is changed in a file or a repository. */
  can_apply: boolean;
  max_cases: number;
}

/**
 * POST /api/agents/types/{typeId}/evals/trials. A field of the version left out is the agent's own,
 * and `digest` takes the version from one that the agent's runs had.
 */
export interface TrialWrite extends Partial<AgentVersion> {
  digest?: string;
  grader_model?: string;
  limit_usd: number;
}

/**
 * GET /api/agents/types/overview/{slug}?period=24h|7d|30d|90d
 *
 * What the agent Overview reads for one window. A part the caller may not read
 * is absent; a part that failed is absent and named in `failed`.
 */
export interface AgentOverviewResponse {
  period: AgentInsightsPeriod;
  /** The gateway insights of this one agent. Absent without agents:usage:read. */
  insights?: AgentInsightsResponse;
  runStats?: AgentRunStats;
  /** Parts that errored or timed out, as opposed to refused with 403, which are only absent. */
  failed?: ('insights' | 'runStats')[];
}

/** How long delivery payloads are kept. Mirrors Go: triggers.RetentionSettings. */
export interface TriggerRetention {
  payload_days: number;
  /** True while the organization has chosen nothing and takes the platform's time. */
  is_default: boolean;
}

/** Request body for POST /api/agents/types. */
export interface CreateAgentTypeRequest {
  /** The factory to make it in. Left out, it is in General. */
  factory_id?: string;
  /** Null takes the tenant's default. */
  repository_content?: boolean | null;
  name: string;
  slug: string;
  description?: string;
  system_prompt?: string;
  framework?: AgentFramework;
  /** Identity model. Omit for the default (autonomous). Immutable after creation. */
  identity_mode?: AgentIdentityMode;
  grant_scopes?: string[];
  connectivity?: Connectivity;
  connectors?: Connector[];
  /** Governed MCP tools the agent may call (mcp:<server>:<tool>:use). */
  mcp_tools?: string[];
  max_concurrent_runs?: number;
  /** 1 to 86400. Omit for the platform default. */
  idle_timeout_secs?: number;
  /** Loop-guard thresholds; an absent field takes the platform default. */
  guardrails?: AgentTypeGuardrails;
  model_id?: string;
  /** Absent or empty is the model's default. */
  reasoning_effort?: ReasoningEffort | '';
  run_model_choice?: RunModelChoice;
  /** Budget applied to the agent's policy grant. */
  budget?: AgentBudget;
  /** Environments to attach. One is the default. Omit for none (the keelgate base image). */
  environments?: AgentEnvironment[];
  /** Slugs of the skill bundles to assign. */
  bundles?: string[];
}

export type MentionKind =
  'skill' | 'command' | 'subagent' | 'tool' | 'repository' | 'object' | 'run' | 'agent' | 'file';

/** A thing a message tags; the text holds "@" and the label. */
export interface Mention {
  kind: MentionKind;
  id: string;
  label: string;
  /** Set by the platform on a recorded message, for a thing with an address outside it. */
  url?: string;
}

/** One thing a message to an agent can tag. */
export interface Mentionable {
  kind: MentionKind;
  id: string;
  label: string;
  detail?: string;
  url?: string;
  /** Why the agent cannot use it; absent when it can. */
  unavailable?: string;
}

/** Answer of GET /api/agents/types/:typeId/mentionables. */
export interface MentionablesResponse {
  groups: { kind: MentionKind; items: Mentionable[] | null; notice?: string }[];
}

/** Request body for POST /api/agents/types/:typeId/runs. */
export interface StartRunRequest {
  task?: string;
  mentions?: Mention[];
  /** "family/name", for this run only. */
  model_id?: string;
  reasoning_effort?: ReasoningEffort;
}

/**
 * A saved agent-builder form. Not an agent type: it holds no grant, provisions
 * nothing, and is private to its creator. The payload is a partially-filled
 * CreateAgentTypeRequest with no invariants — the reader must tolerate
 * anything. Mirrors Go:
 * agents.AgentTypeDraft.
 */
export interface AgentTypeDraft {
  id: string;
  tenant_id: string;
  created_by: string;
  payload: Partial<CreateAgentTypeRequest>;
  created_at: string;
  updated_at: string;
}

/**
 * Per-connector auto-egress entry — the hosts a connection's adapter implies.
 * Mirrors Go: agents.ConnectorEgress.
 */
export interface ConnectorEgress {
  connection: string;
  adapter: string;
  hosts: string[];
}

/** The hosts one attached environment contributes. Mirrors Go: agents.EnvironmentAccess. */
interface EnvironmentAccess {
  id: string;
  name: string;
  hosts: string[];
  /** The names and versions of the software its sandboxes start with, left out without any. */
  software?: string;
}

/**
 * The resolved, read-only view of what an agent type can actually reach, as
 * returned by GET /api/v1/agent-types/:id/effective-access. Folds together the
 * agent's own egress posture, its attached environments, and the auto-egress
 * implied by its connectors. Mirrors Go: agents.EffectiveAccess.
 */
export interface EffectiveAccess {
  /** true = open egress (reaches any host); `hosts` is empty in this case. */
  open: boolean;
  /** Hosts from the agent's own whitelist posture. */
  own_hosts: string[];
  /** What each attached environment contributes. */
  environments: EnvironmentAccess[];
  /** Union of every attached environment's hosts. */
  environment_hosts: string[];
  /** Per-connector auto-egress, grouped by connection. */
  connector_egress: ConnectorEgress[];
  /** Effective connectors (own + environment), with their granted actions. */
  connectors: Connector[];
  /** Deduplicated, sorted union of all reachable hosts (empty when open). */
  hosts: string[];
}

/**
 * Request body for POST /api/v1/agent-types/effective-access — the live-preview
 * endpoint. Resolves the effective-access view for a *draft* (unsaved)
 * connectivity config so the resolved panel can update as the user edits.
 * Mirrors Go: agents.EffectiveAccessPreviewRequest.
 */
export interface EffectiveAccessPreviewRequest {
  connectivity: Connectivity;
  connectors: Connector[];
  /** Environments to fold in. Omit or empty for none. */
  environments?: AgentEnvironment[];
}

/** Request body for PATCH /api/agents/types/:id. */
export interface UpdateAgentTypeRequest {
  /** Moves the agent to this factory, `general` for none. Its triggers go with it. */
  factory_id?: string;
  /** Saves a version that the agent's gate holds back because no comparison tried it. */
  untried_reason?: string;
  /** Null takes the tenant's default. */
  repository_content?: boolean | null;
  name?: string;
  description?: string;
  framework?: AgentFramework;
  system_prompt?: string;
  max_concurrent_runs?: number;
  /** Absent keeps the stored timeout; 0 returns to the platform default. */
  idle_timeout_secs?: number;
  /** Loop-guard thresholds; an absent field takes the platform default. */
  guardrails?: AgentTypeGuardrails;
  model_id?: string;
  /** Absent keeps the stored effort; empty returns to the model's default. */
  reasoning_effort?: ReasoningEffort | '';
  run_model_choice?: RunModelChoice;
  grant_scopes?: string[];
  /** Budget update: omit = unchanged; both limits zero = remove. */
  budget?: AgentBudget;
  connectivity?: Connectivity;
  connectors?: Connector[];
  /** Governed MCP tool grants; replaces the set. Omit = unchanged; [] clears. */
  mcp_tools?: string[];
  /** Replaces the attached environments. Omit leaves them unchanged. [] detaches all. */
  environments?: AgentEnvironment[];
  /** Replaces the assigned skill bundles. Omit leaves them unchanged. [] clears them. */
  bundles?: string[];
}

// ── Triggers ───────────────────────────────────────────────────────────────
//
// The Triggers feature starts agent runs automatically in response to external
// events. Three trigger kinds are supported: webhook, scheduled, and manual.
// Types mirror Go: internal/triggers.

/**
 * A webhook source is a registered inbound origin of webhook deliveries, such as
 * an Alertmanager or a generic sender. A GitHub, Slack, Plane, GitLab or
 * Atlassian source comes from an Integration. Mirrors Go: triggers.WebhookSource.
 */
export interface WebhookSource {
  id: string;
  tenant_id: string;
  name: string;
  /** Source adapter id: alertmanager, alert, generic, or github, slack, plane, gitlab and atlassian for an Integration's source. */
  provider: string;
  /** Read-only, set from the provider's adapter: `chat` for a chat platform, `alert` for a monitoring tool, else `webhook`. */
  category?: SourceCategory;
  config?: Record<string, unknown>;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  /**
   * Inbound requests that failed authentication. These never become
   * deliveries: a bad signature is an unauthenticated request, so recording
   * one as a row would let anyone on the internet grow the table. Surfaced
   * here so an admin with a wrong signing secret can still see it.
   */
  rejection_count?: number;
  /** Inbound requests that authenticated and were taken. */
  accepted_count?: number;
  /** Absent for requests taken before the time was recorded. */
  last_accepted_at?: string;
  last_rejection_at?: string;
  last_rejection_reason?: string;
  /** "declared" when the item is declared in the configuration repository and read-only here. */
  source?: ResourceSource;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
  /** The Integration that owns the source. Its signing secret comes from that Integration. */
  integration?: string;
}

/**
 * Response to source create/rotate. Mirrors Go: triggers.SourceResponse.
 * `secret` and `webhook_path` are returned ONCE (at create or secret rotation).
 */
export interface WebhookSourceResponse extends WebhookSource {
  /** Inbound path to configure on the provider; combine with the public base URL. */
  webhook_path: string;
  /** HMAC signing secret, shown once. Never returned on reads, nor when the provider issued it. */
  secret?: string;
}

/** Request body for POST /api/trigger-sources. */
export interface WebhookSourceCreateRequest {
  name: string;
  provider: string;
  config?: Record<string, unknown>;
  /** Write-only. A generic source with HMAC or Standard Webhooks may take a secret its sender issued. */
  signing_secret?: string;
}

/** Request body for PATCH /api/trigger-sources/:id. */
export interface WebhookSourceUpdateRequest {
  enabled?: boolean;
  rotate_secret?: boolean;
  /** Write-only. With `rotate_secret`, a secret the sender of a generic source issued. */
  signing_secret?: string;
  /** A generic source's attribution block. Replaces the stored one; `{}` removes it. */
  attribution?: Record<string, unknown>;
}

/** Trigger kind discriminant. */
export type TriggerKind = 'webhook' | 'scheduled' | 'manual' | 'event';

/** Cron schedule configuration for scheduled triggers. */
export interface ScheduleConfig {
  /** Standard 5-field cron expression (e.g. "0 9 * * 1-5"). */
  cron_expression: string;
  /** IANA timezone name (e.g. "Australia/Sydney"). */
  timezone: string;
  /**
   * Whether a fire missed while the platform was down runs on recovery.
   * Off by default: an agent doing real work twice is worse than not doing it,
   * and a long outage on a frequent schedule would dump a burst of runs.
   */
  catch_up?: boolean;
  /**
   * Runs in the agent's sandbox first. The agent starts only when it prints something. An update that leaves it out
   * keeps the stored one, and an empty one removes it.
   */
  command?: string;
  /** 1 to 600, 60 when absent. */
  command_timeout_seconds?: number;
}

/** Field types a manual trigger may declare. */
export type InputFieldType = 'text' | 'number' | 'boolean' | 'choice';

/**
 * One input a manual trigger accepts. The same declaration renders the console
 * form and validates the API call, so the two cannot drift.
 */
export interface InputField {
  name: string;
  type: InputFieldType;
  label?: string;
  description?: string;
  required?: boolean;
  default?: string;
  /** Permitted values when type is "choice". */
  choices?: string[];
}

/** Input declaration for a manual trigger. */
export interface ManualConfig {
  inputs?: InputField[];
}

/** Overflow behavior when a trigger is at its concurrency ceiling. */
export type TriggerOverflow = 'wait' | 'replace' | 'refuse';

/** Upcoming fire returned by the schedule preview. */
export interface SchedulePreviewFire {
  at: string;
  label: string;
}

/** Response to POST /api/v1/triggers/schedule-preview. */
export interface SchedulePreviewResponse {
  next_fires: SchedulePreviewFire[];
  timezone: string;
}

/** What kind of source a provider's adapter makes. Mirrors Go: triggers.CategoryChat, CategoryAlert, CategoryWebhook. */
export type SourceCategory = 'chat' | 'alert' | 'webhook';

/**
 * Who may fire a webhook or chat command trigger. A sender passes when its id
 * or any of its roles is listed; both lists empty means anyone. The API
 * refuses any other key.
 */
export interface SenderRestriction {
  ids?: string[];
  roles?: string[];
}

/** A role a provider reports for a sender, with the text the console shows. Mirrors Go: triggers.SenderRole. */
export interface SenderRole {
  value: string;
  label: string;
  description: string;
}

/** What a sender restriction on a provider's triggers may name. Mirrors Go: triggers.Senders. */
export interface TriggerSenders {
  /** Empty when the provider reports no roles. */
  roles: SenderRole[];
}

/** A text to paste into a tool. `[[address]]` and `[[secret]]` stand for those of the new source. */
export interface SourceTemplateCopy {
  label: string;
  text: string;
  /** The text that the tool fills in and sends. */
  payload?: boolean;
  /** The name of a text that the tool imports as a file. */
  file?: string;
}

/** A trigger to start from, with a template. */
export interface SourceTemplateTrigger {
  /** What it starts on, such as "A new incident". */
  name: string;
  event_type: string;
  match_condition?: Record<string, string[]>;
  alert_over?: TriggerAlertOver;
  max_parallel?: number;
  prompt: string;
}

/** GET /trigger-providers/templates: how to connect one tool, from the source to a trigger to start from. */
export interface SourceTemplate {
  id: string;
  name: string;
  icon: string;
  description: string;
  docs: string;
  /** The day the template was last compared with the tool's documentation. */
  checked: string;
  /** The day it last ran against a real account. Absent, it never did. */
  tried?: string;
  /** The version of the tool it ran against, for one that people host themselves. */
  tried_with?: string;
  source: { provider: string; config?: Record<string, unknown> };
  /** `takes_secret` asks for the secret that the tool made; it replaces the one of the new source. */
  steps: { text: string; copy?: SourceTemplateCopy[]; takes_secret?: boolean }[];
  triggers: SourceTemplateTrigger[];
  /** The page about the tool's own MCP server. */
  mcp_docs?: string;
}

/**
 * GET /trigger-sources/:id/event-types and GET /trigger-providers/:provider/event-types.
 * Declared types come from the provider's schema, observed ones from what a
 * source has sent; the provider endpoint has no observed types.
 */
export interface TriggerEventTypes {
  declared: string[];
  observed?: string[];
  category: SourceCategory;
  /** Present when the provider reports who caused an event, so a sender restriction applies. */
  senders?: TriggerSenders;
}

/** One field of a provider event, from its schema. Mirrors Go: triggers.Field. */
export interface TriggerField {
  /** Dotted path, e.g. `comment.body`, or `meta.event_type`. */
  path: string;
  group: string;
  description?: string;
  /** Allowed values, when the schema enumerates them. */
  enum?: string[];
  /** A family whose last segment is data, e.g. `commonLabels.<name>`. */
  pattern?: boolean;
}

/**
 * What a trigger does when an alert is over: `tell` sends the recovery to the open run of the alert, `cancel` also
 * drops a fire that has not started, `ignore` only records it. With any of them a repeat goes to that run too.
 */
export type TriggerAlertOver = 'tell' | 'cancel' | 'ignore';

/**
 * Burst coalescing for a webhook trigger. Fires that render the same `key`
 * within `window_seconds` start one run from the newest payload.
 */
export interface TriggerCoalesce {
  /** Template in the prompt_template syntax, at most 256 bytes. */
  key: string;
  /** 1..300. */
  window_seconds: number;
}

/** A trigger binds a firing condition to an agent. Mirrors Go: triggers.Trigger. */
export interface Trigger {
  id: string;
  tenant_id: string;
  /** "webhook" | "scheduled" | "manual" | "event" */
  kind: TriggerKind;
  /** Present for webhook triggers only. */
  source_id?: string;
  /** Set on a webhook trigger whose source was deleted. It does not fire and can only be disabled or deleted. */
  source_missing?: boolean;
  /** "declared" when the trigger is declared in the configuration repository and read-only here. */
  source?: ResourceSource;
  /** Set on a declared trigger of an import from a repository, which can be turned on and off here. */
  imported?: boolean;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
  name: string;
  agent_type_id: string;
  agent_slug: string;
  /** Present for webhook triggers only. */
  event_type?: string;
  /** field → allowed values; a delivery matches when every clause is satisfied. Webhook only. */
  match_condition?: Record<string, string[]>;
  /** field → substrings, matched ignoring case; omitted when unset. Webhook only. */
  match_contains?: Record<string, string[]>;
  prompt_template: string;
  /** Present for scheduled triggers only. */
  schedule_config?: ScheduleConfig;
  /** Present for manual triggers only: the inputs this trigger accepts. */
  manual_config?: ManualConfig;
  /** Webhook triggers only. */
  sender_restriction?: SenderRestriction;
  /** Webhook only, and only with overflow `wait`. Absent when off. */
  coalesce?: TriggerCoalesce;
  /** What a trigger on `alert.firing` does when the alert is over. Absent, it hears only the fires. */
  alert_over?: TriggerAlertOver;
  /**
   * What this trigger starts: "agent" for one agent, "routed" for a choice
   * among `routing.candidates` per delivery, "message" for a message and no run. A routed trigger has an empty
   * `agent_type_id` and `agent_slug`.
   */
  target_kind?: TriggerTargetKind;
  /** Webhook and event triggers only, set when `target_kind` is "routed". */
  routing?: TriggerRouting;
  /** Set when `target_kind` is "message": where it sends. */
  message?: TriggerMessage;
  /** Event triggers only: skip events about runs this trigger started or messaged. */
  ignore_own_runs?: boolean;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  /** Whether the caller may fire this trigger. Set on reads. */
  can_fire?: boolean;
  /** Whether the caller may edit and delete it, and turn it on and off. Set on reads. */
  can_edit?: boolean;
  can_switch?: boolean;

  /** Admission control: concurrency ceiling and what happens beyond it. */
  max_parallel?: number;
  overflow?: TriggerOverflow;
  max_queue_depth?: number;

  /** Delivery safety. Bounds the start request, which returns once the run is queued. A start that gets no answer is tried again, for up to a day after the arrival. */
  timeout_seconds?: number;
  dedupe_enabled?: boolean;
  autopause_enabled?: boolean;
  /** Start a delivery's run once more when the platform cut the first one off. Absent is off. */
  run_again_on_loss?: boolean;
  /** How long an idle run this trigger starts stays open. Absent takes the install default. */
  idle_timeout_secs?: number;
  consecutive_failures?: number;
  /**
   * Set when the platform disabled this trigger itself after sustained
   * failure, which the console shows differently from one a person turned off.
   */
  auto_paused_at?: string;
  /** Deliveries admitted and queued for this trigger, not yet started. */
  pending_count?: number;
  /** Recent activity. Set on the list read only. */
  stats?: TriggerStats;
}

/** The windows `GET /api/v1/triggers?window=` counts stats over. Mirrors Go: triggers.StatsWindow. */
export type TriggerStatsWindow = '24h' | '7d';

/**
 * One trigger's activity over the window, counted by its own outcome for each
 * delivery that reached it. Mirrors Go: triggers.TriggerStats.
 */
export interface TriggerStats {
  /** Newest delivery this trigger attempted a run for, over all history; declined outcomes do not count. */
  last_fired_at: string | null;
  deliveries: number;
  /** Dispatched or joined. */
  started: number;
  /** Failed, denied or dropped. */
  failed: number;
  /**
   * Counts by the trigger status `status=` filters a trigger's deliveries on: started, failed,
   * filtered, skipped, superseded, missed, verified. They sum to `deliveries`.
   */
  status_counts: Record<string, number>;
  /**
   * Buckets aligned to UTC, oldest first, from the one holding the window's start to the one
   * holding now: thirteen of two hours for 24h, fifteen of twelve hours for 7d.
   */
  buckets: TriggerStatsBucket[];
}

/** Mirrors Go: triggers.StatsBucket. */
export interface TriggerStatsBucket {
  start: string;
  started: number;
  failed: number;
  other: number;
}

/** The tenant's trigger activity over the window. Mirrors Go: triggers.TenantTriggerStats. */
export interface TenantTriggerStats {
  deliveries: number;
  started: number;
  failed: number;
  /** Delivery arrival to run start, over started outcomes; null when nothing started. */
  dispatch_p50_ms: number | null;
  dispatch_p95_ms: number | null;
}

/** What a trigger starts. Mirrors Go: triggers.TargetKindAgent, TargetKindRouted, TargetKindMessage. */
export type TriggerTargetKind = 'agent' | 'routed' | 'message';

/** Where a message trigger sends. Mirrors Go: triggers.MessageTarget. */
export interface TriggerMessage {
  channel: 'slack' | 'webhook';
  /** Slack only: the integration's name and the channel's id. */
  integration?: string;
  slack_channel?: string;
  /** Web address only: its host. The address itself is never read back. */
  url_host?: string;
  /** Only in the answer to the request that set the address. */
  signing_key?: string;
}

/** Sets where a message goes. `url` is write-only. Mirrors Go: triggers.MessageRequest. */
export interface TriggerMessageRequest {
  channel: 'slack' | 'webhook';
  integration?: string;
  slack_channel?: string;
  url?: string;
}

/** How a routed trigger's model is asked. Mirrors Go: triggers.RouterDecision, RouterChat. */
export type TriggerRouterKind = 'decision' | 'chat';

/** How sure a language model router says it is. */
export type TriggerRouteLevel = 'high' | 'medium' | 'low';

/** A router's answer for one candidate and what came of it. Mirrors Go: triggers.RoutePick. */
export interface TriggerRoutePick {
  agent_type_id: string;
  chosen: boolean;
  /** A decision model's probability. */
  probability?: number;
  /** A language model's confidence word and short reason. */
  level?: TriggerRouteLevel;
  reason?: string;
  /** Absent until a chosen agent is started or joined. */
  status?: 'started' | 'joined' | 'failed';
  run_id?: string;
  error?: string;
}

/** Request body for POST /api/triggers/routing/preview. Exactly one of delivery_id and text. */
export interface TriggerRoutingPreviewRequest {
  routing: TriggerRouting;
  kind: TriggerKind;
  prompt_template: string;
  delivery_id?: string;
  text?: string;
}

/** How sure the router model must be before a delivery is routed. */
export type TriggerRoutingConfidence = 'strict' | 'balanced' | 'loose';

/** A routed trigger's routing object. Mirrors Go: triggers.RoutingConfig. */
export interface TriggerRouting {
  /** Agent type ids a delivery may start or join, 1..20. */
  candidates: string[];
  /** The router model's catalog id, e.g. "liquid/d1". */
  model: string;
  /** Read from the model; a request that names it is only checked. */
  router?: TriggerRouterKind;
  /** The router may start up to 3 agents. Such a trigger joins no run. */
  multiple?: boolean;
  confidence: TriggerRoutingConfidence;
  /** The candidate that takes a delivery routing is unsure about; null starts no run. */
  fallback_agent_type_id: string | null;
  /** Lets a delivery join an open run. Omitted on a request, it is on. */
  join_runs?: boolean;
  /** Template in the prompt_template syntax; a match joins that key's open run. */
  join_key?: string;
}

/**
 * An agent type as the routing step lists it. Mirrors Go:
 * triggers.RoutingCandidate, from GET /api/v1/triggers/routing/candidates.
 */
export interface TriggerRoutingCandidate {
  /** The factory it is in, empty for General. */
  factory_id?: string;
  id: string;
  slug: string;
  name: string;
  description: string;
  identity_mode?: AgentIdentityMode;
  /** The caller holds the agent's run scopes and the agent is not delegated. */
  runnable: boolean;
  /** Why a non-runnable agent cannot be a candidate. */
  reason?: string;
}

/**
 * Outcomes of a routing decision. Mirrors Go: triggers.RouteOutcome*. `no_run` is a router that
 * was unsure without a fallback, `no_work` one that is sure the message asks for no work.
 */
export type TriggerRouteOutcome = 'new_run' | 'joined_run' | 'fallback_run' | 'no_run' | 'no_work';

/**
 * What a routed trigger decided for one delivery, on its delivery run row.
 * Mirrors Go: triggers.RoutingDecision.
 */
export interface TriggerRoutingDecision {
  outcome: TriggerRouteOutcome;
  /** Absent on a decision recorded before routers had a kind. */
  router?: TriggerRouterKind;
  preset?: TriggerRoutingConfidence;
  candidates?: TriggerRoutePick[];
  key_matched: boolean;
  join_key: string | null;
  /** Null when the join key decided without a model call. */
  model: string | null;
  /** The agent that received the delivery. */
  agent_type_id: string | null;
  /** The chosen option's probability. */
  probability: number | null;
  threshold: number | null;
  /** Probabilities keyed by agent type id, and by run id ("new" for a new run). */
  scores: { agents?: Record<string, number>; runs?: Record<string, number> };
  /** below_threshold, decision_failed or run_closed. */
  fallback_reason: string | null;
  error: string | null;
}

/** Request body for POST /api/triggers. */
export interface TriggerCreateRequest {
  /**
   * Trigger kind. Defaults to "webhook" when omitted for backward compatibility.
   */
  kind?: TriggerKind;
  /** Required for webhook triggers. */
  source_id?: string;
  name: string;
  /** Required unless `target_kind` is "routed". */
  agent_type_id?: string;
  /** Defaults to "agent". "routed" needs `routing`. */
  target_kind?: TriggerTargetKind;
  routing?: TriggerRouting;
  /** With `target_kind` "message", on webhook and event triggers. An empty `prompt_template` is then the default text. */
  message?: TriggerMessageRequest;
  /** The factory of a trigger that sends a message. Any other is in the factory of its agents. */
  factory_id?: string;
  /**
   * Ignored by the backend, which resolves the canonical slug from
   * `agent_type_id` server-side. Optional and retained only for backward
   * compatibility — do not rely on it being honored.
   */
  agent_slug?: string;
  /** Required for webhook triggers. */
  event_type?: string;
  match_condition?: Record<string, string[]>;
  match_contains?: Record<string, string[]>;
  prompt_template: string;
  /** Required for scheduled triggers. */
  schedule_config?: ScheduleConfig;
  /** For manual triggers: the inputs the console form and the API validate. */
  manual_config?: ManualConfig;
  /** Webhook only. */
  sender_restriction?: SenderRestriction;
  /** Webhook only, and only with overflow `wait`. Both fields are required together. */
  coalesce?: TriggerCoalesce;
  /** On `alert.firing` of an alert source only, and only with overflow `wait`. */
  alert_over?: TriggerAlertOver;
  /** Event triggers only. Omitted, it is on. */
  ignore_own_runs?: boolean;
  // ── Admission control (all optional; defaults per kind when omitted) ──
  /** Concurrency ceiling, 1..16. */
  max_parallel?: number;
  /** What happens to an arrival beyond the ceiling. */
  overflow?: 'wait' | 'replace' | 'refuse';
  /** Queue bound when overflow is 'wait', 1..500. */
  max_queue_depth?: number;
  /** How long one start request may take, 5..600 seconds. It does not limit how long a delivery waits. */
  timeout_seconds?: number;
  dedupe_enabled?: boolean;
  autopause_enabled?: boolean;
  /** Start a delivery's run once more when the platform cut the first one off. Absent is off. */
  run_again_on_loss?: boolean;
  /** 1 to 86400. Absent takes the install default. */
  idle_timeout_secs?: number;
}

/** Request body for PATCH /api/triggers/:id. */
export interface TriggerUpdateRequest {
  name?: string;
  event_type?: string;
  match_condition?: Record<string, string[]>;
  /** Replaces the contains filters when present; `{}` removes them. */
  match_contains?: Record<string, string[]>;
  prompt_template?: string;
  enabled?: boolean;
  /** For scheduled triggers: update the cron schedule. */
  schedule_config?: ScheduleConfig;
  /** Webhook only. Replaces the restriction; both lists empty removes it. */
  sender_restriction?: SenderRestriction;
  /** Webhook only. Replaces the setting; `{}` removes it; omit to leave it alone. */
  coalesce?: TriggerCoalesce | Record<string, never>;
  /** Replaces the setting; an empty string removes it. */
  alert_over?: TriggerAlertOver | '';
  /** Switches between one agent and routing; the new target goes in the same request. */
  target_kind?: TriggerTargetKind;
  /** Replaces the agent of a trigger that starts one agent. */
  agent_type_id?: string;
  /** Routed triggers only. Replaces the stored routing object. */
  routing?: TriggerRouting;
  /** Message triggers only. Replaces where it sends. */
  message?: TriggerMessageRequest;
  /** Event triggers only. */
  ignore_own_runs?: boolean;
  /**
   * Suppress a repeat of a delivery already seen. Omit to leave unchanged: a
   * PATCH that only renames a trigger must not re-arm its safety settings.
   */
  dedupe_enabled?: boolean;
  /** Disable the trigger automatically after repeated consecutive failures. */
  autopause_enabled?: boolean;
  /** Start a delivery's run once more when the platform cut the first one off. Absent is off. */
  run_again_on_loss?: boolean;
  // ── Admission tuning (same bounds as create; applies to the next delivery) ──
  max_parallel?: number;
  overflow?: 'wait' | 'replace' | 'refuse';
  max_queue_depth?: number;
  timeout_seconds?: number;
  /** 1 to 86400. 0 clears it, back to the install default. */
  idle_timeout_secs?: number;
}

/** Request body for POST /api/triggers/:id/fire (manual triggers only). */
export interface TriggerFireRequest {
  /** Values substituted into {{ var.key }} placeholders in the prompt template. */
  variables?: Record<string, string>;
}

/** Response from POST /api/triggers/:id/fire. */
export interface TriggerFireResponse {
  delivery_id: string;
  run_id: string;
}

/** GET /api/v1/triggers: the triggers with their stats, and the tenant's stats. */
export interface TriggerList {
  triggers: Trigger[];
  /** Null when the API answered without tenant stats. */
  stats: TenantTriggerStats | null;
}

/** One page of deliveries, newest first. `next_cursor` is null on the last page. */
export interface TriggerDeliveryPage {
  deliveries: TriggerDelivery[];
  next_cursor: string | null;
}

/** A durable record of a trigger delivery and its outcome. Mirrors Go: triggers.Delivery. */
export interface TriggerDelivery {
  id: string;
  tenant_id: string;
  /** "webhook" | "scheduled" | "manual" | "event" */
  kind: TriggerKind;
  /** Present for webhook deliveries. */
  source_id?: string;
  /** The matched trigger (all kinds). */
  trigger_id?: string;
  /** Denormalised name of the matched trigger, so a feed can name it without a lookup. */
  trigger_name?: string;
  provider_delivery_id?: string;
  event_type?: string;
  /** The platform event an event delivery fired on. */
  event_id?: string;
  /**
   * What happened to the arrival itself. Derived from the per-trigger outcomes
   * in `runs` once the fan-out completes, never authored independently.
   *
   * verified | dispatched | skipped | failed | duplicate | missed.
   *
   * Deliberately absent: failed authentication. A bad signature is an
   * unauthenticated request, counted on the source rather than recorded here,
   * so every delivery is an arrival that authenticated.
   */
  status: string;
  run_id?: string;
  error?: string;
  payload_excerpt?: string;
  /** Full captured body, nulled once past the tenant's retention window. */
  payload?: string;
  payload_bytes?: number;
  payload_purged?: boolean;
  /** Why a non-dispatch arrival ended as it did (duplicate, missed). */
  reason?: string;
  /** The delivery this one re-runs; a redelivery references, never edits. */
  redelivery_of?: string;
  /** Principal ID of the caller who fired a manual trigger. */
  fired_by?: string;
  /** Cron tick time for scheduled trigger deliveries. */
  scheduled_at?: string;
  /** Who caused a delivery of an Integration's source. Absent for every other delivery. */
  sender?: TriggerDeliverySender;
  received_at: string;
  /** One entry per matched trigger — the complete per-trigger dispatch record. */
  runs?: TriggerDeliveryRun[];
  /** One entry per coalescing trigger this delivery matched. */
  coalesce_keys?: TriggerDeliveryCoalesceKey[];
}

/**
 * Who caused a delivery, as the outside system names them, and the person they were matched to.
 * Mirrors Go: triggers.DeliverySender.
 */
export interface TriggerDeliverySender {
  /** The account's id in the outside system. Never shown. */
  external_id: string;
  /** The account's name in the outside system. */
  name?: string;
  /** Set when `match` is link or email. */
  user_id?: string;
  /** The matched person's display name. */
  user_name?: string;
  /** Empty when no trigger matched the delivery and the sender was not looked up. */
  match?: 'link' | 'email' | 'none' | '';
}

/** The coalescing key one trigger rendered for a delivery. */
export interface TriggerDeliveryCoalesceKey {
  trigger_id: string;
  /** Absent when `key_too_long` is set. */
  key?: string;
  /** The rendered key exceeded 256 bytes, so this fire did not coalesce. */
  key_too_long?: boolean;
}

/** A single matched-trigger dispatch within a delivery. */
export interface TriggerDeliveryRun {
  id: string;
  delivery_id: string;
  trigger_id: string;
  /** Denormalised name of this entry's trigger. */
  trigger_name?: string;
  /** Present when the run started; absent when the dispatch failed. */
  run_id?: string;
  /**
   * What happened for this trigger:
   * dispatched | joined | unrouted | failed | filtered | denied | superseded |
   * dropped | paused | cancelled | over_limit | alert_over | sent | repeated | no_work. `alert_over` is the end
   * of an alert that no run had to be told of; it counts as skipped. `over_limit` started nothing, as the
   * ticket or the factory is at its limit, which `error` names; it counts as skipped. `no_work` is a schedule whose command
   * found no work: `run_id` is then the run that was checked, which is deleted. `sent` is a message that went out and
   * `repeated` one left out, since the same was said within the hour. `cancelled` means the trigger was deleted while
   * the fire waited; it counts as skipped, not failed. `joined` sent the delivery to a run already working;
   * `unrouted` started nothing under a routed trigger's no-run fallback, or
   * because the message asks for no work.
   *
   * This is the level admission control, auto-pause and the console's
   * per-trigger badges act on.
   */
  status: string;
  error?: string;
  /** Id of the delivery whose fire replaced this one; set when `status` is `superseded`. */
  superseded_by?: string;
  /** The decision a routed trigger made for this delivery. */
  routing?: TriggerRoutingDecision;
  created_at: string;
}

/**
 * An agent type's loop-guard thresholds.
 * Each warn is at least 1 and each pause is greater than its warn.
 */
export interface AgentTypeGuardrails {
  repeated_call_warn?: number;
  repeated_call_pause?: number;
  wait_rearm_warn?: number;
  wait_rearm_pause?: number;
}

// ── Skills ──────────────────────────────────────────────────────────────
// Mirrors the skills-service JSON (backend/internal/skills): GET /v1/marketplaces, /v1/marketplaces/skills,
// /v1/marketplaces/{slug}/skills/{path} and its ?file= form.

/** Whether a Marketplace's content is the organisation's own or third-party, not repository visibility. */
export type MarketplaceOrigin = 'internal' | 'external';

export interface Marketplace {
  /** The SkillMarketplace resource name. */
  slug: string;
  origin: MarketplaceOrigin;
  /** The repository name. Not unique across owners. */
  name: string;
  /** `owner/repo`. */
  repository: string;
  /** The ref the resource names, or `""` for the default branch. */
  ref: string;
  /** Null until the Marketplace's list has been read into the cache, as are syncedAt and skillCount. */
  commit: string | null;
  syncedAt: string | null;
  skillCount: number | null;
}

export interface MarketplaceList {
  marketplaces: Marketplace[];
}

export interface SkillSummary {
  /** The Marketplace slug. With `path`, the skill's identity. */
  marketplace: string;
  /** The skill's folder path in the repository. */
  path: string;
  name: string;
  /** The first `# ` heading of SKILL.md, or `name`. */
  title: string;
  description: string;
  version: string | null;
  tags: string[];
  tools: string[];
  /** `disable-model-invocation: true`: only a user can start the skill. */
  manualOnly: boolean;
}

/** GET /v1/marketplaces/skills: one page across the tenant's Marketplaces, one Marketplace or a set of keys. */
export interface SkillsPage {
  skills: SkillSummary[];
  total: number;
  offset: number;
  limit: number;
  /** Marketplaces left out of an all-Marketplaces page because they could not be read. */
  failures?: { marketplace: string; message: string }[];
}

/** A supporting file in a skill folder, listed without its content. */
export interface SkillFileEntry {
  /** Relative to the skill folder. */
  path: string;
  /** Bytes. */
  size: number;
  executable?: boolean;
  /** A file a harness would run, derived by skills-service. */
  script?: boolean;
  type?: SkillFileType;
}

export type SkillFileType = 'text' | 'image' | 'binary';

export interface SkillFrontmatterEntry {
  key: string;
  /** Nested values as compact JSON or YAML text. */
  value: string;
}

/** A file that a skill's Markdown names. */
export interface SkillReference {
  path: string;
  from: string;
  line: number;
  status: 'ok' | 'missing' | 'outside';
}

export interface SkillOmittedFile {
  path: string;
  reason: string;
}

export interface Skill {
  marketplace: string;
  path: string;
  name: string;
  title: string;
  description: string;
  origin: MarketplaceOrigin;
  repository: string;
  /** The web address `repository` is below, which GitHub Enterprise Server has of its own. */
  githubWebUrl: string;
  ref: string;
  commit: string;
  /** The same frontmatter values as the skill's list item. */
  version: string | null;
  tags: string[];
  tools: string[];
  manualOnly: boolean;
  /** The full SKILL.md, frontmatter included. */
  content: string;
  /** The other files, in path order. */
  files: SkillFileEntry[];
  /** In file order. */
  frontmatter?: SkillFrontmatterEntry[];
  references?: SkillReference[];
  /** The plugins that hold this skill. */
  plugins?: PluginRef[];
  omitted?: SkillOmittedFile[];
}

/** GET /v1/marketplaces/{slug}/skills/{path}?file={path}: one supporting file. */
export interface SkillFile {
  path: string;
  /** Text as is, an image in base64. Empty for a binary file or one that is too large. */
  content: string;
  encoding?: '' | 'base64';
  mediaType?: string;
  type?: SkillFileType;
  size?: number;
  tooLarge?: boolean;
}

// ── Plugins ─────────────────────────────────────────────────────────────
// Mirrors skills-service: /v1/plugins.

export type PluginComponentKind =
  | 'command'
  | 'agent'
  | 'rule'
  | 'hook'
  | 'mcp_server'
  | 'lsp_server'
  | 'output_style'
  | 'app'
  | 'extension'
  | 'theme'
  | 'monitor'
  | 'workflow'
  | 'bin'
  | 'channel'
  | 'eval'
  | 'mod'
  | 'other';

export type HarnessId = 'claude-code' | 'codex' | 'evo';

/** What one harness does with a skill or a part of a plugin. */
export interface PluginUse {
  harness: HarnessId;
  state: 'yes' | 'accept' | 'gateway' | 'no';
  /** A plain sentence, set for `no` and where a limit applies. */
  note?: string;
}

export interface PluginCommandPart {
  argumentHint?: string;
  tools?: string[];
  /** Byte offset after the frontmatter in `file`, as for the other `bodyStart`s. */
  bodyStart: number;
}

export interface PluginAgentPart {
  tools?: string[];
  model?: string;
  format?: string;
  bodyStart: number;
}

export interface PluginRulePart {
  always?: boolean;
  globs?: string[];
  bodyStart: number;
}

export interface PluginHookPart {
  event: string;
  matcher?: string;
  type: string;
  command?: string;
  args?: string[];
  timeoutSecs?: number;
  if?: string;
  async?: boolean;
  format: string;
}

/** An environment value or header. A credential never has a value. */
export interface PluginServerValue {
  name: string;
  value?: string;
  credential?: boolean;
  /** The sandbox's variable an environment entry takes its value from. */
  variable?: string;
  prefix?: string;
}

export interface PluginServerPart {
  transport: 'stdio' | 'http' | 'sse';
  command?: string;
  args?: string[];
  cwd?: string;
  env?: PluginServerValue[];
  url?: string;
  headers?: PluginServerValue[];
  placeholders?: string[];
}

/** One part of a plugin. Only the object of its kind is present. */
export interface PluginComponent {
  /** The author's file, where `file` was made from it, such as a Codex agent kept in TOML. */
  sourceFile?: string;
  /** `<kind>:<name>`, unique in a plugin. */
  id: string;
  kind: PluginComponentKind;
  name: string;
  description?: string;
  file: string;
  /** Why the part cannot be used at all. */
  problem?: string;
  /** The name the harness gives it, where that differs from `name`. */
  nativeName?: string;
  /** The keys of the plugin options the part uses. */
  options?: string[];
  command?: PluginCommandPart;
  agent?: PluginAgentPart;
  rule?: PluginRulePart;
  hook?: PluginHookPart;
  server?: PluginServerPart;
}

/** Of a hook or a local server: the digest to accept, and who accepted it. */
export interface PluginAcceptance {
  digest: string;
  accepted: boolean;
  acceptedBy?: SkillPerson;
  acceptedAt?: string;
  /** An acceptance exists for an older digest. */
  outdated?: boolean;
}

/** A header of a remote server. A secret is a credential with the option that fills it. */
export interface PluginConnectionHeader extends PluginServerValue {
  option?: string;
  /** The option's title. */
  label?: string;
}

/** A remote server's address and headers. */
export interface PluginServerAddress {
  url: string;
  headers?: PluginConnectionHeader[];
}

/** Whether an MCP server of the tool gateway stands for a plugin's remote server. */
export interface PluginConnection {
  state: 'connected' | 'not_connected' | 'changed' | 'impossible';
  reason?: string;
  /** The MCP server's name. */
  server?: string;
  /** The current digest, which a connect sends back. */
  digest?: string;
  connectedBy?: SkillPerson;
  connectedAt?: string;
  previous?: PluginServerAddress;
}

export interface PluginDetailComponent extends PluginComponent {
  uses: PluginUse[];
  acceptance?: PluginAcceptance;
  /** Why the part stays off, such as an empty option. */
  blocked?: string;
  /** Of a remote server. */
  connection?: PluginConnection;
  /** A remote server's address with the option values in place. */
  filled?: PluginServerAddress;
}

export type PluginOptionType = 'string' | 'number' | 'boolean' | 'directory' | 'file' | 'array';
export type PluginOptionValue = string | number | boolean | (string | number)[];

/** A setting a plugin declares. A sensitive one never has a value or a default. */
export interface PluginOption {
  key: string;
  type: PluginOptionType;
  title: string;
  description?: string;
  required: boolean;
  sensitive: boolean;
  /** Always a text, such as `"true"`, whatever the type. */
  default?: string;
  choices?: string[];
  multiple?: boolean;
  min?: number | null;
  max?: number | null;
}

export interface PluginDetailOption extends PluginOption {
  value?: PluginOptionValue;
  set: boolean;
  /** Component ids. */
  usedBy: string[];
  updatedBy?: SkillPerson;
  updatedAt?: string;
}

/** PUT /v1/plugins/{source}/{name}/options. Null clears a value. */
export interface PluginOptionsRequest {
  values: Record<string, PluginOptionValue | null>;
}

/** PUT and DELETE /v1/plugins/{source}/{name}/servers/{server}. */
export interface PluginConnectRequest {
  /** The MCP server's name. */
  server: string;
  digest: string;
}

export interface PluginDependency {
  name: string;
  marketplace?: string;
  version?: string;
  status: 'present' | 'missing';
}

export interface PluginRef {
  source: string;
  name: string;
}

/** Counts of parts by kind, `skill` included. */
export type PluginCounts = Partial<Record<PluginComponentKind | 'skill', number>>;

export interface PluginProgramCounts {
  total: number;
  accepted: number;
}

export interface PluginSummary extends PluginRef {
  sourceName: string;
  title: string;
  description: string;
  version: string;
  format: string;
  repository: string;
  folder: string;
  commit: string;
  updateAvailable: boolean;
  counts: PluginCounts;
  programs: PluginProgramCounts;
  /** Remote servers. */
  servers?: { total: number; connected: number; changed: number };
  bundles: { slug: string; name: string }[];
}

export interface PluginList {
  plugins: PluginSummary[];
}

export interface PluginSkill {
  path: string;
  name: string;
  title: string;
  description: string;
  folder: string;
  files: number;
  manualOnly: boolean;
}

export interface PluginDetail extends PluginSummary {
  githubWebUrl: string;
  origin: MarketplaceOrigin;
  author?: { name: string; url?: string };
  license?: string;
  homepage?: string;
  keywords?: string[];
  manifestPath?: string;
  /** Raw JSON text. */
  manifest?: string;
  readme?: string;
  skills: PluginSkill[];
  skillUses: PluginUse[];
  components: PluginDetailComponent[];
  files: SkillFileEntry[];
  omitted: SkillOmittedFile[];
  options?: PluginDetailOption[];
  dependencies?: PluginDependency[];
  /** The hosts the manifest says the plugin calls. */
  network?: string[];
  warnings?: string[];
  /** False for a plugin imported before its files and components were kept. */
  complete: boolean;
  updatedBy?: SkillPerson;
  updatedAt?: string;
}

export interface PluginProgramAccept {
  id: string;
  digest: string;
}

/** PUT /v1/plugins/{source}/{name}/programs. */
export interface PluginProgramsRequest {
  accept?: PluginProgramAccept[];
  revoke?: string[];
}

/** What a run started with: its bundles, and each distinct skill with its commit or why it was not delivered. */
export interface RunSkills {
  /** A bundle's name is empty when the skills could not be loaded at all. */
  bundles: { slug: string; name?: string; skills: BundleSkillRef[] }[];
  skills: {
    marketplace: string;
    path: string;
    name?: string;
    commit?: string;
    bundles: string[];
    /** Completed loads of this delivered revision. Absent when usage was not tracked. */
    invocations?: number;
    /** The SHA-256 of the skill's manifest, for a delivered skill. */
    digest?: string;
    /** Set for a skill not delivered, such as `marketplace_unavailable` or `duplicate_name`. */
    error?: string;
    /** Set for a skill that a plugin brought. */
    plugin?: string;
    pluginSource?: string;
  }[];
  plugins?: RunPlugin[];
  /** `skills_unavailable` when the run's skills could not be loaded; it then started with none. */
  error?: string;
}

export interface RunPluginPart {
  id: string;
  kind: PluginComponentKind;
  name: string;
  status: 'delivered' | 'not_accepted' | 'unused' | 'gateway' | 'blocked';
  note?: string;
  /** The file the part comes from. */
  file?: string;
}

/** A plugin a run started with, and what became of each of its parts. */
export interface RunPlugin extends PluginRef {
  title?: string;
  version?: string;
  commit?: string;
  bundles: string[];
  parts: RunPluginPart[];
  digest?: string;
  /** Set for a plugin the run's repository brought, which no catalog holds. */
  origin?: 'repository';
  repository?: string;
  /** The values of the options that are not secret. */
  options?: Record<string, string>;
  /** `plugin_unavailable` or `too_large`. */
  error?: string;
}

export interface SkillUsageTotals {
  attached: number;
  used: number;
  calls: number;
  latest?: string;
}

export interface SkillUsageGroup extends SkillUsageTotals {
  /** A Marketplace and path, an agent ID or a bundle slug. */
  key: string;
  name: string;
}

/** GET /api/v1/runs/skill-usage. Run history filters apply only to matches and runs. */
export interface SkillUsageResponse {
  total: SkillUsageTotals;
  single: number;
  repeats: number;
  buckets: { at: number; attached: number; used: number }[];
  agents: SkillUsageGroup[];
  skills: SkillUsageGroup[];
  bundles: SkillUsageGroup[];
  matches: number;
  runs: {
    id: string;
    at: number;
    title: string;
    agent: string;
    agent_slug: string;
    calls: number;
    skills: { key: string; name: string; count: number }[];
    bundles: string[];
    name?: string;
    marketplace?: string;
    commit?: string;
  }[];
}

/** A skill in a bundle, by its Marketplace slug and folder path. */
export interface BundleSkillRef {
  marketplace: string;
  path: string;
}

/**
 * A skill of a bundle as GET /v1/bundles returns it. `skill` is null and `commit` empty while the
 * skill's Marketplace cannot be read. A skill the Marketplace no longer serves is left out.
 */
export interface BundleSkill extends BundleSkillRef {
  skill: SkillSummary | null;
  /** The Marketplace's `owner/repo`. */
  repository: string;
  ref: string;
  /** The commit a run would get now. */
  commit: string;
}

/** GET /v1/bundles/{slug}. A `declared` bundle is declared in git and refuses API writes. */
export interface SkillBundle {
  id: string;
  slug: string;
  name: string;
  description: string;
  skills: BundleSkill[];
  plugins?: BundlePlugin[];
  source: ResourceSource;
  repository?: string;
  createdAt: string;
  updatedAt: string;
  /** Set for a bundle made from an imported plugin. */
  fromPlugin?: { source: string; plugin: string; edited: boolean };
}

/** A whole plugin in a bundle. */
export interface BundlePlugin extends PluginRef {
  title: string;
  version: string;
  commit: string;
  counts: PluginCounts;
  programs: PluginProgramCounts;
  skills: BundleSkill[];
  /** Short lines of what each harness leaves out, such as "3 hooks". */
  uses: Partial<Record<HarnessId, string[]>>;
  /** Its remote servers that a harness can use. */
  servers: BundlePluginServer[];
  /** Per harness, the programs it runs once accepted and nobody accepted yet. */
  toAccept: Partial<Record<HarnessId, number>>;
  missing: boolean;
}

/** A remote server of a bundle's plugin, with the MCP server it was connected as. */
export interface BundlePluginServer {
  name: string;
  state: PluginConnection['state'];
  server?: string;
}

/**
 * GET /v1/bundles, in slug order. The API's `failures` are left out: a skill whose Marketplace
 * cannot be read says so on its own row.
 */
export interface SkillBundleList {
  bundles: SkillBundle[];
}

/** POST /v1/bundles. */
export interface CreateBundleRequest {
  slug: string;
  name: string;
  description: string;
  skills: BundleSkillRef[];
  plugins?: PluginRef[];
}

/** PATCH /v1/bundles/{slug}. A missing field is left unchanged; `skills` replaces the list. */
export interface UpdateBundleRequest {
  name?: string;
  description?: string;
  skills?: BundleSkillRef[];
  /** Membership changes apply to the stored list, including any refs omitted from reads. */
  add_skills?: BundleSkillRef[];
  remove_skills?: BundleSkillRef[];
  /** As `skills`, `add_skills` and `remove_skills`. */
  plugins?: PluginRef[];
  add_plugins?: PluginRef[];
  remove_plugins?: PluginRef[];
}

// ---------------------------------------------------------------------------
// Events domain  (keelgate-events)
// ---------------------------------------------------------------------------

export type EventPrincipalType = 'USER' | 'AGENT' | 'TRIGGER' | 'SYSTEM';

/** One CloudEvents 1.0 event with the keelgate extension attributes. */
export interface KeelgateEvent {
  specversion: string;
  id: string;
  source: string;
  type: string;
  subject: string;
  time: string;
  datacontenttype: string;
  keelgatetenant: string;
  keelgateprincipal: string;
  keelgateprincipaltype: EventPrincipalType;
  /** The principal's display name at publish time; empty when the claims had none. */
  keelgateprincipalname?: string;
  keelgatedelegator?: string;
  keelgaterun?: string;
  keelgateagent?: string;
  keelgatecausedby?: string;
  keelgatechaindepth: number;
  keelgatetriggers?: string[];
  traceparent?: string;
  data: {
    entity: Record<string, unknown>;
    changed?: string[];
    entity_version?: number;
    occurred_at: string;
  };
}

/** One event in the log, as `GET /v1/events` and the stream return it. */
export interface EventRecord {
  seq: number;
  recorded_at: string;
  event: KeelgateEvent;
}

/** GET /v1/events: a page of events, newest first. */
export interface EventPage {
  events: EventRecord[];
  next_cursor: string | null;
}

// ---------------------------------------------------------------------------
// Integrations domain  (keelgate-agents read API, identity account links)
// ---------------------------------------------------------------------------

export type IntegrationProvider =
  'github' | 'slack' | 'plane' | 'gitlab' | 'atlassian' | 'servicenow';

/** Something an admin must act on. An integration that works has none. */
export interface IntegrationFault {
  /** `expiring` works still. */
  kind: 'needs_setup' | 'invalid_manifest' | 'out_of_sync' | 'failing' | 'expiring';
  /** A few words for a table cell. */
  reason: string;
  /** One sentence that states the resource and the cause. */
  message: string;
}

/** One integration as `GET /api/v1/integrations` and `GET /api/v1/integrations/{name}` return it. */
export interface Integration {
  name: string;
  provider: IntegrationProvider;
  /** The outside account's label, such as a GitHub organization or a Slack workspace. */
  display_name: string;
  repository: string;
  /** The projected child names. A child the integration does not project is an empty string. */
  trigger_source: string;
  connection: string;
  mcp_server: string;
  webhook_path: string;
  account_linking: { enabled: boolean; email_matching: boolean };
  triggers: number;
  agents: number;
  fault?: IntegrationFault;
  /** The last check of a GitHub integration by using it. Absent before the first one and for others. */
  check?: IntegrationCheck;
  /** `declared`: written in a file. `console`: created in the console, where it can be changed. */
  source: 'declared' | 'console';
  /** `connecting`: saved, and not yet part of the running configuration. */
  state: 'connecting' | 'connected';
  /** Present only when `source` is `console`. */
  console?: IntegrationConsole;
}
/** When an integration was checked by using it. */
export interface IntegrationCheck {
  /** The last check that got an answer. Absent when none did. */
  checked_at?: string;
  /** False when the last check got no answer, so that `checked_at` is from an earlier one. */
  answered: boolean;
}
/** What the console knows about an integration that was created in it. */
export interface IntegrationConsole {
  /** A write names the version it changes, so a change made by someone else is not overwritten. */
  version: number;
  created_by: string;
  created_at: string;
  updated_at: string;
  credential_updated_at: string;
  account_linking: boolean;
  tools: boolean;
  feedback: boolean;
  /** The App's settings page on GitHub. */
  settings_url: string;
  /** Where the App's repositories are chosen on GitHub. "" for the other providers. */
  installation_url: string;
  /** The GitHub account that posts comments. Absent when the App posts them. */
  comment_account?: string;
  /** The Slack team id, GitLab group, Plane workspace, Atlassian site or ServiceNow instance. Not for GitHub. */
  account?: string;
  /** The origin of a self-hosted GitLab or Plane. */
  address?: string;
  /** The sign-in client of account linking, when one was given. */
  client_id?: string;
  /** What the last check of the token found missing. */
  warnings?: IntegrationWarning[];
}
/** Something a feature lacks and the integration works without. */
export interface IntegrationWarning {
  code: string;
  field: string;
  scopes?: string[];
}
/** GET /api/v1/integrations */
export interface IntegrationsResponse {
  integrations: Integration[];
  /** False when the tenant takes its integrations from files only. */
  api_authoring: boolean;
}
export interface IntegrationPermission {
  name: string;
  level: string;
}
/** A started GitHub setup: the form the browser posts to GitHub. */
export interface GithubSetupStart {
  id: string;
  github_url: string;
  /** The App manifest as JSON text. */
  manifest: string;
  state: string;
  permissions: IntegrationPermission[];
  expires_at: string;
}
/** The providers that are connected with a form. GitHub creates its App instead. */
export type FormProvider = Exclude<IntegrationProvider, 'github'>;

/** What a person copies to the provider while filling in its form. */
export interface ProviderSetupValues {
  webhook_url: string;
  /** Where a person's sign-in ends, for account linking. */
  callback_url: string;
  /** Slack only: the app manifest as JSON text. */
  manifest?: string;
  /** Slack only: the page that creates the app from the manifest. */
  create_url?: string;
}

/** A setup that is not finished. `app_created`: the App exists on GitHub and waits to be installed. */
export interface IntegrationSetup extends Partial<ProviderSetupValues> {
  id: string;
  provider: IntegrationProvider;
  name: string;
  /** "" for the person's own account. */
  organization: string;
  stage: 'created' | 'app_created';
  install_url: string;
  expires_at: string;
  created_at: string;
}
export interface IntegrationSetupsResponse {
  setups: IntegrationSetup[];
}
/** A started setup of a form. It has the shape of a listed one, with its values. */
export type ProviderSetup = IntegrationSetup & ProviderSetupValues;

/** POST /api/v1/integrations/{provider}/setups/{id}/finish. `token` and the secrets are write-only. */
export interface ProviderSetupForm {
  display_name?: string;
  address?: string;
  group?: string;
  workspace?: string;
  site?: string;
  token: string;
  webhook_secret?: string;
  client_id?: string;
  client_secret?: string;
  tools?: boolean;
  feedback?: boolean;
}
export interface ProviderSetupFinish {
  status: 'connected';
  integration: Integration;
  warnings: IntegrationWarning[];
}
export interface GithubSetupExchange {
  id: string;
  name: string;
  install_url: string;
}
export type GithubSetupFinish =
  { status: 'connected'; integration: Integration } | { status: 'waiting' };
export interface IntegrationUpdate {
  version: number;
  display_name: string;
  tools: boolean;
  feedback: boolean;
  account_linking: boolean;
}
export interface IntegrationCredentialsUpdate {
  version: number;
  private_key?: string;
  webhook_secret?: string;
  /** The token of the GitHub account that posts comments. */
  comment_token?: string;
  /** Deletes that token, so the App posts comments again. */
  remove_comment_token?: boolean;
  /** The providers of a form take these, and no private key. */
  token?: string;
  client_id?: string;
  client_secret?: string;
}

/** GET /api/v1/identity/integration-link-counts: tenant members, and linked people per integration. */
export interface IntegrationLinkCounts {
  members: number;
  linked: Record<string, number>;
}

/** A tenant member with their link state for one integration. */
export interface IntegrationMember {
  id: string;
  email: string;
  display_name: string;
  /** Their name in the outside system, when linked or matched. */
  external_display_name?: string;
  /** `link`: they signed in to the outside system. `email`: matched by a verified email. */
  method: 'link' | 'email' | null;
  linked_at?: string;
}

/** GET /api/v1/identity/integrations/{integration}/members */
export interface IntegrationMembersResponse {
  members: IntegrationMember[];
  total: number;
  linked: number;
  page: number;
  limit: number;
}

/** `linked`: the person signed in to the outside system. `email`: matched by a verified email. */
export type IntegrationLinkState = 'linked' | 'email' | 'none';

/** The caller's link state for one integration, as `GET /api/v1/identity/integration-links` returns it. */
export interface IntegrationLink {
  integration: string;
  provider: IntegrationProvider;
  /** The outside account's label. */
  display_name: string;
  state: IntegrationLinkState;
  /** The person's name in the outside system, when linked or matched. */
  external_display_name?: string;
  linked_at?: string;
}

/** GET /api/v1/identity/integration-links */
export interface IntegrationLinksResponse {
  links: IntegrationLink[];
}

/** POST /api/v1/identity/integration-links/{integration}/start */
export interface StartIntegrationLinkResponse {
  authorize_url: string;
}

/** POST /api/v1/identity/integration-links/callback: the new link, and the console path to return to. */
export interface IntegrationLinkCallbackResponse extends IntegrationLink {
  return_to: string;
}

// ── Skill sources ───────────────────────────────────────────────────────
// Mirrors skills-service: /v1/skill-sources, /v1/skill-drafts and
// /v1/skill-uploads.

export type SkillSourceKind = 'marketplace' | 'repository' | 'upload';

export interface SkillPerson {
  id: string;
  name: string;
}

/** One source of GET /v1/skill-sources. */
export interface SkillSourceSummary {
  slug: string;
  name: string;
  kind: SkillSourceKind;
  origin: MarketplaceOrigin;
  /** Declared in files, and changed there. */
  declared: boolean;
  /** The web address `repository` is below. */
  githubWebUrl: string;
  repository?: string;
  folder?: string;
  ref?: string;
  integration?: string;
  /** A Git commit of the source's repository, unlike a Marketplace's `commit`. */
  commit?: string;
  latestCommit?: string;
  updateAvailable: boolean;
  follow: boolean;
  checkedAt?: string;
  checkError?: string;
  /** Null for a declared source. */
  skillCount: number | null;
  version?: number;
  createdBy?: SkillPerson;
  createdAt?: string;
  updatedBy?: SkillPerson;
  updatedAt?: string;
}

export interface SkillSourceList {
  sources: SkillSourceSummary[];
}

/** A part of a plugin that is not imported, such as its hooks. */
export interface SkillPluginPart {
  kind: string;
  names?: string[];
}

export interface SkillSourcePlugin {
  name: string;
  description: string;
  /** False for the one entry of a source without plugins. */
  plugin: boolean;
  whole: boolean;
  repository?: string;
  folder?: string;
  ref?: string;
  commit?: string;
  latestCommit?: string;
  leftOut: SkillPluginPart[];
  title?: string;
  version?: string;
  counts?: PluginCounts;
  programs?: PluginProgramCounts;
}

export interface SkillFileSize {
  path: string;
  size: number;
  executable?: boolean;
}

export interface StoredSkill {
  path: string;
  name: string;
  title: string;
  description: string;
  version: string | null;
  plugins: string[];
  /** Gone from the source, and kept while a bundle holds it. */
  removed: boolean;
  repository?: string;
  commit?: string;
  updatedBy: SkillPerson;
  updatedAt: string;
  files: SkillFileSize[];
}

export interface SkillSourceBundle {
  slug: string;
  name: string;
  plugin?: string;
  edited: boolean;
  skills: string[];
  /** The plugins of the source that the bundle holds whole. */
  plugins?: string[];
}

export interface SkillSourceDetail extends SkillSourceSummary {
  plugins: SkillSourcePlugin[];
  skills: StoredSkill[];
  bundles: SkillSourceBundle[];
}

export interface SkillFileChange {
  path: string;
  status: 'added' | 'changed' | 'removed';
  /** The contents come from the plugin route only, and are absent for a file that is not text. */
  before?: string;
  after?: string;
  binary?: boolean;
  /** Only the executable bit differs. */
  modeChanged?: boolean;
}

export interface SkillDraftSkill {
  path: string;
  name: string;
  title: string;
  description: string;
  version: string | null;
  tags: string[];
  tools: string[];
  manualOnly: boolean;
  files: SkillFileSize[];
  scripts: string[];
  omitted: { path: string; reason: string }[];
  warnings: string[];
  /** Why the skill cannot be imported. */
  problem?: string;
  status?: 'new' | 'changed' | 'unchanged' | 'removed';
  changes: SkillFileChange[];
  folder?: string;
  frontmatter?: SkillFrontmatterEntry[];
  references?: SkillReference[];
}

export interface SkillDraftPlugin {
  name: string;
  description: string;
  plugin: boolean;
  repository?: string;
  ref?: string;
  commit?: string;
  /** Why the entry cannot be imported. */
  reason?: string;
  /** Whether `skills` holds the skills of `commit`. Only a read plugin can be accepted. */
  read: boolean;
  skills: SkillDraftSkill[];
  /** The kinds no harness uses. */
  leftOut: SkillPluginPart[];
  warnings: string[];
  version?: string;
  title?: string;
  author?: { name: string; url?: string };
  license?: string;
  homepage?: string;
  format?: string;
  manifestPath?: string;
  manifest?: string;
  readme?: string;
  components?: PluginDetailComponent[];
  files?: SkillFileEntry[];
  omitted?: SkillOmittedFile[];
  options?: PluginOption[];
  dependencies?: PluginDependency[];
  network?: string[];
  status?: 'new' | 'changed' | 'unchanged';
  /** Of the plugin's files outside its skills. */
  changes?: SkillFileChange[];
}

export interface SkillCatalogChoice {
  path: string;
  format: string;
  plugins: number;
}

/** A preview, from POST /v1/skill-drafts or /v1/skill-uploads. It lives for one hour. */
export interface SkillDraft {
  id: string;
  expiresAt: string;
  kind: SkillSourceKind;
  /** The accept takes the whole preview as the source's new version. */
  update: boolean;
  /** The web address the repositories of the preview are below. */
  githubWebUrl: string;
  source: {
    slug: string;
    name: string;
    exists: boolean;
    origin: MarketplaceOrigin;
    repository?: string;
    folder?: string;
    ref?: string;
    commit?: string;
    integration?: string;
  };
  catalog?: string;
  catalogs: SkillCatalogChoice[];
  plugins: SkillDraftPlugin[];
}

export interface CreateSkillDraftRequest {
  address: string;
  catalog?: string;
  integration?: string;
}

export interface AcceptSkillDraftRequest {
  slug?: string;
  name?: string;
  origin?: MarketplaceOrigin;
  follow?: boolean;
  /** For an update, `name` and `programs` only. */
  plugins?: {
    name: string;
    /** Single skills only: the plugin's files and components are then not imported. */
    skills?: string[];
    bundle?: boolean;
    programs?: PluginProgramAccept[];
  }[];
  bundle?: { slug: string; name: string };
}

export interface AcceptSkillDraftResponse {
  source: SkillSourceDetail;
  bundles: { slug: string; plugin?: string; skills: number }[];
  warnings: string[];
}

export interface UpdateSkillSourceRequest {
  version: number;
  name?: string;
  origin?: MarketplaceOrigin;
  ref?: string;
  follow?: boolean;
}

export interface CheckSkillSourceResponse {
  source: SkillSourceSummary;
  /** Null when the source is up to date. */
  draft: SkillDraft | null;
}

/** GET and PUT /api/v1/agent-defaults. A PUT leaves out what stays as it is. */
export interface AgentDefaults {
  repository_content: boolean;
  /** What the label starts with that names a ticket's stage. Empty shows no stage. Absent from older servers. */
  stage_label_prefix?: string;
  /** The organization's file sets the prefix, so the console cannot. */
  stage_label_prefix_declared?: boolean;
  /** Who saved them last; absent for the built-in ones. */
  updated_by?: string;
  updated_by_name?: string;
  updated_at?: string;
}

/** A service of a team's own, as an environment runs it. Mirrors Go: agents.TeamServiceSpec. */
export interface TeamServiceSpec {
  image: string;
  description: string;
  /** How an agent uses it, at most 300 characters. */
  usage: string;
  port: number;
  also_ports?: number[];
  /** "uid:gid", never root. */
  user: string;
  command?: string[];
  /** The environment of the service's container. */
  env?: Record<string, string>;
  /** Variables set in the sandbox. */
  variables?: Record<string, string>;
  volumes?: string[];
  tmpfs?: string[];
  memory: string;
  start_seconds: number;
}

/** Mirrors Go: agents.TeamServiceView. Credentials are never returned. */
export interface TeamService extends TeamServiceSpec {
  name: string;
  /** The name an environment uses, "custom/<name>". */
  software: string;
  digest: string;
  version: number;
  has_credentials?: boolean;
  registry_host: string;
  download_error?: string;
  environments?: string[];
  /** Why a new check could not read the registry. The pinned digest then stays in use. */
  read_problem?: string;
}

export interface TeamServicesResponse {
  services: TeamService[];
  api_authoring: boolean;
}

/** Body of a create, a change and a check. In a change a field that is left out keeps its value. */
export interface TeamServiceRequest extends Partial<TeamServiceSpec> {
  name?: string;
  username?: string;
  password?: string;
  version?: number;
}

export interface TeamServiceCheck {
  image: string;
  digest: string;
  /** The user the image runs as by itself, when it names one. */
  user?: string;
  /** What the image says, to start the form from. */
  ports?: number[];
  command?: string[];
  volumes?: string[];
}

/** The kinds of item an import from a repository holds, as the API names them. */
export type ImportKind = 'environments' | 'agents' | 'triggers';

/** Mirrors Go: agents.ImportItem. What the last sync did with one item. */
export interface RepositoryImportItem {
  kind: ImportKind;
  name: string;
  id?: string;
  /** "Projected" is applied. The others come with a message. */
  outcome: 'Projected' | 'NameConflict' | 'Invalid' | 'Pending' | 'Failed';
  message?: string;
  ready: boolean;
  /** An item built in the console has the name, so a person may agree to replace it. */
  replaceable?: boolean;
}

/** What a step of a flow does. */
export type FlowStepKind = 'work' | 'check' | 'decide' | 'watch' | 'person';

/** Leads to a step. */
export interface FlowLink {
  step: string;
  note?: string;
}

/** An event from outside that begins the work. */
export interface FlowStart {
  title: string;
  note?: string;
  /** The names of the triggers in the repository. */
  triggers: string[];
  next: FlowLink[];
}

export interface FlowStep {
  id: string;
  title: string;
  kind: FlowStepKind;
  lane?: string;
  description?: string;
  /** The names of the agents and triggers in the repository. */
  agents?: string[];
  triggers?: string[];
  next?: FlowLink[];
  returnsTo?: FlowLink;
}

/** How the work goes through the agents, as keelgate.yml says it. Mirrors Go: repoimport.Flow. */
export interface Flow {
  lanes?: string[];
  starts?: FlowStart[];
  steps: FlowStep[];
}

/** Mirrors Go: agents.RepositoryImport. */
export interface RepositoryImport {
  id: string;
  name: string;
  description?: string;
  /** Left out when keelgate.yml has none. */
  flow?: Flow;
  connection: string;
  /** "owner/name" */
  repository: string;
  /** Empty for the default branch. */
  branch: string;
  /** Each change on the branch is applied. */
  follow: boolean;
  start_disabled: boolean;
  /** Whose rights the items may not exceed. */
  approved_by: { id: string; name: string };
  approved_at: string;
  /** The commit that was applied last, or "". */
  commit: string;
  /** Nothing waits for another try. */
  settled: boolean;
  items: RepositoryImportItem[];
  /** Why the repository could not be read. What it brought before stays as it is. */
  error?: string;
  checked_at?: string;
  applied_at?: string;
  created_at: string;
}

/** An agent or a trigger of a factory. Mirrors Go: agents.FactoryMember. */
export interface FactoryMember {
  id: string;
  /** The slug of an agent and the name of a trigger, by which a flow calls them. */
  name: string;
  /** The trigger starts agents of other factories too. */
  shared?: boolean;
}

/** The id of the factory that holds what is in no other one. Mirrors Go: agents.GeneralFactory. */
export const GENERAL_FACTORY = 'general';

/** Mirrors Go: agents.FactoryWrite, and agents.FactoryChange when only some of it is sent. */
export interface FactoryWrite {
  name: string;
  description?: string;
}

/** What the agents of a factory may use and cost. A list that is null allows everything. Mirrors Go: policy.FactoryLimit. */
export interface FactoryLimit {
  /** Names of connections, and of integrations for the triggers that listen on them. */
  connections: string[] | null;
  /** MCP servers, or one tool as server:tool. */
  tools: string[] | null;
  /** family/name, or family/* for a whole family. */
  models: string[] | null;
  /** Slugs of skill bundles. */
  skills: string[] | null;
  internet: 'any' | 'hosts' | 'none';
  hosts?: string[];
  /** What its runs may cost in a calendar month before no more start. */
  monthly_usd?: number;
}

/** An agent that uses more than the limit allows, so that no run of it starts. */
export interface LimitedAgent {
  id: string;
  slug: string;
  name: string;
  /** What it uses beyond the limit, in words. */
  over: string[];
}

/** Mirrors Go: agents.FactoryLimitState. */
export interface FactoryLimitState {
  limit: FactoryLimit | null;
  month_usd: number;
  stopped: LimitedAgent[];
}

/** The files that hold a factory, as an import reads them. Mirrors Go: agents.FactoryFiles. */
export interface FactoryFiles {
  files: { path: string; content: string }[];
  /** What a file cannot hold. It stays in the console as it is. */
  left_out: { kind: 'agents' | 'triggers' | 'environments'; name: string; why: string }[];
  notes: string[];
}

/** The pull request that puts a factory into a repository. Mirrors Go: agents.FactoryExport. */
export interface FactoryExport {
  connection: string;
  repository: string;
  branch: string;
  number: number;
  url: string;
  /** Closed is closed without a merge. After a merge the factory has an import instead. */
  state: 'open' | 'closed';
  error?: string;
  opened_by: { id: string; name: string };
  opened_at: string;
}

export interface FactoryExportRequest {
  connection: string;
  repository: string;
  branch: string;
  folder?: string;
}

/** An open pull request that changes an agent or a trigger of a factory. Mirrors Go: agents.FactoryProposal. */
export interface FactoryProposal {
  id: string;
  kind: 'agents' | 'triggers';
  /** The slug of the agent or the name of the trigger. */
  name: string;
  title: string;
  number: number;
  url: string;
  opened_by: { id: string; name: string };
  opened_at: string;
}

/** Mirrors Go: agents.FactoryProposalRequest. */
export interface FactoryProposalRequest {
  kind: FactoryProposal['kind'];
  item_id: string;
  /** What a PATCH of the agent or the trigger takes. */
  change: object;
  title?: string;
  /** Agrees to a change of something that moved on in the branch. */
  on_top?: boolean;
}

/** A team of agents with the triggers that start them. Mirrors Go: agents.Factory. */
export interface Factory {
  id: string;
  name: string;
  description?: string;
  /** Holds what is in no other factory. It cannot be renamed or deleted. */
  general?: boolean;
  /** Left out when nobody has said how the work goes. */
  flow?: Flow;
  agents: FactoryMember[];
  triggers: FactoryMember[];
  /** The repository that holds the factory. Left out for one of the console. */
  import?: RepositoryImport;
  created_at: string;
  /** The pull request that is to put it into a repository. */
  export?: FactoryExport;
  /** Of a factory from a repository, the newest first. */
  proposals?: FactoryProposal[];
  /** Left out when nothing is limited. */
  limit?: FactoryLimit;
  /** What the caller may do there. Set on reads. */
  rights?: FactoryRight[];
}

/** What a person can be in a factory. Mirrors Go: api.factoryRoles in policyservice. */
export type FactoryRole = 'viewer' | 'runner' | 'builder' | 'manager';

/** What somebody may do in a factory. Mirrors Go: policy.Factory*. */
export type FactoryRight =
  | 'read'
  | 'run'
  | 'triggers:switch'
  | 'triggers:write'
  | 'agents:delegated:write'
  | 'agents:autonomous:write'
  | 'manage';

export interface FactoryPerson {
  principal_id: string;
  role: FactoryRole;
}

/** Who has access to a factory. Mirrors Go: api.factoryPeople in policyservice, with the names the BFF adds. */
export interface FactoryPeople {
  /** Given in this factory, and changed there. */
  people: FactoryPerson[];
  /** Whose access comes from another grant and is more than what `people` says of them. */
  wider: FactoryPerson[];
  /** The roles of the tenant whose members have access. */
  groups: { name: string; role: FactoryRole; reserved?: boolean }[];
  /** By principal_id. One that is not here has no name that could be read. */
  names: Record<string, string>;
}

/** The figures of one step. Mirrors Go: agents.FactoryStep. */
export interface FactoryStepFigures {
  /** The id of the step, or the agent's name in a factory without a flow. "" are the runs whose step is not known. */
  step: string;
  runs: number;
  /** How often a ticket's next run stood at an earlier step. Null when no step comes before. */
  sent_back: number | null;
  /** Null when no run ended. */
  median_ms: number | null;
  cost_usd: number;
}

/** A ticket as the runs of the factory's agents show it. Mirrors Go: agents.FactoryTicket. */
export interface FactoryTicket extends Ticket {
  /** Where `run` stands, "" when that is not known. */
  step: string;
  /** Every run with its step, oldest first. */
  path: { step: string; run: Ticket['run'] }[];
}

/** Mirrors Go: agents.FactoryActivity, GET /api/v1/repository-imports/{id}/activity. */
export interface FactoryActivity {
  /** The start of the window of runs, cost_usd, steps and handovers. */
  since: string;
  runs: number;
  cost_usd: number;
  /** There are more runs in the window than were counted. */
  capped: boolean;
  others_hidden: boolean;
  steps: FactoryStepFigures[];
  /** How often an agent's work started a run of another one. Only for a factory without a flow. */
  handovers: { from: string; to: string; runs: number }[];
  /** Those that wait for a reply first, then those at work, then the rest. */
  tickets: FactoryTicket[];
  tickets_since: string;
  tickets_capped: boolean;
}

/** Mirrors Go: agents.RepositoryBranches. */
export interface RepositoryBranches {
  branches: string[];
  /** Left out when GitHub's list does not tell which one it is. */
  default?: string;
}

/** Mirrors Go: agents.PlannedItem. */
export interface PlannedImportItem {
  kind: ImportKind;
  name: string;
  label: string;
  detail: string;
  action: 'create' | 'update' | 'unchanged' | 'take_over' | 'conflict' | 'delete';
  /** What it names that is not there yet. It is applied once that is. */
  problem?: string;
}

/** Mirrors Go: agents.ImportPreview. */
export interface RepositoryImportPreview {
  name: string;
  repository: string;
  commit: string;
  /** The import of this repository that exists already. */
  import_id?: string;
  items: PlannedImportItem[];
}

/** Body of a preview, and with the options of a new import. */
export interface RepositoryImportRequest {
  connection: string;
  repository: string;
  branch?: string;
  commit?: string;
  follow?: boolean;
  /** The items the person agreed to replace, such as "agents/po". */
  take_over?: string[];
  start_triggers?: boolean;
}

/** Body of POST /api/v1/environment-suggestions: a repository or files. */
export interface SuggestionRequest {
  repository?: string;
  branch?: string;
  folder?: string;
  connection?: string;
  files?: { name: string; content: string }[];
}

export interface SuggestionChoice {
  name: string;
  label?: string;
  version?: string;
  reason: string;
  file?: string;
}

export interface SuggestionNote {
  name?: string;
  text: string;
  file?: string;
}

/** What the files of a project ask for. Mirrors Go: suggest.Result. */
export interface EnvironmentSuggestion {
  sandbox_image?: SuggestionChoice;
  software: SuggestionChoice[];
  size?: SuggestionChoice;
  template?: SuggestionChoice;
  missing: SuggestionNote[];
  hints: SuggestionNote[];
  files: string[];
}
