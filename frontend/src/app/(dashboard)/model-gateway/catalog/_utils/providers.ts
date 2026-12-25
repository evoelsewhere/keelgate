/** Words and rules of console providers. No request is made here. */
import type { StatusDotProps } from '@keelgate/hades';
import type { ProviderStatusWire } from '../../_services/catalog-server';
import { providerLabel, providerTitle, providerTypeTitle } from './catalog-constants';

/** The presets the gateway knows. */
export type ProviderPreset =
  'anthropic' | 'openai' | 'compatible' | 'bedrock' | 'vertexai' | 'azure';

/** What the add dialog offers. TypeSafe and OpenRouter are filled-in compatible endpoints. */
export type ProviderChoice = ProviderPreset | 'openrouter' | 'typesafe';

export const PRESET_CHOICES: { value: ProviderChoice; title: string; description: string }[] = [
  { value: 'anthropic', title: 'Anthropic', description: 'Claude models, with your API key.' },
  { value: 'openai', title: 'OpenAI', description: 'OpenAI models, with your API key.' },
  { value: 'bedrock', title: 'AWS Bedrock', description: 'Models in your AWS account.' },
  {
    value: 'vertexai',
    title: 'Google Vertex AI',
    description: 'Models in your Google Cloud project.',
  },
  { value: 'azure', title: 'Azure', description: 'Models deployed in your Azure resource.' },
  {
    value: 'openrouter',
    title: 'OpenRouter',
    description: 'Chat, embedding and decision models of many vendors.',
  },
  { value: 'typesafe', title: 'TypeSafe', description: 'Decision models only.' },
  {
    value: 'compatible',
    title: 'OpenAI-compatible',
    description: 'Another endpoint, such as a model server of your own.',
  },
];

/** The address and APIs a filled-in choice starts with. */
export const ENDPOINT_ENTRIES: Partial<
  Record<ProviderChoice, { address: string; apis: string[] }>
> = {
  openrouter: {
    address: 'https://openrouter.ai/api/v1',
    apis: ['chatCompletions', 'responses', 'embeddings', 'systemone'],
  },
  typesafe: { address: 'https://api.typesafe.ai/v1', apis: ['systemone'] },
};

export function choicePreset(choice: ProviderChoice): ProviderPreset {
  return choice === 'openrouter' || choice === 'typesafe' ? 'compatible' : choice;
}

export const PROVIDER_APIS = [
  { value: 'chatCompletions', label: 'Chat Completions' },
  { value: 'responses', label: 'Responses' },
  { value: 'messages', label: 'Messages' },
  { value: 'embeddings', label: 'Embeddings' },
  { value: 'systemone', label: 'Decisions' },
] as const;

export const apiLabel = (api: string): string =>
  PROVIDER_APIS.find((a) => a.value === api)?.label ?? api;

/** Models can be named as decision models only where the endpoint serves chat or the like too. */
export const canMarkDecisionModels = (apis: readonly string[]): boolean =>
  apis.includes('systemone') && apis.length > 1;

export const DECISION_MODEL_SENTENCE =
  'A decision model answers set questions with a probability, for trigger routing and graders. It cannot chat.';

export function presetTitle(preset: string | undefined): string {
  return PRESET_CHOICES.find((c) => c.value === preset)?.title ?? 'Compatible endpoint';
}

/** A provider added in the console. Anything else comes from files and is read-only here. */
export function isConsoleProvider(p: ProviderStatusWire): boolean {
  return p.source === 'api';
}

const STATUS: Record<
  ProviderStatusWire['status'],
  { label: string; dot: NonNullable<StatusDotProps['status']> }
> = {
  ready: { label: 'Ready', dot: 'healthy' },
  error: { label: 'Error', dot: 'error' },
  disabled: { label: 'Disabled', dot: 'muted' },
  pending: { label: 'Connecting', dot: 'pending' },
};

/**
 * What a list calls a provider: its display name, with the type and resource name under it. Without a display name
 * the resource name leads, because a cut-off type tells no two providers apart.
 */
export function providerNames(p: ProviderStatusWire): { name: string; detail?: string } {
  const title = providerTitle(p.name);
  if (p.display_name && p.display_name !== title) return { name: p.display_name, detail: title };
  const name = providerLabel(p.name);
  const type = providerTypeTitle(p.name);
  return type && type !== name ? { name, detail: type } : { name };
}

