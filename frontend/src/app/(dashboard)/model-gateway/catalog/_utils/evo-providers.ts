/** The providers offered under Evo Harness. evo-providers.json is written by scripts/evo_providers.py. */

/** An endpoint of the compatible type, with what the gateway needs to call it filled in. */
export interface ListedProvider {
  /** Suggested as the resource name, and what finds its mark. */
  id: string;
  name: string;
  group: ListedGroup;
  /** What a provider asks for that needs more than a key and is no endpoint of one address. */
  form?: 'bedrock' | 'foundry';
  /** Set for a provider whose models cannot chat. */
  kind?: 'decision';
  /** Empty for a provider with a form and for an endpoint of the person's own. */
  address: string;
  apis: string[];
  /** Where a person gets a key. */
  keysUrl?: string;
  /** Its documentation, where the page for keys is not known. */
  docsUrl?: string;
}

type ListedGroup = 'recommended' | 'more' | 'catalog' | 'other';

export const LISTED_GROUPS: { group: ListedGroup; heading: string }[] = [
  { group: 'recommended', heading: 'Recommended' },
  { group: 'more', heading: 'More providers' },
  { group: 'catalog', heading: 'From the models.dev catalog' },
  { group: 'other', heading: 'Other' },
];

/** An endpoint the person describes: a model server of their own, or a provider the list lacks. */
export const OWN_ENDPOINT: ListedProvider = {
  id: 'compatible',
  name: 'OpenAI-compatible endpoint',
  group: 'other',
  address: '',
  apis: [],
};

/** OpenAI, which has a card of its own. The gateway knows its address and its APIs. */
export const OPENAI: ListedProvider = {
  id: 'openai',
  name: 'OpenAI',
  group: 'recommended',
  address: '',
  apis: [],
  keysUrl: 'https://platform.openai.com/api-keys',
};

/** Loads the list. It is a file of its own, so that no page carries it before it is asked for. */
export async function loadListedProviders(): Promise<ListedProvider[]> {
  const { default: file } = await import('./evo-providers.json');
  return [...(file.providers as ListedProvider[]), OWN_ENDPOINT];
}

/** What an API key of a provider does not reach, by the documentation of its vendor. */
const KEY_LIMITS: Record<string, string> = {
  vertexai:
    'An API key reaches the Gemini models only, not Claude or other partners. Google lists no models for it: after saving, enter the model ids by hand.',
  foundry: 'Claude Mythos models take no API key.',
};

export const keyLimits = ({ id }: ListedProvider): string | undefined => KEY_LIMITS[id];

/** The host of a listed address, which tells apart the providers with much the same name. */
export function listedHost({ address, form, kind }: ListedProvider): string {
  if (form === 'bedrock') return 'The AWS region you choose';
  if (form === 'foundry') return 'Your Azure resource';
  if (!address) return 'An address you enter';
  const { host } = new URL(address);
  return kind === 'decision' ? `${host}, decision models only` : host;
}

/**
 * The origin of a Foundry resource, given as people copy it: its name, its host, or any address of
 * it. Undefined for what is none of these.
 */
export function foundryOrigin(resource: string): string | undefined {
  const text = resource.trim();
  if (/^[a-z0-9][a-z0-9-]{0,62}$/i.test(text)) return `https://${text}.services.ai.azure.com`;
  try {
    const url = new URL(text.includes('://') ? text : `https://${text}`);
    const plain = url.protocol === 'https:' && !url.username && !url.password;
    return plain && url.hostname.includes('.') ? url.origin : undefined;
  } catch {
    return undefined;
  }
}

/** Up to two letters for a provider without a mark. */
export function providerInitials(name: string): string {
  const words = name.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  const letters = words.length > 1 ? `${words[0]?.[0]}${words[1]?.[0]}` : (words[0] ?? '');
  return letters.slice(0, 2).toUpperCase();
}