/** A stored credential, by provider type; every other type stores an API key. */
const STORED: Record<string, string> = {
  bedrock: 'AWS access key',
  vertexai: 'Service account key',
};

/** How the gateway signs in to a provider. */
export function credentialWords({ credential_mode, type }: ProviderStatusWire): string {
  switch (credential_mode) {
    case 'secret':
      return STORED[type] ?? 'API key';
    case 'workload identity':
      return 'Workload identity';
    case 'none':
      return 'None';
    default:
      return credential_mode;
  }
}

export function providerStatus(status: ProviderStatusWire['status']) {
  return STATUS[status] ?? STATUS.error;
}

/** The rule of a resource name: a DNS label. */
export function providerNameProblem(name: string): string | null {
  if (!name) return 'Enter a name.';
  if (name.length > 63 || !/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(name)) {
    return 'Use up to 63 lower-case letters, digits and hyphens. Start and end with a letter or digit.';
  }
  return null;
}

export function addressProblem(address: string): string | null {
  if (!address) return 'Enter the address.';
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return 'Enter a full address, such as https://openrouter.ai/api/v1.';
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return 'Use an https address.';
  if (url.username || url.password || url.search || url.hash) {
    return 'Remove the user name, query and fragment from the address.';
  }
  return null;
}

/** Model ids typed by hand: one per line or separated by commas, without repeats. */
export function parseModelIds(text: string): string[] {
  return Array.from(
    new Set(
      text
        .split(/[\n,]/)
        .map((id) => id.trim())
        .filter(Boolean),
    ),
  );
}

export interface TestResult {
  result:
    | 'ok'
    | 'key_refused'
    | 'unreachable'
    | 'address_refused'
    | 'no_model_list'
    | 'unexpected_answer';
  model_count?: number;
  status_code?: number;
  /** What a test that named no API found the endpoint to serve. */
  apis?: string[];
  decision_models?: string[];
}

/** One plain sentence or two per test result: what happened and what will not work. */
export function testResultMessage(test: TestResult): string {
  const found = test.apis?.length ? ` It serves ${test.apis.map(apiLabel).join(', ')}.` : '';
  return `${resultSentence(test)}${found}`;
}

function resultSentence({ result, model_count, status_code }: TestResult): string {
  switch (result) {
    case 'ok':
      return `It works. Found ${model_count ?? 0} ${model_count === 1 ? 'model' : 'models'}.`;
    case 'key_refused':
      return 'The key was refused. Calls to this provider will fail until it has a key that works.';
    case 'unreachable':
      return 'The address could not be reached. No model can be listed or called until it can.';
    case 'address_refused':
      return 'This address is not allowed, so the gateway will not call it. Use a public https address, or ask the operator to allow private addresses.';
    case 'no_model_list':
      return 'The endpoint has no model list. After saving, enter the model ids by hand.';
    case 'unexpected_answer':
      return `The endpoint gave an unexpected answer${status_code ? ` (status ${status_code})` : ''}. Its models may not be listed or work.`;
    default:
      return 'The test gave an unknown result.';
  }
}

// ── Offering models ───────────────────────────────────────────────────────────

/** The coding CLIs that can call a model, from the APIs it can be called with. */
export function clisFor(dialects: readonly string[]): string[] {
  const clis: string[] = [];
  if (dialects.includes('anthropic')) clis.push('Claude Code');
  if (dialects.includes('responses')) clis.push('Codex');
  if (dialects.includes('openai')) clis.push('Evo Harness');
  return clis;
}

/** Provider types that serve the models of many vendors. */
const CLOUD_TYPES = ['bedrock', 'vertexai', 'azure'];

/**
 * The family of the virtual model made for a model of a provider. A cloud serves
 * many vendors, so there the model's own family counts: a Claude model on
 * Bedrock belongs with anthropic.
 */
export function familyFor(p: ProviderStatusWire, modelFamily?: string): string {
  if (p.preset === 'anthropic' || p.preset === 'openai') return p.preset;
  if (CLOUD_TYPES.includes(p.type) && modelFamily && modelFamily !== 'unknown') {
    return virtualNameFor(modelFamily);
  }
  return virtualNameFor(p.resource);
}

/** A model id as the name of a virtual model, which is also part of a policy scope. */
export function virtualNameFor(modelId: string): string {
  return modelId
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, '-')
    .slice(0, 255);
}
